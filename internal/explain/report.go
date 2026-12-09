package explain

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/advice"
	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// ErrIncomplete means no failure was found, but not everything could be checked.
var ErrIncomplete = errors.New("could not check everything")

// Report is what explain found about one run. It is written as text, or as
// JSON with -json; the JSON field names are part of nf-doctor's interface.
type Report struct {
	Log    string `json:"log"`
	Result string `json:"result"` // ok, failed or incomplete
	// Why the result is incomplete, if it is.
	Incomplete string `json:"incomplete,omitempty"`
	// Problems before any task ran: Nextflow bugs, image pulls, refused submissions.
	Launch []LaunchProblem `json:"launch_problems,omitempty"`
	// Mistakes that fail nothing, such as an option typed as a parameter.
	Notes []string `json:"notes,omitempty"`
	// Set when the Nextflow process itself died: its log stops without an end.
	Lost *Lost `json:"nextflow_lost,omitempty"`
	// The task whose failure made Nextflow stop the run.
	StoppedBy *Failure `json:"stopped_by,omitempty"`
	// The name of that task, also when sacct has no record of it.
	StoppedByTask string `json:"stopped_by_task,omitempty"`
	// Tasks Nextflow cancelled when it stopped the run.
	Cancelled []string `json:"cancelled_by_nextflow,omitempty"`
	// Other failures, grouped by process and cause.
	Failures []Group `json:"failures,omitempty"`
	// Failures that a retry then made good.
	Recovered []Failure `json:"recovered_by_retry,omitempty"`
	// Jobs still pending, with Slurm's reason.
	Waiting []Waiting `json:"waiting,omitempty"`
	// Running jobs that have used almost none of the CPU time they hold.
	Idle []Idle `json:"idle,omitempty"`
	// Jobs not finished yet, pending or running.
	Unfinished  int          `json:"unfinished"`
	Suggestions []Suggestion `json:"suggestions,omitempty"`
	Jobs        int          `json:"jobs"`
	Cached      int          `json:"cached_tasks"`

	attempts []attempt // for the text and the bundle
}

// LaunchProblem is a failure before or outside any task.
type LaunchProblem struct {
	// nextflow_bug, image_pull, submission_refused, publish_failed or nextflow_error
	Kind    string   `json:"kind"`
	Message string   `json:"message"`
	Details []string `json:"details,omitempty"`
	Fix     string   `json:"fix,omitempty"`
}

// Lost describes a run whose Nextflow process died.
type Lost struct {
	LogEnds time.Time `json:"log_ends"`
	// Jobs it submitted that are still pending or running, unattended.
	Unfinished int `json:"unfinished"`
}

// Failure is one failed Slurm job and its diagnosis.
type Failure struct {
	Task     string   `json:"task"`
	Process  string   `json:"process"`
	Job      string   `json:"job"`
	Cause    string   `json:"cause"`
	Fix      string   `json:"fix,omitempty"` // when the cause alone does not say
	State    string   `json:"slurm_state"`
	Exit     string   `json:"slurm_exit"`
	Node     string   `json:"node"`
	WorkDir  string   `json:"work_dir"`
	ExitFile string   `json:"exitcode,omitempty"` // "" when .exitcode is missing
	Stderr   []string `json:"stderr,omitempty"`
	Memory   *Memory  `json:"memory,omitempty"` // when it bears on the failure
	Time     *Time    `json:"time,omitempty"`   // likewise
	note     string   // the memory sampling caveat, for the text
}

// Memory is what a task asked for and the most it was seen to use.
type Memory struct {
	RequestedMB float64 `json:"requested_mb"`
	PeakMB      float64 `json:"peak_mb,omitempty"`
}

// Time is a task's limit and how long it ran.
type Time struct {
	LimitSeconds   int `json:"limit_seconds"`
	ElapsedSeconds int `json:"elapsed_seconds"`
}

// Group is a process that failed one or more times for the same cause.
type Group struct {
	Process string   `json:"process"`
	Cause   string   `json:"cause"`
	Jobs    []string `json:"jobs"`
	First   Failure  `json:"first"`
}

// Waiting is a job Slurm has not started.
type Waiting struct {
	Task    string `json:"task"`
	Job     string `json:"job"`
	Reason  string `json:"reason"`
	Meaning string `json:"meaning,omitempty"`
	// The job will not start while the limit or setting stays as it is.
	NeverStarts bool `json:"never_starts"`
}

// Idle is a running job that holds CPUs and uses almost none of their time: it
// may be waiting on a download, a lock or a mount, or hung.
type Idle struct {
	Task           string  `json:"task"`
	Job            string  `json:"job"`
	ElapsedSeconds int     `json:"elapsed_seconds"`
	CPUs           int     `json:"cpus"`
	CPUPercent     float64 `json:"cpu_percent"`
}

// Suggestion is configuration for a process that ran out of memory or time.
type Suggestion struct {
	Process string `json:"process"`
	Memory  string `json:"memory,omitempty"`
	Time    string `json:"time,omitempty"`
}

// OK reports whether the run had no failure explain could name.
func (r *Report) OK() bool { return r.Result != "failed" }

// Analyze reads a Nextflow log and asks Slurm about its jobs.
func Analyze(logPath string, run command.Runner) (*Report, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(logPath)
	if err != nil {
		return nil, err
	}
	log := parseLog(string(data))
	r := &Report{Log: logPath, Cached: log.cached}
	if log.timeoutBug {
		r.Launch = append(r.Launch, LaunchProblem{Kind: "nextflow_bug",
			Message: "Nextflow crashed before pulling an image: a bug in 25.10.0 (nextflow-io/nextflow#6517).",
			Details: []string{"Upgrade to 25.10.1 or later, or set apptainer.pullTimeout = '20 min'."}})
	}
	for _, image := range slices.Sorted(maps.Keys(log.pullFailed)) {
		r.Launch = append(r.Launch, LaunchProblem{Kind: "image_pull",
			Message: fmt.Sprintf("Nextflow could not pull %s on the launch host.", image), Details: []string{log.pullFailed[image]},
			Fix: "Check the image name, and run apptainer (or singularity) pull on it by hand on that host."})
	}
	if len(log.rejected) > 0 {
		p := LaunchProblem{Kind: "submission_refused",
			Message: "Slurm rejected a submission. Check the request with `nf-doctor preflight`.", Details: log.rejected}
		if a, ok := advice.Sbatch(strings.Join(log.rejected, "\n")); ok {
			p.Fix = a.Fix
		}
		r.Launch = append(r.Launch, p)
	}
	if log.unpublished > 0 {
		r.Launch = append(r.Launch, LaunchProblem{Kind: "publish_failed",
			Message: fmt.Sprintf("Nextflow could not publish %d file(s) and carried on, so they are missing from the output directory.", log.unpublished),
			Details: []string{"first: " + log.unpublishedFirst},
			Fix:     "Check that you can write there from the host that runs Nextflow, and that it has space; the log gives the reason. Then run again with -resume."})
	}
	for _, option := range log.doubleDashed {
		r.Notes = append(r.Notes, fmt.Sprintf("--%s was given with two dashes, which makes it a pipeline parameter that Nextflow ignores: use -%s.", option, option))
	}
	if len(log.submitted) == 0 {
		// An error is why there are no submissions, unless something above says so
		// already or the run used another executor.
		if p, ok := stopProblem(log, "Nextflow stopped before submitting any job"); ok && len(r.Launch) == 0 && log.otherExec == 0 {
			r.Launch = append(r.Launch, p)
		}
		switch {
		case len(r.Launch) > 0:
			r.Result = "failed"
			return r, nil
		case log.otherExec > 0:
			return nil, fmt.Errorf("%s ran %d tasks, none through Slurm", logPath, log.otherExec)
		case log.cached > 0:
			r.Result = "ok"
			return r, nil
		}
		return nil, fmt.Errorf("no Slurm submissions found in %s", logPath)
	}
	ids := make([]string, 0, len(log.submitted))
	for _, t := range log.submitted {
		ids = append(ids, t.jobID)
	}
	jobs, err := sacct(ids, run)
	if err != nil {
		return nil, err
	}
	addPending(log, jobs, run)
	attempts, missing, foreign := join(log, jobs)
	r.attempts = attempts

	var failures, recovered []finding
	var ok, pending, running []attempt
	for i, a := range attempts {
		e := readEvidence(a.task.workDir)
		result, cause := diagnose(a.job, e)
		switch result {
		case unfinished:
			r.Unfinished++
			if longRunning(a) {
				running = append(running, a)
			}
			if a.state == "PENDING" {
				pending = append(pending, a)
			}
		case succeeded:
			ok = append(ok, a)
		case failed:
			f := finding{attempt: a, evidence: e, cause: cause}
			// What the task itself said is more specific than its exit code, except
			// for 126 and 127, which already say what went wrong.
			if a.state == "FAILED" && !slices.Contains([]string{"", "0"}, e.exitFile) {
				read := advice.Task
				if e.exitFile == "126" || e.exitFile == "127" {
					read = advice.Command
				} else if found, ok := advice.Command(e.errorText); ok {
					f.cause, f.fix = found.Cause, found.Fix
				}
				if found, ok := read(e.errorText); ok {
					f.cause, f.fix = found.Cause, found.Fix
				}
			}
			if recoveredByRetry(log, attempts, i) {
				recovered = append(recovered, f)
				continue
			}
			failures = append(failures, f)
		}
	}
	r.Jobs = len(attempts) - len(recovered)
	if !log.finished && log.abortedBy == "" && time.Since(info.ModTime()) > StaleAfter {
		r.Lost = &Lost{LogEnds: info.ModTime(), Unfinished: r.Unfinished}
	}
	r.Waiting = waiting(pending, run)
	r.Idle = idleJobs(running, run)
	r.story(log, failures, recovered)
	// Nextflow can fail a task whose job succeeded, or that never got one: an
	// output is missing, an input cannot be staged, publishing fails.
	if r.StoppedBy == nil && (log.stopTask != "" || log.finished) {
		what := "Nextflow stopped the run"
		if log.stopTask != "" {
			what += " on " + log.stopTask + ", not because its Slurm job failed"
		}
		if p, ok := stopProblem(log, what); ok && len(log.rejected) == 0 {
			r.Launch = append(r.Launch, p)
		}
	}
	r.Suggestions = suggest(append(append([]finding{}, failures...), recovered...), ok)

	stuck := slices.ContainsFunc(r.Waiting, func(w Waiting) bool { return w.NeverStarts })
	r.Result = "ok"
	if len(r.Launch) > 0 || len(failures) > 0 || r.Lost != nil || stuck {
		r.Result = "failed"
		return r, nil
	}
	switch {
	case foreign > 0:
		r.Incomplete = fmt.Sprintf("%d job ID(s) in sacct belong to another run: is this log from an earlier cluster?", foreign)
	case missing > 0:
		r.Incomplete = fmt.Sprintf("sacct has no record of %d of %d submissions (is accounting enabled, and is this the right cluster?)", missing, len(log.submitted))
	case r.Unfinished > 0:
		r.Incomplete = "run it again when the jobs have finished"
	}
	if r.Incomplete != "" {
		r.Result = "incomplete"
	}
	return r, nil
}

// stopProblem is the error Nextflow logged, unless it only says that a task or
// a submission failed, which the jobs and sbatch's message explain better.
func stopProblem(log runLog, what string) (LaunchProblem, bool) {
	msg := log.stopMessage
	if msg == "" || strings.Contains(msg, "terminated with an error exit status") ||
		strings.Contains(msg, "terminated for an unknown reason") || strings.Contains(msg, "exceeded running time limit") ||
		strings.Contains(msg, "Failed to submit process") || strings.Contains(msg, "pull singularity image") ||
		strings.Contains(msg, "pullTimeout") {
		return LaunchProblem{}, false
	}
	p := LaunchProblem{Kind: "nextflow_error", Message: what + ".", Details: []string{msg}}
	if a, ok := advice.Nextflow(msg); ok {
		p.Message = what + ": " + a.Cause
		p.Fix = a.Fix
	}
	return p, true
}

// story sorts the failures: the task the run stopped on, the tasks cancelled
// as a result, and the rest grouped by process and cause.
func (r *Report) story(log runLog, failures, recovered []finding) {
	var root *finding
	for i := range failures {
		if failures[i].name == log.abortedBy {
			root = &failures[i]
			break
		}
	}
	r.StoppedByTask = log.abortedBy
	if root != nil {
		f := root.failure()
		r.StoppedBy = &f
	}
	byKey := map[string]int{}
	for _, f := range failures {
		switch {
		case root != nil && f.jobID == root.jobID:
		case log.killedRest && f.state == "CANCELLED" && (root == nil || f.end >= root.end):
			r.Cancelled = append(r.Cancelled, f.name)
		default:
			key := f.process() + "\x00" + f.cause
			i, seen := byKey[key]
			if !seen {
				i = len(r.Failures)
				byKey[key] = i
				r.Failures = append(r.Failures, Group{Process: f.process(), Cause: f.cause, First: f.failure()})
			}
			r.Failures[i].Jobs = append(r.Failures[i].Jobs, f.jobID)
		}
	}
	for _, f := range recovered {
		r.Recovered = append(r.Recovered, f.failure())
	}
}

func (f finding) failure() Failure {
	out := Failure{Task: f.name, Process: f.process(), Job: f.jobID, Cause: f.cause, Fix: f.fix, State: f.state, Exit: f.exit,
		Node: f.node, WorkDir: f.task.workDir, ExitFile: f.exitFile}
	if f.stderr != "" {
		out.Stderr = strings.Split(f.stderr, "\n")
	}
	timedOut := f.state == "TIMEOUT" || f.exit == "12:0"
	if req, ok := slurm.MB(f.reqMem); ok && req > 0 {
		peak := max(f.maxRSS, f.peakMB)
		oom := f.state == "OUT_OF_MEMORY"
		if oom || peak >= 0.8*req {
			out.Memory = &Memory{RequestedMB: req, PeakMB: peak}
		}
		if oom && peak > 0 && peak < 0.8*req {
			out.note = "Slurm samples memory every 30 s by default and misses short spikes"
		}
	}
	limit, limitOK := slurm.Seconds(f.limit)
	ran, ranOK := slurm.Seconds(f.elapsed)
	if limitOK && ranOK && limit > 0 && (timedOut || ran*10 >= limit*8) {
		out.Time = &Time{LimitSeconds: limit, ElapsedSeconds: ran}
	}
	return out
}

// addPending adds the submissions that accounting has no record of but squeue
// lists as pending. Slurm may record a job in accounting only once it is
// eligible to start, so a held job, or one over a limit, can be missing there.
func addPending(log runLog, jobs map[string]job, run command.Runner) {
	known := func(id string) bool {
		if _, ok := jobs[id]; ok {
			return true
		}
		for other := range jobs {
			if strings.HasPrefix(other, id+"_") {
				return true
			}
		}
		return false
	}
	var unknown []task
	for _, s := range log.submitted {
		if !known(s.jobID) {
			unknown = append(unknown, s)
		}
	}
	if len(unknown) == 0 {
		return
	}
	ids := make([]string, 0, len(unknown))
	for _, s := range unknown {
		ids = append(ids, s.jobID)
	}
	out, err := run(time.Minute, "squeue", "--noheader", "--jobs="+strings.Join(ids, ","), "--format=%i|%T")
	if err != nil {
		return // jobs that have left the queue make squeue fail; accounting is all there is
	}
	pending := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		if id, state, ok := strings.Cut(strings.TrimSpace(line), "|"); ok && state == "PENDING" {
			pending[id] = true
		}
	}
	for _, s := range unknown {
		if pending[s.jobID] {
			jobs[s.jobID] = job{id: s.jobID, state: "PENDING", workDir: s.workDir}
		}
	}
}

// waiting asks Slurm why pending jobs have not started.
func waiting(pending []attempt, run command.Runner) []Waiting {
	if len(pending) == 0 {
		return nil
	}
	ids := make([]string, 0, len(pending))
	for _, a := range pending {
		ids = append(ids, a.jobID)
	}
	out, err := run(time.Minute, "squeue", "--noheader", "--jobs="+strings.Join(ids, ","), "--format=%i|%T|%r")
	reasons := map[string]string{}
	if err == nil {
		for line := range strings.SplitSeq(out, "\n") {
			f := strings.Split(strings.TrimSpace(line), "|")
			if len(f) == 3 && f[1] == "PENDING" {
				reasons[f[0]] = f[2]
			}
		}
	}
	var list []Waiting
	for _, a := range pending {
		reason := reasons[a.jobID]
		if reason == "" {
			reason = "unknown"
		}
		list = append(list, Waiting{Task: a.name, Job: a.jobID, Reason: reason,
			Meaning: slurm.PendingMeaning(reason), NeverStarts: slurm.NeverStarts(reason)})
	}
	return list
}

// suggest turns memory and time failures into configuration, sized from what
// the failed and successful tasks of each process show.
func suggest(failures []finding, succeeded []attempt) []Suggestion {
	peakOK := map[string]float64{}
	longestOK := map[string]int{}
	for _, a := range succeeded {
		peakOK[a.process()] = max(peakOK[a.process()], a.maxRSS)
		if s, ok := slurm.Seconds(a.elapsed); ok {
			longestOK[a.process()] = max(longestOK[a.process()], s)
		}
	}
	memory := map[string]float64{}
	limit := map[string]int{}
	for _, f := range failures {
		p := f.process()
		switch {
		case f.state == "OUT_OF_MEMORY":
			req, ok := slurm.MB(f.reqMem)
			if !ok {
				continue
			}
			// The failed input was larger than any that fit, so double the
			// request, or more if even successful tasks came close to it.
			want := max(2*req, 1.25*max(f.maxRSS, f.peakMB), 1.25*peakOK[p])
			memory[p] = max(memory[p], roundMB(want))
		case f.state == "TIMEOUT" || f.exit == "12:0":
			l, ok := slurm.Seconds(f.limit)
			if !ok {
				continue
			}
			limit[p] = max(limit[p], roundSeconds(max(2*l, longestOK[p]*3/2)))
		}
	}
	processes := slices.Collect(maps.Keys(memory))
	for p := range limit {
		if _, seen := memory[p]; !seen {
			processes = append(processes, p)
		}
	}
	slices.Sort(processes)
	var list []Suggestion
	for _, p := range processes {
		s := Suggestion{Process: p}
		if mb, ok := memory[p]; ok {
			s.Memory = nextflowMemory(mb)
		}
		if secs, ok := limit[p]; ok {
			s.Time = nextflowTime(secs)
		}
		list = append(list, s)
	}
	return list
}

// roundMB rounds up to whole gigabytes, or to 256 MB below one gigabyte.
func roundMB(mb float64) float64 {
	if mb > 1024 {
		return math.Ceil(mb/1024) * 1024
	}
	return math.Ceil(mb/256) * 256
}

func nextflowMemory(mb float64) string {
	if mb >= 1024 {
		return fmt.Sprintf("%.0f GB", mb/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}

// roundSeconds rounds up to whole hours, or to 10 minutes below an hour.
func roundSeconds(s int) int {
	if s > 3600 {
		return (s + 3599) / 3600 * 3600
	}
	return (s + 599) / 600 * 600
}

func nextflowTime(s int) string {
	if s >= 3600 {
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dm", s/60)
}

// recoveredByRetry reports whether a failed attempt was retried until a retry
// completed. It follows the attempt's own retries through the log; a log
// without them, from a Nextflow that does not name the retried attempt, falls
// back to any later attempt of the same name.
func recoveredByRetry(log runLog, attempts []attempt, i int) bool {
	a := attempts[i]
	if len(log.retriedHash) == 0 {
		return log.retried[a.name] && slices.ContainsFunc(attempts[i+1:], func(later attempt) bool {
			return later.name == a.name && later.state == "COMPLETED"
		})
	}
	state := map[string]string{}
	for _, b := range attempts {
		if h := shortHash(b.task.workDir); h != "" {
			state[h] = b.state
		}
	}
	h := shortHash(a.task.workDir)
	for seen := 0; log.retriedHash[h] && seen < len(attempts); seen++ {
		next, ok := log.nextAttempt[h]
		if !ok {
			return false
		}
		if state[next] == "COMPLETED" {
			return true
		}
		h = next
	}
	return false
}

// Idle limits: a job that has run this long and used under this share of the
// CPU time it holds.
const (
	idleAfter = 30 * time.Minute
	idleBelow = 0.05
)

func longRunning(a attempt) bool {
	ran, ok := slurm.Seconds(a.elapsed)
	return a.state == "RUNNING" && a.cpus >= 1 && ok && time.Duration(ran)*time.Second >= idleAfter
}

// idleJobs asks sstat for the CPU time of the running jobs: sacct reports none
// for a job that has not ended. A site that does not answer gets no verdict.
func idleJobs(running []attempt, run command.Runner) []Idle {
	if len(running) == 0 {
		return nil
	}
	steps := make([]string, len(running))
	for i, a := range running {
		steps[i] = a.id + ".batch"
	}
	out, err := run(time.Minute, "sstat", "-n", "-P", "-j", strings.Join(steps, ","), "-o", "JobID,AveCPU")
	if err != nil {
		return nil
	}
	used := map[string]int{}
	for line := range strings.SplitSeq(out, "\n") {
		id, cpu, _ := strings.Cut(line, "|")
		if secs, ok := slurm.Seconds(cpu); ok {
			used[strings.TrimSuffix(id, ".batch")] = secs
		}
	}
	var idle []Idle
	for _, a := range running {
		secs, known := used[a.id]
		ran, _ := slurm.Seconds(a.elapsed)
		share := float64(secs) / float64(ran*a.cpus)
		if known && share < idleBelow {
			idle = append(idle, Idle{Task: a.name, Job: a.id, ElapsedSeconds: ran, CPUs: a.cpus, CPUPercent: 100 * share})
		}
	}
	return idle
}
