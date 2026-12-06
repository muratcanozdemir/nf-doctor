// Package explain names the cause of failures after a Nextflow run on Slurm.
package explain

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

type task struct{ name, jobID, workDir string }

type job struct{ state, exit, reqMem, limit, elapsed, node string }

var submitted = regexp.MustCompile(`\[SLURM\] submitted process (.+) > jobId: (\d+); workDir: (.+)`)

// parseLog returns the submitted Slurm tasks and any sbatch rejection messages.
func parseLog(text string) (tasks []task, rejected []string) {
	seen := map[string]bool{}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := submitted.FindStringSubmatch(line); m != nil {
			tasks = append(tasks, task{m[1], m[2], m[3]})
		}
		if msg := strings.TrimSpace(line); strings.HasPrefix(msg, "sbatch: error:") && !seen[msg] {
			seen[msg] = true
			rejected = append(rejected, msg)
		}
	}
	return
}

var pullFailed = regexp.MustCompile(`command: (?:apptainer|singularity) +pull .* (\S+) > /dev/null`)

// parsePullFailures maps each image Nextflow failed to pull to the reason.
func parsePullFailures(text string) map[string]string {
	failed := map[string]string{}
	image := ""
	for line := range strings.SplitSeq(text, "\n") {
		if m := pullFailed.FindStringSubmatch(line); m != nil {
			image = m[1]
			if failed[image] == "" {
				failed[image] = "no reason in the log"
			}
		} else if image != "" && strings.Contains(line, "FATAL:") {
			failed[image] = strings.TrimSpace(line)
			image = ""
		}
	}
	return failed
}

func sacct(ids []string, run command.Runner) (map[string]job, error) {
	out, err := run(time.Minute, "sacct", "-X", "-n", "-P", "-j", strings.Join(ids, ","),
		"-o", "JobIDRaw,State,ExitCode,ReqMem,Timelimit,Elapsed,NodeList")
	if err != nil {
		return nil, fmt.Errorf("sacct: %w: %s", err, out)
	}
	jobs := map[string]job{}
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Split(line, "|"); len(f) == 7 {
			state, _, _ := strings.Cut(f[1], " ") // "CANCELLED by 1000"
			jobs[f[0]] = job{state, f[2], f[3], f[4], f[5], f[6]}
		}
	}
	return jobs, nil
}

// diagnose applies the rules in order. exitFile is the content of .exitcode, or
// "" if it is missing. It returns "" when the task did not fail.
func diagnose(j job, exitFile string) string {
	switch {
	case j.state == "PENDING" || j.state == "RUNNING":
		return ""
	case j.state == "OUT_OF_MEMORY":
		return fmt.Sprintf("Ran out of memory: Slurm's cgroup limit was reached (requested %s). Raise the process memory.", j.reqMem)
	case j.state == "TIMEOUT":
		return fmt.Sprintf("Hit the time limit of %s. Raise the process time.", j.limit)
	case j.state == "FAILED" && j.exit == "12:0":
		return fmt.Sprintf("Stopped by SIGUSR2, which Nextflow asks Slurm to send shortly before the time limit (limit %s, ran %s). "+
			"Slurm can deliver it early, so very short limits fail sooner than expected. Raise the process time.", j.limit, j.elapsed)
	case j.state == "NODE_FAIL":
		return "The node failed. Retry, and tell the cluster admins if it recurs on this node."
	case j.state == "CANCELLED":
		return "The job was cancelled, by a user, an admin, or Nextflow aborting the run. Look for an earlier failure first."
	case exitFile == "127":
		return "A command was not found. Check the container or environment of this process."
	case exitFile == "126":
		return "A command was found but could not be executed. Check permissions and the interpreter line."
	case j.state == "COMPLETED" && (exitFile == "0" || exitFile == ""):
		return ""
	case j.state == "COMPLETED":
		return "Slurm reports success but the task script exited " + exitFile + ". See .command.err."
	case exitFile == "":
		return "No .exitcode was written: the job died before the wrapper finished, or the work directory is not visible from this host."
	default:
		return "No rule matches. See the evidence below."
	}
}

// Run reads a Nextflow log and writes a report. It returns false if it found a failure.
func Run(logPath string, run command.Runner, w io.Writer) (bool, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return false, err
	}
	tasks, rejected := parseLog(string(data))
	pulls := parsePullFailures(string(data))
	// https://github.com/nextflow-io/nextflow/issues/6517
	timeoutBug := strings.Contains(string(data), `because "this.pullTimeout" is null`)
	if len(tasks) == 0 && len(rejected) == 0 && len(pulls) == 0 && !timeoutBug {
		return false, fmt.Errorf("no Slurm submissions found in %s", logPath)
	}
	ok := true
	if timeoutBug {
		ok = false
		fmt.Fprintln(w, "Nextflow crashed before pulling an image: a bug in 25.10.0 (nextflow-io/nextflow#6517).\n"+
			"    Upgrade to 25.10.1 or later, or set apptainer.pullTimeout = '20 min'.")
	}
	for _, image := range slices.Sorted(maps.Keys(pulls)) {
		ok = false
		fmt.Fprintf(w, "Nextflow could not pull %s on the launch host.\n    %s\n", image, pulls[image])
	}
	if len(rejected) > 0 {
		ok = false
		fmt.Fprintf(w, "Slurm rejected a submission. Check the request with `nf-doctor preflight`.\n")
		for _, msg := range rejected {
			fmt.Fprintf(w, "    %s\n", msg)
		}
	}
	if len(tasks) == 0 {
		return ok, nil
	}
	var ids []string
	for _, t := range tasks {
		ids = append(ids, t.jobID)
	}
	jobs, err := sacct(ids, run)
	if err != nil {
		return false, err
	}
	unknown := 0
	for _, t := range tasks {
		j, found := jobs[t.jobID]
		if !found {
			unknown++
			continue
		}
		exit, _ := os.ReadFile(filepath.Join(t.workDir, ".exitcode"))
		exitFile := strings.TrimSpace(string(exit))
		cause := diagnose(j, exitFile)
		if cause == "" {
			continue
		}
		ok = false
		fmt.Fprintf(w, "\n%s (job %s)\n  %s\n  slurm: %s %s on %s\n  .exitcode: %s\n  work dir: %s\n",
			t.name, t.jobID, cause, j.state, j.exit, j.node, orNone(exitFile), t.workDir)
		for _, line := range tail(filepath.Join(t.workDir, ".command.err"), 5) {
			fmt.Fprintf(w, "    | %s\n", line)
		}
	}
	if unknown > 0 {
		return false, fmt.Errorf("sacct has no record of %d of %d jobs (is accounting enabled, and is this the right cluster?)", unknown, len(tasks))
	}
	if ok {
		fmt.Fprintf(w, "No failed Slurm jobs among %d submitted.\n", len(tasks))
	}
	return ok, nil
}

func orNone(s string) string {
	if s == "" {
		return "missing"
	}
	return s
}

func tail(path string, n int) []string {
	data, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return lines[max(0, len(lines)-n):]
}
