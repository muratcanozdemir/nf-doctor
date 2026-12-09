package preflight

import (
	_ "embed" // for dryrun.config
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/advice"
	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

//go:embed dryrun.config
var dryRunConfig string

//go:embed dryrun-shell.sh
var dryRunShell string

// request is what Nextflow would submit for one process, as resolved by a dry run.
type request struct {
	cpus           int
	memMB          int64  // 0: no memory directive, Slurm's default applies
	time           string // Slurm time syntax, "" if none
	queue          string
	clusterOptions string
	container      string
}

// dryRun is what a stub run of the pipeline revealed.
type dryRun struct {
	requests   map[string][]request // by process name, then attempt
	noStub     []string             // processes whose request was resolved but which have no stub
	containers map[string]string    // by process name, as the dry run resolved them
	unreached  []string             // processes defined in the run that never created a task
	tasks      int                  // tasks created, counting each once
	startErr   string               // why the pipeline did not start, if it did not
	stopErr    string               // why it stopped early, if it did after some tasks
	dag        string               // the pipeline's graph, in DOT
	log        string               // Nextflow's log
	labels     map[string][]string  // by process name
}

// maxStops is how many places where the dry run stopped are reported.
const maxStops = 5

// DefaultNXFOpts bounds the JVMs preflight starts, since it may run on a shared
// login node: Java would otherwise size its heap at a quarter of the host's
// memory and its threads by the host's CPUs. A dry run of a one-process
// pipeline peaked at 215 MB. NXF_OPTS, if set, is used instead.
const DefaultNXFOpts = "-Xms64m -Xmx1g -XX:ActiveProcessorCount=2"

func nxfOpts() string {
	if opts := os.Getenv("NXF_OPTS"); opts != "" {
		return "NXF_OPTS=" + opts
	}
	return "NXF_OPTS=" + DefaultNXFOpts
}

// dryRunReplacer fills in dryrun.config's placeholders.
func dryRunReplacer(trace, shell, dag string, attempts int) *strings.Replacer {
	return strings.NewReplacer("TRACE_FILE", trace, "SHELL_FILE", shell, "DAG_FILE", dag, "ATTEMPTS", strconv.Itoa(max(1, attempts)))
}

// runDryRun runs the pipeline with -stub-run, locally, with publishing and
// containers off, in a temporary directory, and records each task's request.
func runDryRun(o Options, dir string, run command.Runner) (dryRun, error) {
	var d dryRun
	trace := filepath.Join(dir, "trace.tsv")
	config := filepath.Join(dir, "dryrun.config")
	shell := filepath.Join(dir, "dryrun-shell.sh")
	dag := filepath.Join(dir, "dag.dot")
	if err := os.WriteFile(shell, []byte(dryRunShell), 0o600); err != nil {
		return d, err
	}
	if err := os.WriteFile(config, []byte(dryRunReplacer(trace, shell, dag, o.Attempts).Replace(dryRunConfig)), 0o600); err != nil {
		return d, err
	}
	log := filepath.Join(dir, "nextflow.log")
	args := []string{
		// Keep the dry run out of the launch directory's history and cache.
		"NXF_CACHE_DIR=" + filepath.Join(dir, "cache"), "NXF_ANSI_LOG=false", nxfOpts(),
		"nextflow", "-log", log, "run", o.Pipeline, "-stub-run", "-ansi-log", "false",
		"-work-dir", filepath.Join(dir, "work"),
		// Pipelines that publish through params.outdir write here instead.
		"--outdir", filepath.Join(dir, "outdir"),
	}
	// The dry run's configuration comes last, so that it overrides the others.
	for _, file := range o.Configs {
		args = append(args, "-c", file)
	}
	args = append(args, "-c", config)
	if o.Revision != "" {
		args = append(args, "-r", o.Revision)
	}
	if o.Profile != "" {
		args = append(args, "-profile", o.Profile)
	}
	if o.ParamsFile != "" {
		args = append(args, "-params-file", o.ParamsFile)
	}
	out, runErr := run(o.DryRunTimeout, "env", args...)
	logText, _ := os.ReadFile(log)
	d.log = string(logText)
	data, err := os.ReadFile(trace)
	if err != nil {
		if runErr == nil {
			return d, fmt.Errorf("the dry run wrote no trace: %w", err)
		}
		d.startErr = startError(out, runErr)
		return d, nil
	}
	d.requests, d.noStub, d.containers, err = parseTrace(string(data))
	if err != nil {
		return d, err
	}
	d.tasks = countTasks(string(data))
	d.labels = traceLabels(string(data))
	if dot, err := os.ReadFile(dag); err == nil {
		d.dag = string(dot)
	}
	// Failed tasks are ignored, so a failed run means the pipeline itself
	// stopped: its parameters, inputs or code.
	if runErr != nil {
		if len(d.requests) == 0 {
			d.startErr = startError(out, runErr)
			return d, nil
		}
		d.stopErr = startError(out, runErr)
	}
	for _, name := range definedProcesses(string(logText)) {
		if _, found := d.requests[name]; !found {
			d.unreached = append(d.unreached, name)
		}
	}
	return d, nil
}

func startError(out string, err error) string {
	var rest []string
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if msg, found := strings.CutPrefix(line, "ERROR ~ "); found {
			return msg
		}
		if line != "" && !noise.MatchString(line) {
			rest = append(rest, line)
		}
	}
	return command.OneLine(lastLines(strings.Join(rest, "\n"), 3), err)
}

// noise is what Nextflow prints around an error message.
var noise = regexp.MustCompile(`N E X T F L O W|^Launching |^WARN: |is available - Please consider|^-- Check `)

// loadError is Nextflow's message when it ran but could not load the pipeline
// or its configuration; other failures, such as no Nextflow at all, are not.
func loadError(err error) (string, bool) {
	out := err.Error()
	if msg := includeFailed.FindString(out); msg != "" {
		return msg, true
	}
	for line := range strings.SplitSeq(out, "\n") {
		// Parse errors name the line and character further down.
		if i := strings.Index(line, "Unable to parse config file"); i >= 0 {
			if m := parseAt.FindString(out); m != "" {
				return strings.TrimSpace(line[i:]) + " " + m, true
			}
			return strings.TrimSpace(line[i:]), true
		}
		if _, after, ok := strings.Cut(line, "ERROR ~ "); ok {
			return strings.TrimSpace(after), true
		}
		if i := strings.Index(line, "Unknown configuration profile"); i >= 0 {
			return strings.TrimSpace(line[i:]), true
		}
		if strings.Contains(line, "is already defined") {
			return strings.TrimSpace(line), true
		}
	}
	return "", false
}

var includeFailed = regexp.MustCompile(`Cannot read config file include: [^\r\n]+`)

var parseAt = regexp.MustCompile(`Unexpected [^\n]*@ line \d+, column \d+`)

var bareNumber = regexp.MustCompile(`^[1-9]\d*$`)

// checkUnits warns about a time or memory written without a unit, which
// Nextflow reads as milliseconds or bytes.
func checkUnits(config map[string]string, report func(string, string)) {
	for _, key := range slices.Sorted(maps.Keys(config)) {
		value := config[key]
		if !strings.HasPrefix(key, "process.") || !bareNumber.MatchString(value) {
			continue
		}
		switch {
		case strings.HasSuffix(key, ".time"):
			report("WARN", fmt.Sprintf("%s = %s has no unit: Nextflow reads it as milliseconds. Write a unit, such as '%sh' or '%sm'", key, value, value, value))
		case strings.HasSuffix(key, ".memory"):
			report("WARN", fmt.Sprintf("%s = %s has no unit: Nextflow reads it as bytes. Write a unit, such as '%s GB'", key, value, value))
		}
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

var createdProcess = regexp.MustCompile(`Creating process '([^']+)'`)

func definedProcesses(log string) []string {
	var names []string
	for _, m := range createdProcess.FindAllStringSubmatch(log, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// parseTrace reads the dry run's trace: process, tag, attempt, cpus, memory, time,
// queue, container.
// countTasks counts the trace's first attempts: one per task.
func countTasks(trace string) int {
	n := 0
	for line := range strings.SplitSeq(trace, "\n") {
		if f := strings.Split(line, "\t"); len(f) == 8 && f[2] == "1" {
			n++
		}
	}
	return n
}

// traceLabels reads each process's labels, which the dry run writes into the tag.
func traceLabels(text string) map[string][]string {
	labels := map[string][]string{}
	for line := range strings.SplitSeq(text, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			continue
		}
		_, rest, _ := strings.Cut(f[1], "|")
		kind, _, _ := strings.Cut(rest, "|")
		if _, list, ok := strings.Cut(kind, ";"); ok && list != "" {
			labels[f[0]] = strings.Split(list, ",")
		}
	}
	return labels
}

func parseTrace(text string) (map[string][]request, []string, map[string]string, error) {
	requests := map[string][]request{}
	noStub := map[string]bool{}
	containers := map[string]string{}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for _, line := range lines[min(1, len(lines)):] {
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			return nil, nil, nil, fmt.Errorf("unexpected trace line %q", line)
		}
		process, tag := f[0], f[1]
		_, rest, _ := strings.Cut(tag, "|")
		kind, options, _ := strings.Cut(rest, "|")
		kind, _, _ = strings.Cut(kind, ";") // the labels, which traceLabels reads
		if kind == "nostub" {
			noStub[process] = true
		}
		attempt, err := strconv.Atoi(f[2])
		if err != nil || attempt < 1 {
			return nil, nil, nil, fmt.Errorf("cannot read attempt %q of %s", f[2], process)
		}
		r := request{clusterOptions: options}
		r.cpus, _ = strconv.Atoi(f[3])
		var ok bool
		if r.memMB, ok = nextflowMemoryMB(f[4]); !ok {
			return nil, nil, nil, fmt.Errorf("cannot read memory %q of %s", f[4], process)
		}
		if r.time, ok = nextflowDuration(f[5]); !ok {
			return nil, nil, nil, fmt.Errorf("cannot read time %q of %s", f[5], process)
		}
		if f[6] != "-" {
			r.queue = f[6]
		}
		if f[7] != "-" && f[7] != "" {
			containers[process] = f[7]
			r.container = f[7]
		}
		// The first task of a process stands for all of its tasks.
		if attempts := requests[process]; len(attempts) == attempt-1 {
			requests[process] = append(attempts, r)
		}
	}
	return requests, slices.Sorted(maps.Keys(noStub)), containers, nil
}

// nextflowMemoryMB converts Nextflow's "100 GB" to megabytes, as its Slurm
// executor does with toMega(). "-" means no memory was requested.
func nextflowMemoryMB(s string) (int64, bool) {
	if s == "-" || s == "" {
		return 0, true
	}
	value, unit, found := strings.Cut(s, " ")
	if !found {
		return 0, false
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, false
	}
	shift := map[string]uint{"B": 0, "KB": 10, "MB": 20, "GB": 30, "TB": 40, "PB": 50}[unit]
	if shift == 0 && unit != "B" {
		return 0, false
	}
	return int64(n*float64(int64(1)<<shift)) >> 20, true
}

// nextflowDuration converts Nextflow's "1d 2h 3m 4s" to Slurm's "1-02:03:04".
func nextflowDuration(s string) (string, bool) {
	if s == "-" || s == "" {
		return "", true
	}
	var total time.Duration
	for part := range strings.FieldsSeq(s) {
		i := strings.IndexFunc(part, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
		if i <= 0 {
			return "", false
		}
		n, err := strconv.ParseFloat(part[:i], 64)
		if err != nil {
			return "", false
		}
		unit := map[string]time.Duration{"ms": time.Millisecond, "s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[part[i:]]
		if unit == 0 {
			return "", false
		}
		total += time.Duration(n * float64(unit))
	}
	secs := int64((total + time.Second - 1) / time.Second)
	return fmt.Sprintf("%d-%02d:%02d:%02d", secs/86400, secs%86400/3600, secs%3600/60, secs%60), true
}

// sbatchArgs are the options Nextflow's Slurm executor would submit for a request.
func (r request) sbatchArgs(perCPU bool, defaultPartition string) []string {
	var args []string
	if r.queue != "" {
		args = append(args, "--partition="+r.queue)
	} else if defaultPartition != "" && !hasPartition(r.clusterOptions) {
		args = append(args, "--partition="+defaultPartition)
	}
	if r.cpus > 1 {
		args = append(args, "--cpus-per-task="+strconv.Itoa(r.cpus))
	}
	switch {
	case r.memMB == 0:
	case perCPU:
		args = append(args, fmt.Sprintf("--mem-per-cpu=%dM", r.memMB/int64(max(1, r.cpus))))
	default:
		args = append(args, fmt.Sprintf("--mem=%dM", r.memMB))
	}
	if r.time != "" {
		args = append(args, "--time="+r.time)
	}
	return append(args, strings.Fields(r.clusterOptions)...)
}

func hasPartition(options string) bool {
	for f := range strings.FieldsSeq(options) {
		if f == "-p" || strings.HasPrefix(f, "--partition") || (strings.HasPrefix(f, "-p") && len(f) > 2) {
			return true
		}
	}
	return false
}

// partition is the partition a request goes to, for the time-limit check.
func (r request) partition(defaultPartition string) string {
	if r.queue != "" {
		return r.queue
	}
	fields := strings.Fields(r.clusterOptions)
	for i, f := range fields {
		switch {
		case (f == "-p" || f == "--partition") && i+1 < len(fields):
			return fields[i+1]
		case strings.HasPrefix(f, "--partition="):
			return strings.TrimPrefix(f, "--partition=")
		case strings.HasPrefix(f, "-p") && len(f) > 2:
			return f[2:]
		}
	}
	return defaultPartition
}

func (r request) String() string {
	parts := []string{fmt.Sprintf("%d CPU", r.cpus)}
	if r.memMB > 0 {
		parts = append(parts, humanMB(r.memMB))
	} else {
		parts = append(parts, "default memory")
	}
	if r.time != "" {
		parts = append(parts, r.time)
	}
	if r.clusterOptions != "" {
		parts = append(parts, "options "+r.clusterOptions)
	}
	return strings.Join(parts, ", ")
}

func humanMB(mb int64) string {
	if mb >= 1024 && mb%1024 == 0 {
		return fmt.Sprintf("%d GB", mb/1024)
	}
	return fmt.Sprintf("%d MB", mb)
}

// checkRequests asks the scheduler about each distinct request, the way
// Nextflow would submit it, and reports which processes Slurm would refuse.
func checkRequests(d dryRun, config map[string]string, extra []string, run command.Runner, report func(string, string)) (partitions []string) {
	if d.startErr != "" {
		report("FAIL", "the pipeline did not start in a dry run: "+d.startErr)
		if a, ok := advice.Nextflow(d.startErr); ok {
			report("FIX", a.Fix)
		}
		return nil
	}
	if d.stopErr != "" {
		report("FAIL", "the pipeline stopped during the dry run: "+d.stopErr)
		if a, ok := advice.Nextflow(d.stopErr); ok {
			report("FIX", a.Fix)
		}
	}
	if executor := config["process.executor"]; executor != "slurm" {
		report("WARN", fmt.Sprintf("process.executor is %q, not slurm: requests not checked", executor))
		return nil
	}
	defaultPartition := ""
	if out, err := run(30*time.Second, "sinfo", "--noheader", "--format=%P"); err == nil {
		for p := range strings.FieldsSeq(out) {
			if name, found := strings.CutSuffix(p, "*"); found {
				defaultPartition = name
			}
		}
	}
	perCPU := config["executor.perCpuMemAllocation"] == "true" || config["executor.$slurm.perCpuMemAllocation"] == "true"

	// One sbatch call per distinct request answers for every task that asks for it.
	byRequest := map[string][]string{}
	keys := map[string]request{}
	for name, attempts := range d.requests {
		for i, r := range attempts {
			who := name
			if i > 0 {
				who = fmt.Sprintf("%s on retry %d", name, i)
			}
			key := fmt.Sprintf("%+v", r)
			byRequest[key] = append(byRequest[key], who)
			keys[key] = r
		}
	}
	refused := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(byRequest)) {
		r, names := keys[key], byRequest[key]
		slices.Sort(names)
		who := strings.Join(names, ", ")
		p := r.partition(defaultPartition)
		if p != "" && !slices.Contains(partitions, p) {
			partitions = append(partitions, p)
		}
		args := append(append([]string{"--test-only"}, r.sbatchArgs(perCPU, defaultPartition)...), extra...)
		out, err := run(30*time.Second, "sbatch", append(args, "--wrap=true")...)
		ok := err == nil
		if !ok {
			report("FAIL", fmt.Sprintf("Slurm refuses %s (%s): %s", who, r, command.OneLine(out, err)))
			if a, ok := advice.Sbatch(out); ok {
				report("FIX", a.Fix)
			}
		}
		if r.time != "" && p != "" {
			ok = checkTime(p, r.time, run, func(status, msg string) { report(status, who+": "+msg) }) && ok
		}
		if !ok {
			for _, n := range names {
				name, _, _ := strings.Cut(n, " on retry ")
				refused[name] = true
			}
		}
	}
	if fits := len(d.requests) - len(refused); fits > 0 {
		report("OK", fmt.Sprintf("Slurm accepts every request of %d of %d processes", fits, len(d.requests)))
	}
	for _, name := range d.noStub {
		report("INFO", name+" has no stub, so it was not run: its request was checked, but processes that need its files were not reached")
	}
	if len(d.unreached) > 0 {
		report("SKIP", fmt.Sprintf("%d processes created no task in the dry run, so their requests were not checked: %s",
			len(d.unreached), strings.Join(d.unreached, ", ")))
		stops := whereItStopped(d.dag, slices.Sorted(maps.Keys(d.requests)), d.noStub, d.unreached)
		for i, line := range stops {
			if i == maxStops {
				report("INFO", fmt.Sprintf("and %d more places where it stopped", len(stops)-maxStops))
				break
			}
			report("INFO", line)
		}
	}
	slices.Sort(partitions)
	return partitions
}
