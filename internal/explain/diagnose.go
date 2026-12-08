package explain

import (
	"fmt"
	"strconv"
	"strings"
)

// job is one row of sacct output.
type job struct {
	id, state, exit, reqMem, limit, elapsed, node, end, workDir string
	maxRSS                                                      float64 // MB, from the job's steps; 0 if unknown
	cpus, cpuSeconds                                            int     // allocated CPUs, CPU time used
}

// evidence is what the task left in its work directory.
type evidence struct {
	dirVisible bool
	exitFile   string  // content of .exitcode, "" if missing
	stderr     string  // end of .command.err
	errorText  string  // more of it, to recognise known errors in
	peakMB     float64 // peak_rss from .command.trace, 0 if absent
}

type outcome int

const (
	succeeded outcome = iota
	unfinished
	failed
)

// diagnose applies fixed rules in order and names the cause of a failure.
func diagnose(j job, e evidence) (outcome, string) {
	switch j.state {
	case "PENDING", "RUNNING", "CONFIGURING", "COMPLETING", "SUSPENDED", "REQUEUED", "RESIZING":
		return unfinished, ""
	case "COMPLETED":
		if e.exitFile == "" || e.exitFile == "0" {
			return succeeded, ""
		}
		return failed, "Slurm reports success but the task script exited " + e.exitFile + ". See .command.err."
	case "OUT_OF_MEMORY":
		return failed, fmt.Sprintf("Ran out of memory: Slurm's cgroup limit was reached (requested %s). Raise the process memory.", j.reqMem)
	case "TIMEOUT":
		return failed, fmt.Sprintf("Hit the time limit of %s. Raise the process time.", j.limit)
	case "NODE_FAIL":
		return failed, "The node failed. Retry, and tell the cluster admins if it recurs on this node."
	case "BOOT_FAIL":
		return failed, "The node did not boot. Retry, and tell the cluster admins."
	case "PREEMPTED":
		return failed, "Preempted by a higher-priority job. Retry, or use a partition or QOS that is not preemptible."
	case "DEADLINE":
		return failed, "Could not finish before the job's deadline."
	case "CANCELLED":
		return failed, "The job was cancelled, by a user, an admin, or Nextflow aborting the run. Look for an earlier failure first."
	}
	switch {
	case j.exit == "12:0":
		return failed, fmt.Sprintf("Stopped by SIGUSR2, which Nextflow asks Slurm to send shortly before the time limit (limit %s, ran %s). "+
			"Slurm can deliver it early, so very short limits fail sooner than expected. Raise the process time.", j.limit, j.elapsed)
	case strings.Contains(e.stderr, "No space left on device"):
		return failed, "A filesystem filled up. Check the work directory and TMPDIR on the node."
	case strings.Contains(e.stderr, "Disk quota exceeded"):
		return failed, "A disk quota was reached. Free space or ask for a larger quota."
	case e.exitFile == "127":
		return failed, "A command was not found. Check the container or environment of this process."
	case e.exitFile == "126":
		return failed, "A command was found but could not be executed. Check permissions and the interpreter line."
	case !e.dirVisible:
		return failed, "The work directory is not visible from this host: it was removed, or run explain where it is mounted."
	}
	if n := signal(j.exit); n != 0 && e.exitFile == "" {
		return failed, fmt.Sprintf("Killed by signal %d before the wrapper could write .exitcode.", n)
	}
	switch e.exitFile {
	case "":
		return failed, "No .exitcode was written: the job died before the wrapper finished."
	case "0":
		return failed, "The task script succeeded but the job failed afterwards. See .command.log for the wrapper's own errors."
	default:
		return failed, "The task script exited " + e.exitFile + ". This is an error from the tool itself; see its output."
	}
}

// signal reads the signal number from sacct's "code:signal" exit field.
func signal(exit string) int {
	_, s, _ := strings.Cut(exit, ":")
	n, _ := strconv.Atoi(s)
	return n
}
