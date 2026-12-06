package explain

import (
	"fmt"
	"io"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// DefaultSince is the period -site reads by default, in sacct's syntax.
const DefaultSince = "now-7days"

// siteDelimiter separates sacct's fields: job names may contain "|".
const siteDelimiter = "|~|"

// UserUsage is what one user's Nextflow jobs reserved and did not use.
type UserUsage struct {
	User         string  `json:"user"`
	Tasks        int     `json:"tasks"`
	IdleCPUHours float64 `json:"idle_cpu_hours"`
	IdleMemGBHrs float64 `json:"idle_memory_gb_hours"`
}

// jobTag is the task tag Nextflow appends to the process name, as in
// "nf-NF_SORT_(sample_1)": the default job name is "nf-" and the task name,
// with " ", "/", ":" and a few other characters replaced with "_".
var jobTag = regexp.MustCompile(`_\(.*\)$`)

// processOfJob gives the process name in a Nextflow job name, or false if the
// job was not named by Nextflow.
func processOfJob(name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, "nf-")
	if !ok || rest == "" {
		return "", false
	}
	return jobTag.ReplaceAllString(rest, ""), true
}

// selectorOf is a withName pattern that matches the process whatever "_" stood
// for in its job name: withName takes a regular expression.
func selectorOf(process string) string {
	if !strings.Contains(process, "_") {
		return process
	}
	return strings.ReplaceAll(regexp.QuoteMeta(process), "_", "[_:]")
}

// measureSite reads every user's Nextflow jobs in a period from Slurm's
// accounting. Nextflow's jobs are those it named, "nf-" and the task name.
func measureSite(o UsageOptions, run command.Runner) (*UsageReport, error) {
	since := o.Since
	if since == "" {
		since = DefaultSince
	}
	until := o.Until
	if until == "" {
		until = "now"
	}
	args := []string{"-n", "-P", "--delimiter=" + siteDelimiter, "-S", since, "-E", until,
		"-o", "JobID,JobName,User,State,ExitCode,ReqMem,Timelimit,Elapsed,MaxRSS,AllocCPUS,TotalCPU"}
	if o.Users != "" {
		args = append(args, "-u", o.Users)
	} else {
		args = append(args, "--allusers")
	}
	if o.Accounts != "" {
		args = append(args, "-A", o.Accounts)
	}
	// A week of a busy site is a large answer.
	out, err := run(10*time.Minute, "sacct", args...)
	if err != nil {
		return nil, fmt.Errorf("sacct: %w: %s", err, firstLines(out, 5))
	}
	r := &UsageReport{Site: true, Since: since, Until: until}
	type row struct {
		user, process string
		j             job
	}
	var rows []row
	index := map[string]int{}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(line, siteDelimiter)
		if len(f) != 11 {
			continue
		}
		// Steps (12.batch) carry the memory measurements; their name is the step's.
		if parent, _, isStep := strings.Cut(f[0], "."); isStep {
			if i, ok := index[parent]; ok {
				if mb, ok := slurm.MB(f[8]); ok {
					rows[i].j.maxRSS = max(rows[i].j.maxRSS, mb)
				}
			}
			continue
		}
		process, ok := processOfJob(f[1])
		if !ok {
			continue
		}
		state, _, _ := strings.Cut(f[3], " ")
		cpus, _ := strconv.Atoi(f[9])
		cpuTime, _ := slurm.Seconds(f[10])
		index[f[0]] = len(rows)
		rows = append(rows, row{f[2], process, job{id: f[0], state: state, exit: f[4], reqMem: f[5],
			limit: f[6], elapsed: f[7], cpus: cpus, cpuSeconds: cpuTime}})
	}

	byKey := map[string]*ProcessUsage{}
	users := map[string]bool{}
	for _, x := range rows {
		users[x.user] = true
		key := x.user + "\x00" + x.process
		if byKey[key] == nil {
			byKey[key] = &ProcessUsage{User: x.user, Process: x.process, Selector: selectorOf(x.process)}
		}
		// The trace is not read: the work directories are other users', and many.
		if !byKey[key].add(x.j, 0) {
			r.Skipped++
		}
	}
	r.Processes = collect(byKey, o.MinTasks)
	r.Users = perUser(r.Processes)
	if me, err := user.Current(); err == nil && o.Users == "" && len(users) == 1 && users[me.Username] {
		r.OnlyCaller = me.Username
	}
	return r, nil
}

func perUser(processes []ProcessUsage) []UserUsage {
	byUser := map[string]*UserUsage{}
	for _, p := range processes {
		u := byUser[p.User]
		if u == nil {
			u = &UserUsage{User: p.User}
			byUser[p.User] = u
		}
		u.Tasks += p.Tasks
		u.IdleCPUHours += p.IdleCPUHours
		u.IdleMemGBHrs += p.IdleMemGBHrs
	}
	var list []UserUsage
	for _, u := range byUser {
		list = append(list, *u)
	}
	slices.SortFunc(list, func(a, b UserUsage) int {
		if c := -cmpFloat(a.IdleCPUHours+a.IdleMemGBHrs/4, b.IdleCPUHours+b.IdleMemGBHrs/4); c != 0 {
			return c
		}
		return strings.Compare(a.User, b.User)
	})
	return list
}

func (r *UsageReport) writeUsers(w io.Writer) {
	fmt.Fprintln(w, "\nBy user:")
	for _, u := range r.Users {
		fmt.Fprintf(w, "  %-12s %5d tasks  %8.1f idle CPU-hours  %8.1f idle GB-hours\n", u.User, u.Tasks, u.IdleCPUHours, u.IdleMemGBHrs)
	}
	fmt.Fprintln(w)
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	return strings.Join(lines[:min(n, len(lines))], "\n")
}
