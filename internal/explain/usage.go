package explain

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// UsageOptions says which runs to summarise and how.
type UsageOptions struct {
	Logs     []string
	JSON     bool
	CSV      bool // the process table as CSV
	MinTasks int  // suggest settings only for processes with this many successful tasks
	// Site reads every user's Nextflow jobs from Slurm's accounting instead of
	// logs: for admins, who do not have the users' logs.
	Site         bool
	Since, Until string // as sacct -S and -E take them
	Users        string // comma-separated; default all
	Accounts     string // comma-separated; default all
}

// ProcessUsage is what one process's successful tasks asked for and used.
type ProcessUsage struct {
	User    string `json:"user,omitempty"` // with -site
	Process string `json:"process"`
	// Selector is the withName pattern that selects the process. From a log it
	// is the process name; from accounting alone it is a pattern, since job
	// names have ":" replaced with "_".
	Selector string `json:"selector"`
	Tasks    int    `json:"tasks"` // successful tasks measured
	// Requests and use, the largest over the tasks.
	CPUs        int     `json:"cpus"`
	CPUsUsed    float64 `json:"cpus_used"` // most cores kept busy on average over a task
	MemoryMB    float64 `json:"memory_mb"`
	PeakMB      float64 `json:"peak_mb"`
	TimeSeconds int     `json:"time_limit_seconds"`
	LongestSecs int     `json:"longest_seconds"`
	// What was reserved and not used, summed over the tasks.
	IdleCPUHours  float64     `json:"idle_cpu_hours"`
	IdleMemGBHrs  float64     `json:"idle_memory_gb_hours"`
	MemoryFailed  int         `json:"memory_failures"` // tasks that ran out of memory
	TimeFailed    int         `json:"time_failures"`   // tasks that ran out of time
	Suggestion    *Suggestion `json:"suggestion,omitempty"`
	SuggestedCPUs int         `json:"suggested_cpus,omitempty"`
}

// UsageReport is the summary over one or more runs.
type UsageReport struct {
	Logs []string `json:"logs,omitempty"`
	// With -site: the period read, and the totals per user.
	Site      bool           `json:"site,omitempty"`
	Since     string         `json:"since,omitempty"`
	Until     string         `json:"until,omitempty"`
	Users     []UserUsage    `json:"users,omitempty"`
	Accounts  []AccountUsage `json:"accounts,omitempty"`
	Processes []ProcessUsage `json:"processes"`
	// OnlyCaller is set when -site found only the caller's own jobs, which is
	// what Slurm shows other users when PrivateData hides jobs.
	OnlyCaller string `json:"only_caller,omitempty"`
	// Jobs sacct had no complete record of, left out.
	Skipped int `json:"skipped_jobs"`
}

// Usage compares what successful tasks asked Slurm for with what they used,
// over one or more runs, and suggests smaller requests where they are safe.
func Usage(o UsageOptions, run command.Runner, w io.Writer) error {
	measureFn := measure
	if o.Site {
		measureFn = measureSite
	}
	r, err := measureFn(o, run)
	if err != nil {
		return err
	}
	switch {
	case o.JSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	case o.CSV:
		return r.writeCSV(w)
	}
	r.writeText(w, o.MinTasks)
	return nil
}

func measure(o UsageOptions, run command.Runner) (*UsageReport, error) {
	r := &UsageReport{Logs: o.Logs}
	byName := map[string]*ProcessUsage{}
	get := func(name string) *ProcessUsage {
		if byName[name] == nil {
			byName[name] = &ProcessUsage{Process: name, Selector: name}
		}
		return byName[name]
	}
	for _, path := range o.Logs {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		log := parseLog(string(data))
		if len(log.submitted) == 0 {
			continue
		}
		ids := make([]string, 0, len(log.submitted))
		for _, t := range log.submitted {
			ids = append(ids, t.jobID)
		}
		jobs, err := sacct(ids, run)
		if err != nil {
			return nil, err
		}
		attempts, _, _ := join(log, jobs)
		for _, a := range attempts {
			peak := 0.0
			if a.task.workDir != "" {
				peak = tracePeakMB(filepath.Join(a.task.workDir, ".command.trace"))
			}
			if !get(a.process()).add(a.job, peak) {
				r.Skipped++
			}
		}
	}
	r.Processes = collect(byName, o.MinTasks)
	return r, nil
}

// add counts one job of the process. A job that ran out of memory or time is
// counted as such; other unsuccessful jobs are not measured. It reports false
// for a successful job without a complete accounting record, which is left out.
// tracePeak is the trace's peak_rss in MB, 0 if unknown.
func (p *ProcessUsage) add(j job, tracePeak float64) bool {
	switch {
	case j.state == "OUT_OF_MEMORY":
		p.MemoryFailed++
		return true
	case j.state == "TIMEOUT" || j.exit == "12:0":
		p.TimeFailed++
		return true
	case j.state != "COMPLETED":
		return true
	}
	req, memOK := requestMB(j)
	limit, limitOK := slurm.Seconds(j.limit)
	ran, ranOK := slurm.Seconds(j.elapsed)
	if !memOK || !limitOK || !ranOK || j.cpus == 0 {
		return false
	}
	peak := max(j.maxRSS, tracePeak)
	// sacct rounds to whole seconds: a task that took less ran 0 s and used
	// no measurable CPU time, and reserved nothing for long.
	hours := float64(ran) / 3600
	used := 0.0
	if ran > 0 {
		used = float64(j.cpuSeconds) / float64(ran)
	}
	p.Tasks++
	p.CPUs = max(p.CPUs, j.cpus)
	p.CPUsUsed = max(p.CPUsUsed, used)
	p.MemoryMB = max(p.MemoryMB, req)
	p.PeakMB = max(p.PeakMB, peak)
	p.TimeSeconds = max(p.TimeSeconds, limit)
	p.LongestSecs = max(p.LongestSecs, ran)
	p.IdleCPUHours += max(0, float64(j.cpus)-used) * hours
	p.IdleMemGBHrs += max(0, req-peak) / 1024 * hours
	return true
}

// collect sizes suggestions and orders the processes: most idle resources
// first, since that is where a change saves the most.
func collect(byKey map[string]*ProcessUsage, minTasks int) []ProcessUsage {
	var list []ProcessUsage
	for _, p := range byKey {
		if p.Tasks > 0 || p.MemoryFailed > 0 || p.TimeFailed > 0 {
			p.suggest(minTasks)
			list = append(list, *p)
		}
	}
	slices.SortFunc(list, func(a, b ProcessUsage) int {
		if c := -cmpFloat(a.idle(), b.idle()); c != 0 {
			return c
		}
		if c := strings.Compare(a.User, b.User); c != 0 {
			return c
		}
		return strings.Compare(a.Process, b.Process)
	})
	return list
}

// idle weighs idle memory against idle cores at 4 GB a core.
func (p ProcessUsage) idle() float64 { return p.IdleCPUHours + p.IdleMemGBHrs/4 }

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// requestMB reads ReqMem; a per-CPU request ("2Gc", from Slurm before 21.08) is
// multiplied by the CPUs.
func requestMB(j job) (float64, bool) {
	mb, ok := slurm.MB(j.reqMem)
	if ok && strings.HasSuffix(strings.TrimSpace(j.reqMem), "c") {
		mb *= float64(max(1, j.cpus))
	}
	return mb, ok && mb > 0
}

// suggest sizes a smaller request from what the successful tasks used, with
// headroom, and only where nothing ran out of that resource. A process whose
// input varies needs the largest input among the runs measured.
func (p *ProcessUsage) suggest(minTasks int) {
	if p.Tasks < minTasks {
		return
	}
	s := Suggestion{Process: p.Process}
	if p.MemoryFailed == 0 && p.PeakMB > 0 {
		if want := roundMB(max(1.5*p.PeakMB, 256)); want < 0.75*p.MemoryMB {
			s.Memory = nextflowMemory(want)
		}
	}
	if p.TimeFailed == 0 {
		if want := roundSeconds(max(2*p.LongestSecs, 600)); float64(want) < 0.75*float64(p.TimeSeconds) {
			s.Time = nextflowTime(want)
		}
	}
	// CPUs: only when the busiest task left at least half the cores idle.
	if want := max(1, int(math.Ceil(1.25*p.CPUsUsed))); p.CPUs >= 2 && p.CPUsUsed <= 0.5*float64(p.CPUs) && want < p.CPUs {
		p.SuggestedCPUs = want
	}
	if s.Memory != "" || s.Time != "" {
		p.Suggestion = &s
	}
}

func (r *UsageReport) writeText(w io.Writer, minTasks int) {
	if len(r.Processes) == 0 {
		if r.Site {
			fmt.Fprintf(w, "No Nextflow jobs in Slurm's accounting from %s to %s.\n", r.Since, r.Until)
		} else {
			fmt.Fprintln(w, "No Slurm jobs with accounting records in these logs.")
		}
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	user := func(ProcessUsage) string { return "" }
	if r.Site {
		fmt.Fprintf(w, "Nextflow jobs in Slurm's accounting from %s to %s.\n\n", r.Since, r.Until)
		fmt.Fprint(tw, "user\t")
		user = func(p ProcessUsage) string { return p.User + "\t" }
	}
	fmt.Fprintln(tw, "process\ttasks\tcpus\tcpus used\tmemory\tpeak\ttime\tlongest\tidle cpu-h\tidle GB-h\t")
	var idleCPU, idleMem float64
	for _, p := range r.Processes {
		idleCPU += p.IdleCPUHours
		idleMem += p.IdleMemGBHrs
		if p.Tasks == 0 {
			fmt.Fprintf(tw, "%s%s\t0\t\t\t\t\t\t\t\t\t\n", user(p), p.Process)
			continue
		}
		fmt.Fprintf(tw, "%s%s\t%d\t%d\t%.1f\t%s\t%s\t%s\t%s\t%.1f\t%.1f\t\n", user(p), p.Process, p.Tasks, p.CPUs, p.CPUsUsed,
			slurm.HumanMB(p.MemoryMB), slurm.HumanMB(p.PeakMB), hms(p.TimeSeconds), hms(p.LongestSecs), p.IdleCPUHours, p.IdleMemGBHrs)
	}
	_ = tw.Flush() // writes to w; its errors are w's
	fmt.Fprintf(w, "\nReserved and not used: %.1f CPU-hours and %.1f GB-hours of memory", idleCPU, idleMem)
	if r.Skipped > 0 {
		fmt.Fprintf(w, " (%d jobs without a complete accounting record left out)", r.Skipped)
	}
	fmt.Fprintln(w, ".")
	if r.Site {
		r.writeUsers(w)
		r.writeAccounts(w)
		fmt.Fprintln(w, "cpus used is the busiest task's CPU time over its run time; peak is Slurm's sampled MaxRSS.\n"+
			"Slurm samples every 30 s by default and misses short spikes.")
	} else {
		fmt.Fprintln(w, "cpus used is the busiest task's CPU time over its run time; peak is Slurm's sampled MaxRSS,\n"+
			"or the trace's peak_rss when it is higher. Slurm samples every 30 s by default and misses short spikes.")
	}
	if r.OnlyCaller != "" {
		fmt.Fprintf(w, "\nEvery job found is %s's. If others ran Nextflow too, Slurm hides their jobs from you\n"+
			"(PrivateData in slurm.conf): run this as a Slurm operator or administrator.\n", r.OnlyCaller)
	}

	// One block per user: for a pipeline runner that is the only one; an admin
	// sends each user theirs.
	blocks := map[string][]string{}
	var users []string
	for _, p := range r.Processes {
		if l := p.setting(); l != "" {
			if _, seen := blocks[p.User]; !seen {
				users = append(users, p.User)
			}
			blocks[p.User] = append(blocks[p.User], l)
		}
	}
	if len(users) == 0 {
		fmt.Fprintf(w, "\nNo request is far above what its tasks used (with at least %d tasks per process).\n", minTasks)
		return
	}
	fmt.Fprintf(w, "\nSmaller requests, sized with headroom from processes with at least %d successful tasks\n"+
		"(memory 1.5x the peak, time 2x the longest, CPUs 1.25x the busiest). They hold only\n"+
		"for inputs like those measured: include your largest samples before you adopt them.\n"+
		"Pipelines that raise requests on retry lose that increase for these settings.\n", minTasks)
	if r.Site {
		fmt.Fprintln(w, "Process names come from job names, where Nextflow replaces \":\" with \"_\": each\n"+
			"selector matches either. Jobs given other names with executor.jobName are not counted.")
	}
	slices.Sort(users)
	for _, u := range users {
		if u != "" {
			fmt.Fprintf(w, "\n// for %s\n", u)
		} else {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "process {")
		for _, l := range blocks[u] {
			fmt.Fprintln(w, l)
		}
		fmt.Fprintln(w, "}")
	}
}

// setting is the process's line of the suggested configuration, "" if none.
func (p ProcessUsage) setting() string {
	var settings []string
	if p.SuggestedCPUs > 0 {
		settings = append(settings, fmt.Sprintf("cpus = %d", p.SuggestedCPUs))
	}
	if s := p.Suggestion; s != nil {
		if s.Memory != "" {
			settings = append(settings, fmt.Sprintf("memory = '%s'", s.Memory))
		}
		if s.Time != "" {
			settings = append(settings, fmt.Sprintf("time = '%s'", s.Time))
		}
	}
	if len(settings) == 0 {
		return ""
	}
	var why []string
	if p.MemoryFailed > 0 {
		why = append(why, fmt.Sprintf("%d ran out of memory", p.MemoryFailed))
	}
	if p.TimeFailed > 0 {
		why = append(why, fmt.Sprintf("%d ran out of time", p.TimeFailed))
	}
	line := fmt.Sprintf("    withName: '%s' { %s }", p.Selector, strings.Join(settings, "; "))
	if len(why) > 0 {
		line += "  // not lowered: " + strings.Join(why, ", ")
	}
	return line
}

// writeCSV writes the process table, one row per process (and user, with
// -site), with the JSON's field names as headers: for a spreadsheet.
func (r *UsageReport) writeCSV(w io.Writer) error {
	c := csv.NewWriter(w)
	header := []string{"process", "selector", "tasks", "cpus", "cpus_used", "memory_mb", "peak_mb",
		"time_limit_seconds", "longest_seconds", "idle_cpu_hours", "idle_memory_gb_hours",
		"memory_failures", "time_failures", "suggestion"}
	if r.Site {
		header = append([]string{"user"}, header...)
	}
	if err := c.Write(header); err != nil {
		return err
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for _, p := range r.Processes {
		row := []string{p.Process, p.Selector, strconv.Itoa(p.Tasks), strconv.Itoa(p.CPUs), f(p.CPUsUsed),
			f(p.MemoryMB), f(p.PeakMB), strconv.Itoa(p.TimeSeconds), strconv.Itoa(p.LongestSecs),
			f(p.IdleCPUHours), f(p.IdleMemGBHrs), strconv.Itoa(p.MemoryFailed), strconv.Itoa(p.TimeFailed),
			strings.TrimSpace(p.setting())}
		if r.Site {
			row = append([]string{p.User}, row...)
		}
		if err := c.Write(row); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}
