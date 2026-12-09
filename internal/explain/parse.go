package explain

import (
	"regexp"
	"strings"
)

// task is one Slurm job, or one element of a job array, named in a Nextflow log.
type task struct{ name, jobID, workDir string }

// runLog is what explain needs from a .nextflow.log.
type runLog struct {
	submitted []task          // one per sbatch call
	completed map[string]task // by job ID; array elements appear only here
	retried   map[string]bool // task names Nextflow submitted again
	// Attempts by their work directory's short hash ("3b/c6ff1b"): those
	// Nextflow retried, and the attempt each retry was submitted as.
	retriedHash map[string]bool
	nextAttempt map[string]string
	cached      int               // tasks reused by -resume
	otherExec   int               // tasks submitted, but not through Slurm
	rejected    []string          // sbatch error lines
	pullFailed  map[string]string // image to reason
	timeoutBug  bool              // nextflow-io/nextflow#6517
	abortedBy   string            // task whose failure stopped the run
	killedRest  bool              // Nextflow cancelled running tasks when it stopped
	finished    bool              // Nextflow reached its normal end
	// Files not published, which Nextflow only warns about, and the first.
	unpublished      int
	unpublishedFirst string
	// Nextflow options typed with two dashes, which makes them parameters.
	doubleDashed []string
	// The first reason Nextflow gave for stopping, and the task it concerned.
	stopTask, stopMessage string
}

var (
	submittedLine = regexp.MustCompile(`\[SLURM\] submitted process (.+) > jobId: (\d+); workDir: (.+)`)
	completedLine = regexp.MustCompile(`Task completed > TaskHandler\[jobId: (\d+(?:_\d+)?); id: \d+; name: (.+?); status: .*?; workDir: (.+?)(?: started: .*)?\]`)
	retryLine     = regexp.MustCompile(`Re-submitted process > (.+)`)
	// "[c1/40fd24] NOTE: Process `T (a)` terminated with ... -- Execution is retried (1)"
	retriedNote = regexp.MustCompile(`\[([0-9a-f]{2}/[0-9a-f]{6})\] NOTE: (?:.*?Process ` + "`" + `(.+?)` + "`" + `)?.* -- Execution is retried`)
	// "[99/df319e] Re-submitted process > T (a)"
	resubmitLine  = regexp.MustCompile(`\[([0-9a-f]{2}/[0-9a-f]{6})\] Re-submitted process > (.+)`)
	abortLine     = regexp.MustCompile(`Error executing process > '(.+)'`)
	pullLine      = regexp.MustCompile(`command: (?:apptainer|singularity) +pull .* (\S+) > /dev/null`)
	finalizeLine  = regexp.MustCompile(`ERROR .* - Unexpected error while finalizing task '(.+?)' - cause: (.+)`)
	includeLine   = regexp.MustCompile(`Cannot read config file include: [^\r\n]+`)
	launcherLine  = regexp.MustCompile(`ERROR nextflow\.cli\.Launcher - (.*)`)
	abortedLine   = regexp.MustCompile(`DEBUG nextflow\.cli\.Launcher - Operation aborted`)
	publishLine   = regexp.MustCompile(`WARN +nextflow\.processor\.PublishDir - Failed to publish file: .+?; to: (.+?) \[`)
	commandLine   = regexp.MustCompile(`nextflow\.cli\.Launcher - \$> (.*)`)
	optionAsParam = regexp.MustCompile(`(?:^| )--(profile|resume|params-file|work-dir|stub-run|ansi-log|with-(?:report|trace|timeline|dag|docker|singularity|apptainer|podman|conda|tower|wave))(?:[ =]|$)`)
	scriptLine    = regexp.MustCompile(`ERROR nextflow\.(?:Session|Nextflow|extension\.[A-Za-z]+) - (.*)`)
)

func parseLog(text string) runLog {
	log := runLog{completed: map[string]task{}, retried: map[string]bool{}, pullFailed: map[string]string{},
		retriedHash: map[string]bool{}, nextAttempt: map[string]string{}}
	// Retried attempts of each name, waiting for their re-submission: a retry is
	// logged just before it is queued, so they are paired in order.
	waitingRetry := map[string][]string{}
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
		if m := publishLine.FindStringSubmatch(line); m != nil {
			if log.unpublished == 0 {
				log.unpublishedFirst = m[1]
			}
			log.unpublished++
		}
		if m := commandLine.FindStringSubmatch(line); m != nil {
			for _, o := range optionAsParam.FindAllStringSubmatch(m[1], -1) {
				log.doubleDashed = append(log.doubleDashed, o[1])
			}
		}
		if m := retryLine.FindStringSubmatch(line); m != nil {
			log.retried[m[1]] = true
		}
		if m := retriedNote.FindStringSubmatch(line); m != nil {
			log.retriedHash[m[1]] = true
			if m[2] != "" {
				waitingRetry[m[2]] = append(waitingRetry[m[2]], m[1])
			}
		}
		if m := resubmitLine.FindStringSubmatch(line); m != nil {
			if queue := waitingRetry[m[2]]; len(queue) > 0 {
				log.nextAttempt[queue[0]] = m[1]
				waitingRetry[m[2]] = queue[1:]
			}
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
	log.stopTask, log.stopMessage = stopReason(text)
	return log
}

// stopReason finds the first error Nextflow logged: a task's "Caused by", a
// failure to finalize one, or an error before or outside any task.
func stopReason(text string) (task, message string) {
	lines := strings.Split(text, "\n")
	// next is the first line with text from i on, without the Java class of an
	// exception.
	next := func(i int) string {
		for ; i < len(lines) && i >= 0; i++ {
			if s := strings.TrimSpace(lines[i]); s != "" {
				if class, msg, found := strings.Cut(s, ": "); found && strings.HasSuffix(class, "Exception") && !strings.Contains(class, " ") {
					return msg
				}
				return s
			}
		}
		return ""
	}
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		// Most lines are neither; spare them the patterns below.
		if !strings.Contains(line, "ERROR ") && !strings.Contains(line, "Operation aborted") {
			continue
		}
		if m := abortLine.FindStringSubmatch(line); m != nil {
			for j := i + 1; j < len(lines) && j < i+8; j++ {
				if strings.TrimSpace(lines[j]) == "Caused by:" {
					return m[1], next(j + 1)
				}
			}
			continue
		}
		if m := finalizeLine.FindStringSubmatch(line); m != nil {
			return m[1], strings.TrimSpace(m[2])
		}
		if abortedLine.MatchString(line) {
			return "", next(i + 1)
		}
		m := launcherLine.FindStringSubmatch(line)
		if m == nil {
			m = scriptLine.FindStringSubmatch(line)
		}
		if m != nil {
			// This exception's message is only the path.
			if i+1 < len(lines) {
				if file, found := strings.CutPrefix(strings.TrimSpace(lines[i+1]), "java.nio.file.NoSuchFileException: "); found {
					return "", "No such file or directory: " + file
				}
			}
			if strings.Contains(m[1], "Unable to parse config file") {
				if msg := includeError(text); msg != "" {
					return "", msg
				}
			}
			if msg := strings.TrimSpace(m[1]); msg != "" && !strings.HasPrefix(msg, "@") {
				return "", msg
			}
			return "", next(i + 1)
		}
	}
	return "", ""
}

// includeError is the reason an included configuration file was not read, which
// Nextflow logs below "Unable to parse config file", or "". An untrusted
// certificate is only in the stack trace.
func includeError(text string) string {
	msg := includeLine.FindString(text)
	if msg != "" && strings.Contains(text, "PKIX path building failed") {
		msg += " (PKIX path building failed)"
	}
	return msg
}

// shortHash is how Nextflow names a task in its log: "3b/c6ff1b" for the work
// directory .../3b/c6ff1b226a0892573e61cd3d93d856.
func shortHash(workDir string) string {
	parts := strings.Split(strings.TrimRight(workDir, "/"), "/")
	if len(parts) < 2 || len(parts[len(parts)-1]) < 6 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1][:6]
}
