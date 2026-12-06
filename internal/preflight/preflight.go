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

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// DefaultWait is how long to wait for each probe job unless told otherwise.
const DefaultWait = 2 * time.Minute

// ErrIncomplete means nothing failed, but not everything could be checked.
var ErrIncomplete = errors.New("some checks could not run")

// Options are the inputs of a preflight check.
type Options struct {
	Work, Partitions, Mem, Time, Cache string
	Pipeline, Profile                  string
	Account, QOS                       string
	CPUs                               int
	Wait, PullTimeout                  time.Duration
}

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
	partitions := strings.FieldsFunc(o.Partitions, func(r rune) bool { return r == ',' || r == ' ' })
	if o.Partitions == "" {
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
	var local []string
	var runOptions string
	if o.Pipeline != "" {
		info, err := inspectPipeline(o.Pipeline, o.Profile, run)
		if info.config != nil {
			fmt.Fprintln(w, "nextflow")
			knownBugs(info.config, run, report)
		}
		if err != nil {
			return false, err
		}
		runOptions = info.setting("runOptions")
		if o.Cache, err = cacheDir(o.Cache, info, work); err != nil {
			return false, err
		}
		images := info.images
		fmt.Fprintf(w, "images (pulled on %s, as Nextflow does)\n", host)
		if len(images) == 0 {
			report("INFO", "nextflow inspect lists no containers")
		} else {
			local = checkImages(images, o.Cache, dir, o.PullTimeout, run, report)
		}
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
		out, err := run(o.Wait, "sbatch", append(append(probeArgs, script, work, probeCache(o.Cache), runOptions), local...)...)
		if errors.Is(err, context.DeadlineExceeded) {
			if out, err := run(30*time.Second, "scancel", "--me", "--name=nfd-probe-"+filepath.Base(dir)); err != nil {
				report("WARN", "could not cancel the probe job: "+command.OneLine(out, err))
			}
			report("SKIP", fmt.Sprintf("probe did not finish within %s and was cancelled; compute node not checked", o.Wait))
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
				report(status, msg)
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

func checkTime(partition, request string, run command.Runner, report func(string, string)) {
	limit, err := run(30*time.Second, "sinfo", "--noheader", "--partition="+partition, "--format=%l")
	if err != nil {
		report("WARN", "could not read the partition time limit")
		return
	}
	limit = strings.TrimSpace(strings.Split(limit, "\n")[0])
	longest, longestOK := slurmSeconds(limit)
	want, wantOK := slurmSeconds(request)
	switch {
	case limit == "infinite":
	case !longestOK || !wantOK:
		report("WARN", fmt.Sprintf("could not compare time %q with the partition limit %q", request, limit))
	case want > longest:
		report("FAIL", fmt.Sprintf("time %s exceeds the partition limit %s", request, limit))
	}
}

// slurmSeconds parses Slurm's time syntax: M, M:S, H:M:S, D-H, D-H:M, D-H:M:S.
func slurmSeconds(s string) (int, bool) {
	days, rest, hasDays := strings.Cut(s, "-")
	if !hasDays {
		days, rest = "0", s
	}
	d, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	var n []int
	for part := range strings.SplitSeq(rest, ":") {
		v, err := strconv.Atoi(part)
		if err != nil {
			return 0, false
		}
		n = append(n, v)
	}
	if len(n) > 3 {
		return 0, false
	}
	var h, m, sec int
	switch {
	case hasDays:
		n = append(n, 0, 0)
		h, m, sec = n[0], n[1], n[2]
	case len(n) == 1:
		m = n[0]
	case len(n) == 2:
		m, sec = n[0], n[1]
	default:
		h, m, sec = n[0], n[1], n[2]
	}
	return ((d*24+h)*60+m)*60 + sec, true
}

// probeCache is the cache the compute node should be able to read. A directory
// that does not exist yet on this host is not checked: Nextflow creates it.
func probeCache(dir string) string {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return ""
	}
	return dir
}
