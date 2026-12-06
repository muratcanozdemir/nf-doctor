// Package explain names the cause of failures after a Nextflow run on Slurm.
package explain

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// StaleAfter is how long a log may go unwritten before a run without a normal
// end is taken to have lost its Nextflow process. Nextflow logs its pending
// tasks every 5 minutes while it waits.
const StaleAfter = 10 * time.Minute

func sacct(ids []string, run command.Runner) (map[string]job, error) {
	out, err := run(time.Minute, "sacct", "-n", "-P", "-j", strings.Join(ids, ","),
		"-o", "JobID,State,ExitCode,ReqMem,Timelimit,Elapsed,NodeList,End,MaxRSS,WorkDir")
	if err != nil {
		return nil, fmt.Errorf("sacct: %w: %s", err, out)
	}
	jobs := map[string]job{}
	rss := map[string]float64{}
	for line := range strings.SplitSeq(out, "\n") {
		// WorkDir is last so that a "|" in it does not shift the other fields.
		f := strings.SplitN(line, "|", 10)
		if len(f) != 10 {
			continue
		}
		// Steps (12.batch, 8_0.extern) carry the memory measurements.
		if parent, _, isStep := strings.Cut(f[0], "."); isStep {
			if mb, ok := slurm.MB(f[8]); ok {
				rss[parent] = max(rss[parent], mb)
			}
			continue
		}
		state, _, _ := strings.Cut(f[1], " ") // "CANCELLED by 1000"
		jobs[f[0]] = job{id: f[0], state: state, exit: f[2], reqMem: f[3], limit: f[4], elapsed: f[5],
			node: f[6], end: f[7], workDir: f[9]}
	}
	for id, mb := range rss {
		if j, ok := jobs[id]; ok {
			j.maxRSS = mb
			jobs[id] = j
		}
	}
	return jobs, nil
}

// attempt is a task from the log joined with its sacct record.
type attempt struct {
	task
	job
}

// process is the name withName selects: the task name without its tag.
func (a attempt) process() string {
	name, _, _ := strings.Cut(a.name, " (")
	return name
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
	e.peakMB = tracePeakMB(filepath.Join(workDir, ".command.trace"))
	return e
}

// tracePeakMB reads peak_rss (KB) from the trace Nextflow writes when trace,
// report or timeline is enabled. It samples more often than Slurm does.
func tracePeakMB(path string) float64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, found := strings.CutPrefix(line, "peak_rss="); found {
			kb, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return kb / 1024
		}
	}
	return 0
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

// finding is one failed attempt with its diagnosis.
type finding struct {
	attempt
	evidence
	cause string
}

// Run reads a Nextflow log and writes a report. It returns false if it found a failure.
func Run(logPath string, run command.Runner, w io.Writer) (bool, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(logPath)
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

	var failures []finding
	var recovered []finding
	var succeededAttempts []attempt
	running := 0
	for i, a := range attempts {
		e := readEvidence(a.task.workDir)
		result, cause := diagnose(a.job, e)
		switch result {
		case unfinished:
			running++
		case succeeded:
			succeededAttempts = append(succeededAttempts, a)
		case failed:
			f := finding{a, e, cause}
			if log.retried[a.name] && slices.ContainsFunc(attempts[i+1:], func(later attempt) bool {
				return later.name == a.name && later.state == "COMPLETED"
			}) {
				recovered = append(recovered, f)
				continue
			}
			failures = append(failures, f)
		}
	}
	stale := time.Since(info.ModTime()) > StaleAfter
	headLost := !log.finished && log.abortedBy == "" && stale

	ok = report(w, log, failures, recovered, succeededAttempts, running, headLost, info.ModTime()) && ok
	switch {
	case foreign > 0:
		return ok, incomplete(ok, "%d job ID(s) in sacct belong to another run: is this log from an earlier cluster?", foreign)
	case missing > 0:
		return ok, incomplete(ok, "sacct has no record of %d of %d submissions (is accounting enabled, and is this the right cluster?)", missing, len(log.submitted))
	case running > 0 && !headLost:
		return ok, incomplete(ok, "run it again when the jobs have finished")
	}
	if ok {
		fmt.Fprintf(w, "No failed Slurm jobs among %d.\n", len(attempts)-len(recovered))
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

// report writes the run's story: what stopped it, what followed from that, what
// else failed, and what to change. It returns false if anything failed.
func report(w io.Writer, log runLog, failures, recovered []finding, succeeded []attempt, running int, headLost bool, logTime time.Time) bool {
	// The task Nextflow stopped on, and the tasks it cancelled as a result.
	var root *finding
	for i := range failures {
		if failures[i].name == log.abortedBy {
			root = &failures[i]
			break
		}
	}
	var cascade, independent []finding
	for _, f := range failures {
		switch {
		case root != nil && f.jobID == root.jobID:
		case log.killedRest && f.state == "CANCELLED" && (root == nil || f.end >= root.end):
			cascade = append(cascade, f)
		default:
			independent = append(independent, f)
		}
	}

	switch {
	case headLost:
		fmt.Fprintf(w, "The run ended without Nextflow finishing: its log stops at %s with no closing line.\n"+
			"  The Nextflow process itself was stopped: killed, out of memory, or its terminal or job ended.\n"+
			"  Run it inside a batch job or a terminal multiplexer, and resume with -resume.\n",
			logTime.Format("2006-01-02 15:04"))
		if running > 0 {
			fmt.Fprintf(w, "  %d job(s) it submitted are still running unattended.\n", running)
		}
	case root != nil:
		fmt.Fprintf(w, "The run stopped because %s failed.\n", root.name)
		writeFinding(w, *root)
	case log.abortedBy != "":
		fmt.Fprintf(w, "The run stopped because %s failed; sacct has no record of that job.\n", log.abortedBy)
	}
	if len(cascade) > 0 {
		names := make([]string, 0, len(cascade))
		for _, f := range cascade {
			names = append(names, f.name)
		}
		fmt.Fprintf(w, "\n%d task(s) were cancelled when Nextflow stopped the run, not because they failed:\n  %s\n",
			len(cascade), strings.Join(names, ", "))
	}

	// Other failures, grouped by process and cause.
	type group struct {
		first finding
		jobs  []string
	}
	groups := map[string]*group{}
	var order []string
	for _, f := range independent {
		key := f.process() + "\x00" + f.cause
		if groups[key] == nil {
			groups[key] = &group{first: f}
			order = append(order, key)
		}
		groups[key].jobs = append(groups[key].jobs, f.jobID)
	}
	if len(order) > 0 && (root != nil || headLost) {
		fmt.Fprintln(w, "\nOther failures:")
	}
	for _, key := range order {
		g := groups[key]
		if len(g.jobs) > 1 {
			fmt.Fprintf(w, "\n%s failed %d times this way (jobs %s); the first:", g.first.process(), len(g.jobs), strings.Join(g.jobs, ", "))
		}
		writeFinding(w, g.first)
	}
	for _, f := range recovered {
		fmt.Fprintf(w, "\n%s (job %s) failed, then succeeded on retry.\n  %s\n", f.name, f.jobID, f.cause)
	}
	if running > 0 && !headLost {
		fmt.Fprintf(w, "\n%d job(s) are still pending or running.\n", running)
	}

	all := append(append([]finding{}, failures...), recovered...)
	writeSuggestions(w, all, succeeded)
	return len(failures) == 0 && !headLost
}

func writeFinding(w io.Writer, f finding) {
	fmt.Fprintf(w, "\n%s (job %s)\n  %s\n", f.name, f.jobID, f.cause)
	if usage := usageLine(f.attempt, f.evidence); usage != "" {
		fmt.Fprintf(w, "  %s\n", usage)
	}
	exit := f.exitFile
	if exit == "" {
		exit = "missing"
	}
	dir := f.task.workDir
	if dir == "" {
		dir = "unknown"
	}
	fmt.Fprintf(w, "  slurm: %s %s on %s\n  .exitcode: %s\n  work dir: %s\n", f.state, f.exit, f.node, exit, dir)
	if f.stderr != "" {
		for line := range strings.SplitSeq(f.stderr, "\n") {
			fmt.Fprintf(w, "    | %s\n", line)
		}
	}
}

// usageLine states what the task asked for and what it used, when that bears
// on the failure: a memory or time failure, or a limit it came close to.
func usageLine(a attempt, e evidence) string {
	var parts []string
	timedOut := a.state == "TIMEOUT" || a.exit == "12:0"
	if req, ok := slurm.MB(a.reqMem); ok && req > 0 {
		peak := max(a.maxRSS, e.peakMB)
		switch {
		case a.state == "OUT_OF_MEMORY" && peak == 0:
			parts = append(parts, "memory: requested "+slurm.HumanMB(req)+"; Slurm recorded no peak")
		case a.state == "OUT_OF_MEMORY" && peak < 0.8*req:
			parts = append(parts, fmt.Sprintf("memory: requested %s, peak seen %s; Slurm samples memory every 30 s by default and misses short spikes",
				slurm.HumanMB(req), slurm.HumanMB(peak)))
		case a.state == "OUT_OF_MEMORY" || peak >= 0.8*req:
			parts = append(parts, fmt.Sprintf("memory: requested %s, peak seen %s (%.0f%%)", slurm.HumanMB(req), slurm.HumanMB(peak), 100*peak/req))
		}
	}
	limit, limitOK := slurm.Seconds(a.limit)
	ran, ranOK := slurm.Seconds(a.elapsed)
	if limitOK && ranOK && limit > 0 && (timedOut || ran*10 >= limit*8) {
		parts = append(parts, fmt.Sprintf("time: limit %s, ran %s (%d%%)", a.limit, a.elapsed, 100*ran/limit))
	}
	return strings.Join(parts, "; ")
}

// writeSuggestions turns memory and time failures into configuration, sized
// from what the failed and successful tasks of each process show.
func writeSuggestions(w io.Writer, failures []finding, succeeded []attempt) {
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
	if len(memory) == 0 && len(limit) == 0 {
		return
	}
	fmt.Fprintln(w, "\nSuggested configuration (replaces the pipeline's setting for these processes,")
	fmt.Fprintln(w, "including any increase on retry; check it with nf-doctor preflight):")
	fmt.Fprintln(w, "\nprocess {")
	for _, p := range slices.Sorted(maps.Keys(merge(memory, limit))) {
		var settings []string
		if mb, ok := memory[p]; ok {
			settings = append(settings, fmt.Sprintf("memory = '%s'", nextflowMemory(mb)))
		}
		if s, ok := limit[p]; ok {
			settings = append(settings, fmt.Sprintf("time = '%s'", nextflowTime(s)))
		}
		fmt.Fprintf(w, "    withName: '%s' { %s }\n", p, strings.Join(settings, "; "))
	}
	fmt.Fprintln(w, "}")
}

func merge(a map[string]float64, b map[string]int) map[string]bool {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	return keys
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
