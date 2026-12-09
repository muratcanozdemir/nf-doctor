package explain

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// Options says what to read and how to report.
type Options struct {
	Log    string
	JSON   bool   // write the report as JSON
	Bundle string // also write a support bundle to this path
}

// Run reads a Nextflow log and writes a report. It returns false if it found a failure.
func Run(o Options, run command.Runner, w io.Writer) (bool, error) {
	r, err := Analyze(o.Log, run)
	if err != nil {
		return false, err
	}
	if o.JSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			return false, err
		}
	} else {
		r.WriteText(w)
	}
	// After the report, so that a bundle that cannot be written costs only itself.
	if o.Bundle != "" {
		if err := writeBundle(o.Bundle, r, run); err != nil {
			return r.OK(), fmt.Errorf("writing the bundle: %w", err)
		}
		if !o.JSON {
			fmt.Fprintf(w, "\nSupport bundle written to %s. Read it before you share it; see its MANIFEST.txt.\n", o.Bundle)
		}
	}
	if r.Result == "incomplete" {
		return true, fmt.Errorf("%w: %s", ErrIncomplete, r.Incomplete)
	}
	return r.OK(), nil
}

// WriteText writes the report for people: what stopped the run, what followed
// from that, what else failed, and what to change.
func (r *Report) WriteText(w io.Writer) {
	for _, note := range r.Notes {
		fmt.Fprintf(w, "Note: %s\n", note)
	}
	for _, p := range r.Launch {
		fmt.Fprintln(w, p.Message)
		for _, d := range p.Details {
			fmt.Fprintf(w, "    %s\n", d)
		}
		if p.Fix != "" {
			fmt.Fprintf(w, "  Fix: %s\n", p.Fix)
		}
	}
	if r.Jobs == 0 && r.Cached > 0 && len(r.Launch) == 0 && len(r.attempts) == 0 {
		fmt.Fprintf(w, "Nothing to explain: all %d tasks were cached.\n", r.Cached)
		return
	}
	switch {
	case r.Lost != nil:
		fmt.Fprintf(w, "The run ended without Nextflow finishing: its log stops at %s with no closing line.\n"+
			"  The Nextflow process itself was stopped: killed, out of memory, or its terminal or job ended.\n"+
			"  Run it inside a batch job or a terminal multiplexer, and resume with -resume.\n",
			r.Lost.LogEnds.Format("2006-01-02 15:04"))
		if r.Lost.Unfinished > 0 {
			fmt.Fprintf(w, "  %d job(s) it submitted are still running unattended.\n", r.Lost.Unfinished)
		}
	case r.StoppedBy != nil:
		fmt.Fprintf(w, "The run stopped because %s failed.\n", r.StoppedBy.Task)
		writeFailure(w, *r.StoppedBy)
	case r.StoppedByTask != "" && len(r.Launch) == 0:
		fmt.Fprintf(w, "The run stopped because %s failed; sacct has no record of that job.\n", r.StoppedByTask)
	}
	if len(r.Cancelled) > 0 {
		fmt.Fprintf(w, "\n%d task(s) were cancelled when Nextflow stopped the run, not because they failed:\n  %s\n",
			len(r.Cancelled), strings.Join(r.Cancelled, ", "))
	}
	if len(r.Failures) > 0 && (r.StoppedBy != nil || r.Lost != nil) {
		fmt.Fprintln(w, "\nOther failures:")
	}
	for _, g := range r.Failures {
		if len(g.Jobs) > 1 {
			fmt.Fprintf(w, "\n%s failed %d times this way (jobs %s); the first:", g.Process, len(g.Jobs), strings.Join(g.Jobs, ", "))
		}
		writeFailure(w, g.First)
	}
	for _, f := range r.Recovered {
		fmt.Fprintf(w, "\n%s (job %s) failed, then succeeded on retry.\n  %s\n", f.Task, f.Job, f.Cause)
	}
	for _, wt := range r.Waiting {
		if wt.NeverStarts {
			fmt.Fprintf(w, "\n%s (job %s) will not start: Slurm holds it for %s, because %s.\n"+
				"  Change the process's request, or the account or QOS it runs under, and check with nf-doctor preflight.\n",
				wt.Task, wt.Job, wt.Reason, wt.Meaning)
		}
	}
	if r.Unfinished > 0 && r.Lost == nil {
		fmt.Fprintf(w, "\n%d job(s) are still pending or running.\n", r.Unfinished)
		for _, wt := range r.Waiting {
			if !wt.NeverStarts {
				meaning := ""
				if wt.Meaning != "" {
					meaning = ": " + wt.Meaning
				}
				fmt.Fprintf(w, "  %s (job %s) is pending for %s%s\n", wt.Task, wt.Job, wt.Reason, meaning)
			}
		}
	}
	for _, i := range r.Idle {
		fmt.Fprintf(w, "\n%s (job %s) has run %s and used %.1f%% of the CPU time of its %d CPU(s).\n"+
			"  It may be waiting on a download, a lock or a network mount, or hung. Look at it with\n"+
			"  `srun --jobid %s --overlap top -bn1` and at the end of .command.log in its work directory.\n",
			i.Task, i.Job, hms(i.ElapsedSeconds), i.CPUPercent, i.CPUs, i.Job)
	}
	if len(r.Suggestions) > 0 {
		fmt.Fprintln(w, "\nSuggested configuration (replaces the pipeline's setting for these processes,")
		fmt.Fprintln(w, "including any increase on retry; check it with nf-doctor preflight):")
		fmt.Fprintln(w, "\nprocess {")
		for _, s := range r.Suggestions {
			var settings []string
			if s.Memory != "" {
				settings = append(settings, fmt.Sprintf("memory = '%s'", s.Memory))
			}
			if s.Time != "" {
				settings = append(settings, fmt.Sprintf("time = '%s'", s.Time))
			}
			fmt.Fprintf(w, "    withName: '%s' { %s }\n", s.Process, strings.Join(settings, "; "))
		}
		fmt.Fprintln(w, "}")
	}
	if r.Result == "ok" && len(r.attempts) > 0 {
		fmt.Fprintf(w, "No failed Slurm jobs among %d.\n", r.Jobs)
	}
}

func writeFailure(w io.Writer, f Failure) {
	fmt.Fprintf(w, "\n%s (job %s)\n  %s\n", f.Task, f.Job, f.Cause)
	if f.Fix != "" {
		fmt.Fprintf(w, "  Fix: %s\n", f.Fix)
	}
	if usage := usageLine(f); usage != "" {
		fmt.Fprintf(w, "  %s\n", usage)
	}
	exit := f.ExitFile
	if exit == "" {
		exit = "missing"
	}
	dir := f.WorkDir
	if dir == "" {
		dir = "unknown"
	}
	node := " on " + f.Node
	if f.Node == "" || f.Node == "None assigned" { // the job never started
		node = ""
	}
	fmt.Fprintf(w, "  slurm: %s %s%s\n  .exitcode: %s\n  work dir: %s\n", f.State, f.Exit, node, exit, dir)
	for _, line := range f.Stderr {
		fmt.Fprintf(w, "    | %s\n", line)
	}
}

// usageLine states what the task asked for and what it used.
func usageLine(f Failure) string {
	var parts []string
	if m := f.Memory; m != nil {
		switch {
		case m.PeakMB == 0:
			parts = append(parts, "memory: requested "+slurm.HumanMB(m.RequestedMB)+"; Slurm recorded no peak")
		case f.note != "":
			parts = append(parts, fmt.Sprintf("memory: requested %s, peak seen %s; %s", slurm.HumanMB(m.RequestedMB), slurm.HumanMB(m.PeakMB), f.note))
		default:
			parts = append(parts, fmt.Sprintf("memory: requested %s, peak seen %s (%.0f%%)", slurm.HumanMB(m.RequestedMB), slurm.HumanMB(m.PeakMB), 100*m.PeakMB/m.RequestedMB))
		}
	}
	if t := f.Time; t != nil {
		parts = append(parts, fmt.Sprintf("time: limit %s, ran %s (%d%%)", hms(t.LimitSeconds), hms(t.ElapsedSeconds), 100*t.ElapsedSeconds/t.LimitSeconds))
	}
	return strings.Join(parts, "; ")
}

// hms writes seconds as sacct does: HH:MM:SS, with a day count when there is one.
func hms(s int) string {
	if s >= 86400 {
		return slurm.FormatSeconds(s)
	}
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s%3600/60, s%60)
}
