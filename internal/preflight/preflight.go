// Package preflight checks a Slurm site before a Nextflow run.
package preflight

import (
	"context"
	_ "embed" // for probe.sh
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/advice"
	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// DefaultWait is how long to wait for each probe job unless told otherwise.
const DefaultWait = 2 * time.Minute

// ErrIncomplete means nothing failed, but not everything could be checked.
var ErrIncomplete = errors.New("some checks could not run")

// Options are the inputs of a preflight check.
type Options struct {
	Work, Partitions, Mem, Time, Cache string
	Pipeline, Profile, Revision        string
	Account, QOS, ParamsFile           string
	CPUs                               int
	Configs                            []string // extra configuration files, as nextflow run -c
	Wait, PullTimeout, DryRunTimeout   time.Duration
	Attempts                           int    // attempts per task to check in the dry run
	Images                             string // which images to pull: ImagesAll or ImagesReached
}

// Which images -pipeline pulls.
const (
	ImagesAll     = "all"     // every image the pipeline names
	ImagesReached = "reached" // only those of processes the dry run reached
)

//go:embed probe.sh
var probe string

// Run performs the checks and writes a report. It returns false if any failed.
func Run(o Options, run command.Runner, w io.Writer) (bool, error) {
	if o.Work == "" {
		return false, errors.New("-work is required")
	}
	work, err := filepath.Abs(o.Work)
	if err != nil {
		return false, err
	}
	// The probe script and its output live in the work directory: if compute
	// nodes cannot see it, no output comes back, which is itself the finding.
	dir, err := os.MkdirTemp(work, ".nf-doctor-")
	if err != nil {
		return false, fmt.Errorf("cannot write to the work directory from this host: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(w, "could not remove %s: %v\n", dir, err)
		}
	}()
	script := filepath.Join(dir, "probe.sh")
	if err := os.WriteFile(script, []byte(probe), 0o755); err != nil {
		return false, err
	}

	host, err := os.Hostname()
	if err != nil {
		return false, err
	}
	host, _, _ = strings.Cut(host, ".")

	// Options that decide which limits apply, for every sbatch call.
	var as []string
	if o.Account != "" {
		as = append(as, "--account="+o.Account)
	}
	if o.QOS != "" {
		as = append(as, "--qos="+o.QOS)
	}

	ok, skipped := true, false
	report := func(status, msg string) {
		switch status {
		case "FAIL":
			ok = false
		case "SKIP":
			skipped = true
		}
		fmt.Fprintf(w, "  %-4s  %s\n", status, msg)
	}
	var local, used []string
	var runOptions, inputs string
	tasks := 0
	var config map[string]string
	var nf *version
	// A pipeline Nextflow cannot load is a finding; the site is still checked.
	pipeline := o.Pipeline != ""
	var info pipelineInfo
	if pipeline {
		info, err = inspectPipeline(o, dir, run)
		if info.config != nil {
			fmt.Fprintln(w, "nextflow")
			if v, ok := knownBugs(info.config, run, report); ok {
				nf = &v
			}
			checkProfile(info.config, report)
			checkUnits(info.config, report)
		}
		config = info.config
		if err != nil {
			message, found := loadError(err)
			if !found {
				return false, err
			}
			if config == nil {
				fmt.Fprintln(w, "nextflow")
			}
			report("FAIL", "Nextflow cannot load the pipeline: "+message)
			if a, ok := advice.Nextflow(message); ok {
				report("FIX", a.Fix)
			}
			pipeline = false
		}
	}
	if pipeline {
		runOptions = info.setting("runOptions")
		if o.Cache, err = cacheDir(o.Cache, info, work); err != nil {
			return false, err
		}
		fmt.Fprintln(w, "process requests (from a dry run with stubs; nothing is submitted)")
		d, err := runDryRun(o, dir, run)
		if err != nil {
			return false, err
		}
		used = checkRequests(d, info.config, as, run, report)
		tasks = d.tasks
		if d.startErr == "" {
			checkSelectors(o, info.config, d.log, report)
			checkOverridden(o, info.config, d, report)
			checkUnreadConfigs(o, report)
			inputs = writeInputs(dir, report)
		}
		var skippedImages []string
		if o.Images == ImagesReached && len(d.requests) > 0 {
			info.images, skippedImages = reachedImages(info, d)
		}
		images := withConfigContainers(info, d, info.setting("registry"))
		skippedImages = notPulled(skippedImages, images, info.setting("registry"))
		fmt.Fprintf(w, "images (pulled on %s, as Nextflow does)\n", host)
		if o.Images == ImagesReached && len(d.requests) == 0 {
			report("WARN", "the dry run reached no process, so every image is pulled (-images reached)")
		}
		if len(skippedImages) > 0 {
			report("SKIP", fmt.Sprintf("%d images, used only by processes the dry run did not reach, were not pulled (-images reached): %s",
				len(skippedImages), strings.Join(skippedImages, ", ")))
		}
		if len(images) == 0 {
			report("INFO", "the pipeline uses no containers")
		} else {
			local = checkImages(images, o.Cache, dir, o.PullTimeout, run, report)
		}
	}
	partitions := strings.FieldsFunc(o.Partitions, func(r rune) bool { return r == ',' || r == ' ' })
	if o.Partitions == "" && len(used) > 0 {
		partitions = used
	} else if o.Partitions == "" {
		out, err := run(30*time.Second, "sinfo", "--noheader", "--format=%R")
		if err != nil {
			return false, fmt.Errorf("sinfo: %w: %s", err, out)
		}
		partitions = strings.Fields(out)
		slices.Sort(partitions)
		partitions = slices.Compact(partitions)
	}
	if len(partitions) == 0 {
		return false, errors.New("no partitions found")
	}
	if config != nil && config["process.executor"] == "slurm" {
		fmt.Fprintln(w, "resource limits")
		checkLimits(config, partitions, run, report)
	}
	if config == nil || config["process.executor"] == "slurm" {
		fmt.Fprintln(w, "job limits")
		checkJobLimits(o, config, nf, partitions, tasks, run, report)
	}
	for _, p := range partitions {
		fmt.Fprintf(w, "partition %s\n", p)

		// Ask the scheduler whether it would accept the largest request.
		args := append([]string{"--test-only", "--partition=" + p}, as...)
		if o.CPUs > 0 {
			args = append(args, "--cpus-per-task="+strconv.Itoa(o.CPUs))
		}
		if o.Mem != "" {
			args = append(args, "--mem="+o.Mem)
		}
		if o.Time != "" {
			args = append(args, "--time="+o.Time)
		}
		if out, err := run(30*time.Second, "sbatch", append(args, "--wrap=true")...); errors.Is(err, exec.ErrNotFound) {
			return false, errors.New("sbatch is not on PATH: run this on a Slurm submit host")
		} else if err != nil {
			report("FAIL", "scheduler rejects the request: "+command.OneLine(out, err))
			if a, ok := advice.Sbatch(out); ok {
				report("FIX", a.Fix)
			}
		} else {
			report("OK", "scheduler accepts the request: "+command.OneLine(out, nil))
		}
		// --test-only does not enforce MaxTime when EnforcePartLimits=NO.
		if o.Time != "" {
			checkTime(p, o.Time, run, report)
		}

		log := filepath.Join(dir, p+".out")
		probeArgs := []string{"--wait", "--parsable", "--partition=" + p,
			"--job-name=nfd-probe-" + filepath.Base(dir), "--time=2",
			// "%" starts a filename pattern in --output; "%%" is a literal one.
			"--output=" + strings.ReplaceAll(log, "%", "%%")}
		probeArgs = append(probeArgs, as...)
		// A probe on the submitting host would see its local disks and pass them
		// as shared, so run it elsewhere if the partition has another node.
		if nodes, err := run(30*time.Second, "sinfo", "--noheader", "--Node", "--partition="+p, "--format=%n"); err == nil {
			if all := strings.Fields(nodes); slices.Contains(all, host) {
				if len(all) > 1 {
					probeArgs = append(probeArgs, "--exclude="+host)
				} else {
					report("WARN", "the only node is this host, so sharing of directories cannot be checked")
				}
			}
		}
		out, err := run(o.Wait, "sbatch", append(append(probeArgs, script, work, probeCache(o.Cache), runOptions, inputs), local...)...)
		if errors.Is(err, context.DeadlineExceeded) {
			name := "--name=nfd-probe-" + filepath.Base(dir)
			// Why it waited, before it is gone: sbatch --test-only can accept a job
			// that a limit then keeps pending for ever.
			state, _ := run(30*time.Second, "squeue", "--me", "--noheader", name, "--format=%T %r")
			if out, err := run(30*time.Second, "scancel", "--me", name); err != nil {
				report("WARN", "could not cancel the probe job: "+command.OneLine(out, err))
			}
			report(pendingStatus(state, o.Wait))
			continue
		}
		data, readErr := os.ReadFile(log)
		if (readErr != nil || len(data) == 0) && strings.Contains(out, "submission failed") {
			report("FAIL", "could not submit the probe job: "+command.OneLine(out, err))
			continue
		}
		if readErr != nil || len(data) == 0 {
			report("FAIL", "probe produced no output; is the work directory shared with compute nodes? "+command.OneLine(out, err))
			continue
		}
		for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
			if status, msg, found := strings.Cut(line, "|"); found {
				report(status, assetsHint(msg, assetsDir()))
			} else {
				report("INFO", line)
			}
		}
		if err != nil {
			report("FAIL", "probe job failed: "+command.OneLine(out, err))
		}
	}
	fmt.Fprintln(w, "\nChecked one node per partition; other nodes may differ. Pulled test images are discarded.")
	if ok && skipped {
		return ok, ErrIncomplete
	}
	return ok, nil
}

// checkTime reports a request over the partition time limit; it returns false then.
func checkTime(partition, request string, run command.Runner, report func(string, string)) bool {
	limit, err := run(30*time.Second, "sinfo", "--noheader", "--partition="+partition, "--format=%l")
	if err != nil {
		report("WARN", "could not read the partition time limit")
		return true
	}
	limit = strings.TrimSpace(strings.Split(limit, "\n")[0])
	longest, longestOK := slurm.Seconds(limit)
	want, wantOK := slurm.Seconds(request)
	switch {
	case limit == "infinite":
	case !longestOK || !wantOK:
		report("WARN", fmt.Sprintf("could not compare time %q with the partition limit %q", request, limit))
	case want > longest:
		report("FAIL", fmt.Sprintf("time %s exceeds the partition limit %s", request, limit))
		return false
	}
	return true
}

// probeCache is the cache the compute node should be able to read. A directory
// that does not exist yet on this host is not checked: Nextflow creates it.
func probeCache(dir string) string {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return ""
	}
	return dir
}

// withConfigContainers adds the containers that only the configuration sets.
// nextflow inspect does not see those; the dry run does, but with container
// engines off, so for processes inspect found it is the better source: nf-core
// modules choose their image by container engine. Names are given the
// registry as Nextflow gives them.
func withConfigContainers(info pipelineInfo, d dryRun, registry string) []string {
	images := slices.Clone(info.images)
	for process, image := range d.containers {
		if info.inspected[simpleName(process)] == "" {
			images = append(images, image)
		}
	}
	for i := range images {
		images[i] = withRegistry(images[i], registry)
	}
	slices.Sort(images)
	return slices.Compact(images)
}

// pendingStatus says what a probe that did not finish in time was waiting for.
// A job held by a per-job limit or an account or QOS it may not use stays
// pending for ever, so every task asking for as much would wait too; anything
// else may pass.
func pendingStatus(squeue string, wait time.Duration) (string, string) {
	state, reason, _ := strings.Cut(strings.TrimSpace(strings.Split(squeue, "\n")[0]), " ")
	msg := fmt.Sprintf("probe did not finish within %s and was cancelled; compute node not checked", wait)
	switch {
	case state != "PENDING" || reason == "" || reason == "None":
		return "SKIP", msg
	case slurm.NeverStarts(reason):
		return "FAIL", fmt.Sprintf("Slurm accepted the probe but will never start it here: %s. %s", reason, msg)
	}
	return "SKIP", fmt.Sprintf("%s; it was pending: %s", msg, reason)
}

// assetsDir is where Nextflow keeps the pipelines it pulls.
func assetsDir() string {
	if dir := os.Getenv("NXF_ASSETS"); dir != "" {
		return dir
	}
	if home := os.Getenv("NXF_HOME"); home != "" {
		return filepath.Join(home, "assets")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".nextflow", "assets")
}

// assetsHint explains an unreadable input that is one of the pipeline's own
// files: tasks link them from where Nextflow pulled the pipeline, by default
// the home directory, which compute nodes may not share.
func assetsHint(msg, assets string) string {
	path, found := strings.CutPrefix(msg, "input ")
	path, isInput := strings.CutSuffix(path, " is not readable on this node")
	if !found || !isInput || assets == "" || !strings.HasPrefix(path, filepath.Clean(assets)+"/") {
		return msg
	}
	return msg + ". It is one of the pipeline's own files, which Nextflow keeps in " + assets +
		": set NXF_ASSETS (or NXF_HOME) to a directory the compute nodes share, and Nextflow pulls it there on the next run"
}
