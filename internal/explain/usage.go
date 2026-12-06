package explain

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// UsageOptions says which runs to summarise and how.
type UsageOptions struct {
	Logs     []string
	JSON     bool
	MinTasks int // suggest settings only for processes with this many successful tasks
}

// ProcessUsage is what one process's successful tasks asked for and used.
type ProcessUsage struct {
	Process string `json:"process"`
	Tasks   int    `json:"tasks"` // successful tasks measured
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
	Logs      []string       `json:"logs"`
	Processes []ProcessUsage `json:"processes"`
	// Jobs sacct had no complete record of, left out.
	Skipped int `json:"skipped_jobs"`
}

// Usage compares what successful tasks asked Slurm for with what they used,
// over one or more runs, and suggests smaller requests where they are safe.
func Usage(o UsageOptions, run command.Runner, w io.Writer) error {
	r, err := measure(o, run)
	if err != nil {
		return err
	}
	if o.JSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	r.writeText(w, o.MinTasks)
	return nil
}

func measure(o UsageOptions, run command.Runner) (*UsageReport, error) {
	r := &UsageReport{Logs: o.Logs}
	byName := map[string]*ProcessUsage{}
	get := func(name string) *ProcessUsage {
		if byName[name] == nil {
			byName[name] = &ProcessUsage{Process: name}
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
			p := get(a.process())
			switch {
			case a.state == "OUT_OF_MEMORY":
				p.MemoryFailed++
				continue
			case a.state == "TIMEOUT" || a.exit == "12:0":
				p.TimeFailed++
				continue
			case a.state != "COMPLETED":
				continue
			}
			req, memOK := requestMB(a.job)
			limit, limitOK := slurm.Seconds(a.limit)
			ran, ranOK := slurm.Seconds(a.elapsed)
			if !memOK || !limitOK || !ranOK || a.cpus == 0 {
				r.Skipped++
				continue
			}
			peak := a.maxRSS
			if a.task.workDir != "" {
				peak = max(peak, tracePeakMB(filepath.Join(a.task.workDir, ".command.trace")))
			}
			// sacct rounds to whole seconds: a task that took less ran 0 s and used
			// no measurable CPU time, and reserved nothing for long.
			hours := float64(ran) / 3600
			used := 0.0
			if ran > 0 {
				used = float64(a.cpuSeconds) / float64(ran)
			}
			p.Tasks++
			p.CPUs = max(p.CPUs, a.cpus)
			p.CPUsUsed = max(p.CPUsUsed, used)
			p.MemoryMB = max(p.MemoryMB, req)
			p.PeakMB = max(p.PeakMB, peak)
			p.TimeSeconds = max(p.TimeSeconds, limit)
			p.LongestSecs = max(p.LongestSecs, ran)
			p.IdleCPUHours += max(0, float64(a.cpus)-used) * hours
			p.IdleMemGBHrs += max(0, req-peak) / 1024 * hours
		}
	}
	for _, p := range byName {
		if p.Tasks > 0 || p.MemoryFailed > 0 || p.TimeFailed > 0 {
			p.suggest(o.MinTasks)
			r.Processes = append(r.Processes, *p)
		}
	}
	// Most idle resources first: that is where a change saves the most.
	slices.SortFunc(r.Processes, func(a, b ProcessUsage) int {
		if c := -cmpFloat(a.IdleCPUHours+a.IdleMemGBHrs/4, b.IdleCPUHours+b.IdleMemGBHrs/4); c != 0 {
			return c
		}
		return strings.Compare(a.Process, b.Process)
	})
	return r, nil
}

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
		fmt.Fprintln(w, "No Slurm jobs with accounting records in these logs.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "process\ttasks\tcpus\tcpus used\tmemory\tpeak\ttime\tlongest\tidle cpu-h\tidle GB-h\t")
	var idleCPU, idleMem float64
	for _, p := range r.Processes {
		idleCPU += p.IdleCPUHours
		idleMem += p.IdleMemGBHrs
		if p.Tasks == 0 {
			fmt.Fprintf(tw, "%s\t0\t\t\t\t\t\t\t\t\t\n", p.Process)
			continue
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\t%.1f\t%s\t%s\t%s\t%s\t%.1f\t%.1f\t\n", p.Process, p.Tasks, p.CPUs, p.CPUsUsed,
			slurm.HumanMB(p.MemoryMB), slurm.HumanMB(p.PeakMB), hms(p.TimeSeconds), hms(p.LongestSecs), p.IdleCPUHours, p.IdleMemGBHrs)
	}
	_ = tw.Flush() // writes to w; its errors are w's
	fmt.Fprintf(w, "\nReserved and not used: %.1f CPU-hours and %.1f GB-hours of memory", idleCPU, idleMem)
	if r.Skipped > 0 {
		fmt.Fprintf(w, " (%d jobs without a complete accounting record left out)", r.Skipped)
	}
	fmt.Fprintln(w, ".")
	fmt.Fprintln(w, "cpus used is the busiest task's CPU time over its run time; peak is Slurm's sampled MaxRSS,\n"+
		"or the trace's peak_rss when it is higher. Slurm samples every 30 s by default and misses short spikes.")

	var lines []string
	for _, p := range r.Processes {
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
		var why []string
		if p.MemoryFailed > 0 {
			why = append(why, fmt.Sprintf("%d ran out of memory", p.MemoryFailed))
		}
		if p.TimeFailed > 0 {
			why = append(why, fmt.Sprintf("%d ran out of time", p.TimeFailed))
		}
		switch {
		case len(settings) > 0 && len(why) > 0:
			lines = append(lines, fmt.Sprintf("    withName: '%s' { %s }  // not lowered: %s", p.Process, strings.Join(settings, "; "), strings.Join(why, ", ")))
		case len(settings) > 0:
			lines = append(lines, fmt.Sprintf("    withName: '%s' { %s }", p.Process, strings.Join(settings, "; ")))
		}
	}
	if len(lines) == 0 {
		fmt.Fprintf(w, "\nNo request is far above what its tasks used (with at least %d tasks per process).\n", minTasks)
		return
	}
	fmt.Fprintf(w, "\nSmaller requests, sized with headroom from processes with at least %d successful tasks\n"+
		"(memory 1.5x the peak, time 2x the longest, CPUs 1.25x the busiest). They hold only\n"+
		"for inputs like those measured: include your largest samples before you adopt them.\n"+
		"Pipelines that raise requests on retry lose that increase for these settings.\n\nprocess {\n", minTasks)
	for _, l := range lines {
		fmt.Fprintln(w, l)
	}
	fmt.Fprintln(w, "}")
}
