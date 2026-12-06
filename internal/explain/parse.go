package explain

import (
	"regexp"
	"strings"
)

// task is one Slurm job, or one element of a job array, named in a Nextflow log.
type task struct{ name, jobID, workDir string }

// runLog is what explain needs from a .nextflow.log.
type runLog struct {
	submitted  []task            // one per sbatch call
	completed  map[string]task   // by job ID; array elements appear only here
	retried    map[string]bool   // task names Nextflow submitted again
	cached     int               // tasks reused by -resume
	otherExec  int               // tasks submitted, but not through Slurm
	rejected   []string          // sbatch error lines
	pullFailed map[string]string // image to reason
	timeoutBug bool              // nextflow-io/nextflow#6517
	abortedBy  string            // task whose failure stopped the run
	killedRest bool              // Nextflow cancelled running tasks when it stopped
	finished   bool              // Nextflow reached its normal end
}

var (
	submittedLine = regexp.MustCompile(`\[SLURM\] submitted process (.+) > jobId: (\d+); workDir: (.+)`)
	completedLine = regexp.MustCompile(`Task completed > TaskHandler\[jobId: (\d+(?:_\d+)?); id: \d+; name: (.+?); status: .*?; workDir: (.+?)(?: started: .*)?\]`)
	retryLine     = regexp.MustCompile(`Re-submitted process > (.+)`)
	abortLine     = regexp.MustCompile(`Error executing process > '(.+)'`)
	pullLine      = regexp.MustCompile(`command: (?:apptainer|singularity) +pull .* (\S+) > /dev/null`)
)

func parseLog(text string) runLog {
	log := runLog{completed: map[string]task{}, retried: map[string]bool{}, pullFailed: map[string]string{}}
	// https://github.com/nextflow-io/nextflow/issues/6517
	log.timeoutBug = strings.Contains(text, `because "this.pullTimeout" is null`)
	seenRejection := map[string]bool{}
	image, slurm, all := "", 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		msg := strings.TrimSpace(line)
		switch {
		case strings.Contains(line, "] Submitted process > "), strings.Contains(line, "] Re-submitted process > "):
			all++
		case strings.Contains(line, "] Cached process > "):
			log.cached++
		}
		if m := submittedLine.FindStringSubmatch(line); m != nil {
			log.submitted = append(log.submitted, task{m[1], m[2], m[3]})
			slurm++
		}
		if m := completedLine.FindStringSubmatch(line); m != nil {
			log.completed[m[1]] = task{m[2], m[1], m[3]}
		}
		if m := abortLine.FindStringSubmatch(line); m != nil && log.abortedBy == "" {
			log.abortedBy = m[1]
		}
		switch {
		case strings.Contains(line, "Killing running tasks"):
			log.killedRest = true
		case strings.Contains(line, "Execution complete -- Goodbye"):
			log.finished = true
		}
		if m := retryLine.FindStringSubmatch(line); m != nil {
			log.retried[m[1]] = true
		}
		if strings.HasPrefix(msg, "sbatch: error:") && !seenRejection[msg] {
			seenRejection[msg] = true
			log.rejected = append(log.rejected, msg)
		}
		if m := pullLine.FindStringSubmatch(line); m != nil {
			image = m[1]
			if log.pullFailed[image] == "" {
				log.pullFailed[image] = "no reason in the log"
			}
		} else if image != "" && strings.Contains(line, "FATAL:") {
			log.pullFailed[image] = msg
			image = ""
		}
	}
	// Array submissions log one [SLURM] line for many tasks, so only a log with
	// no Slurm submission at all is attributed to another executor.
	if slurm == 0 {
		log.otherExec = all
	}
	return log
}
