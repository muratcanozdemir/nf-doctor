// Package explain names the cause of failures after a Nextflow run on Slurm.
package explain

import (
	"fmt"
	"io"
	"maps"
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
		"-o", "JobID,State,ExitCode,ReqMem,Timelimit,Elapsed,NodeList,End,MaxRSS,AllocCPUS,TotalCPU,WorkDir")
	if err != nil {
		return nil, fmt.Errorf("sacct: %w: %s", err, out)
	}
	jobs := map[string]job{}
	rss := map[string]float64{}
	for line := range strings.SplitSeq(out, "\n") {
		// WorkDir is last so that a "|" in it does not shift the other fields.
		f := strings.SplitN(line, "|", 12)
		if len(f) != 12 {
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
		cpus, _ := strconv.Atoi(f[9])
		cpuTime, _ := slurm.Seconds(f[10])
		jobs[f[0]] = job{id: f[0], state: state, exit: f[2], reqMem: f[3], limit: f[4], elapsed: f[5],
			node: f[6], end: f[7], workDir: f[11], cpus: cpus, cpuSeconds: cpuTime}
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
			e.errorText = tail(filepath.Join(workDir, name), 40)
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

// finding is a failed attempt with what its work directory showed.
type finding struct {
	attempt
	evidence
	cause string
	fix   string
}
