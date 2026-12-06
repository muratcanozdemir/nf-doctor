// Package explain names the cause of failures after a Nextflow run on Slurm.
package explain

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

func sacct(ids []string, run command.Runner) (map[string]job, error) {
	out, err := run(time.Minute, "sacct", "-X", "-n", "-P", "-j", strings.Join(ids, ","),
		"-o", "JobID,State,ExitCode,ReqMem,Timelimit,Elapsed,NodeList,WorkDir")
	if err != nil {
		return nil, fmt.Errorf("sacct: %w: %s", err, out)
	}
	jobs := map[string]job{}
	for line := range strings.SplitSeq(out, "\n") {
		// WorkDir is last so that a "|" in it does not shift the other fields.
		if f := strings.SplitN(line, "|", 8); len(f) == 8 {
			state, _, _ := strings.Cut(f[1], " ") // "CANCELLED by 1000"
			jobs[f[0]] = job{f[0], state, f[2], f[3], f[4], f[5], f[6], f[7]}
		}
	}
	return jobs, nil
}

// attempt is a task from the log joined with its sacct record.
type attempt struct {
	task
	job
}

// join matches submissions with sacct rows, expanding job arrays.
func join(log runLog, jobs map[string]job) (found []attempt, missing, foreign int) {
	for _, s := range log.submitted {
		var rows []job
		if j, ok := jobs[s.jobID]; ok {
			rows = []job{j}
		} else {
			for _, id := range slices.Sorted(maps.Keys(jobs)) {
				if strings.HasPrefix(id, s.jobID+"_") {
					rows = append(rows, jobs[id])
				}
			}
		}
		if len(rows) == 0 {
			missing++
		}
		for _, j := range rows {
			// Job IDs are reused after a cluster is rebuilt or the counter wraps.
			if j.workDir != "" && j.workDir != s.workDir {
				foreign++
				continue
			}
			t := s
			if element, ok := log.completed[j.id]; ok {
				t = element
			} else if j.id != s.jobID {
				t = task{s.name + " (array element " + j.id + ")", j.id, ""}
			}
			t.jobID = j.id
			found = append(found, attempt{t, j})
		}
	}
	return found, missing, foreign
}

func readEvidence(workDir string) evidence {
	var e evidence
	if workDir == "" {
		return e
	}
	if info, err := os.Stat(workDir); err != nil || !info.IsDir() {
		return e
	}
	e.dirVisible = true
	if data, err := os.ReadFile(filepath.Join(workDir, ".exitcode")); err == nil {
		e.exitFile = strings.TrimSpace(string(data))
	}
	for _, name := range []string{".command.err", ".command.log"} {
		if e.stderr = tail(filepath.Join(workDir, name), 5); e.stderr != "" {
			break
		}
	}
	return e
}

// tail returns the last n lines of a file, reading at most its last 64 KiB.
func tail(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }() // read-only
	if info, err := f.Stat(); err == nil && info.Size() > 64<<10 {
		if _, err := f.Seek(-64<<10, io.SeekEnd); err != nil {
			return ""
		}
	}
	data, err := io.ReadAll(f)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// ErrIncomplete means no failure was found, but not everything could be checked.
var ErrIncomplete = errors.New("could not check everything")

// Run reads a Nextflow log and writes a report. It returns false if it found a failure.
func Run(logPath string, run command.Runner, w io.Writer) (bool, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return false, err
	}
	log := parseLog(string(data))
	ok := true
	if log.timeoutBug {
		ok = false
		fmt.Fprintln(w, "Nextflow crashed before pulling an image: a bug in 25.10.0 (nextflow-io/nextflow#6517).\n"+
			"    Upgrade to 25.10.1 or later, or set apptainer.pullTimeout = '20 min'.")
	}
	for _, image := range slices.Sorted(maps.Keys(log.pullFailed)) {
		ok = false
		fmt.Fprintf(w, "Nextflow could not pull %s on the launch host.\n    %s\n", image, log.pullFailed[image])
	}
	if len(log.rejected) > 0 {
		ok = false
		fmt.Fprintln(w, "Slurm rejected a submission. Check the request with `nf-doctor preflight`.")
		for _, msg := range log.rejected {
			fmt.Fprintf(w, "    %s\n", msg)
		}
	}
	if len(log.submitted) == 0 {
		switch {
		case !ok:
			return false, nil
		case log.otherExec > 0:
			return false, fmt.Errorf("%s ran %d tasks, none through Slurm", logPath, log.otherExec)
		case log.cached > 0:
			fmt.Fprintf(w, "Nothing to explain: all %d tasks were cached.\n", log.cached)
			return true, nil
		}
		return false, fmt.Errorf("no Slurm submissions found in %s", logPath)
	}
	ids := make([]string, 0, len(log.submitted))
	for _, t := range log.submitted {
		ids = append(ids, t.jobID)
	}
	jobs, err := sacct(ids, run)
	if err != nil {
		return false, err
	}
	attempts, missing, foreign := join(log, jobs)
	running, recovered := 0, 0
	for i, a := range attempts {
		e := readEvidence(a.task.workDir)
		result, cause := diagnose(a.job, e)
		switch result {
		case unfinished:
			running++
		case failed:
			if log.retried[a.name] && slices.ContainsFunc(attempts[i+1:], func(later attempt) bool {
				return later.name == a.name && later.state == "COMPLETED"
			}) {
				recovered++
				fmt.Fprintf(w, "\n%s (job %s) failed, then succeeded on retry.\n  %s\n", a.name, a.id, cause)
				continue
			}
			ok = false
			report(w, a, e, cause)
		}
	}
	if running > 0 {
		fmt.Fprintf(w, "\n%d job(s) are still pending or running.\n", running)
	}
	switch {
	case foreign > 0:
		return ok, incomplete(ok, "%d job ID(s) in sacct belong to another run: is this log from an earlier cluster?", foreign)
	case missing > 0:
		return ok, incomplete(ok, "sacct has no record of %d of %d submissions (is accounting enabled, and is this the right cluster?)", missing, len(log.submitted))
	case running > 0:
		return ok, incomplete(ok, "run it again when the jobs have finished")
	}
	if ok {
		fmt.Fprintf(w, "No failed Slurm jobs among %d.\n", len(attempts)-recovered)
	}
	return ok, nil
}

// incomplete keeps a found failure as the result; otherwise it is an error.
func incomplete(ok bool, format string, args ...any) error {
	if !ok {
		return nil
	}
	return fmt.Errorf("%w: "+format, append([]any{ErrIncomplete}, args...)...)
}

func report(w io.Writer, a attempt, e evidence, cause string) {
	exit := e.exitFile
	if exit == "" {
		exit = "missing"
	}
	dir := a.task.workDir
	if dir == "" {
		dir = "unknown"
	}
	fmt.Fprintf(w, "\n%s (job %s)\n  %s\n  slurm: %s %s on %s\n  .exitcode: %s\n  work dir: %s\n",
		a.name, a.id, cause, a.state, a.exit, a.node, exit, dir)
	if e.stderr != "" {
		for line := range strings.SplitSeq(e.stderr, "\n") {
			fmt.Fprintf(w, "    | %s\n", line)
		}
	}
}
