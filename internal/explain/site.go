package explain

import (
	"cmp"
	"fmt"
	"io"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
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
	// By the runs' work directories, which usually name the project.
	Runs []RunUsage `json:"work_dirs"`
}

// AccountUsage is what the Nextflow jobs of one Slurm account reserved and
// did not use.
type AccountUsage struct {
	Account      string  `json:"account"`
	Users        int     `json:"users"`
	Tasks        int     `json:"tasks"`
	IdleCPUHours float64 `json:"idle_cpu_hours"`
	IdleMemGBHrs float64 `json:"idle_memory_gb_hours"`
}

// RunUsage is what one user's jobs in one work directory reserved and did
// not use.
type RunUsage struct {
	WorkDir      string  `json:"work_dir"`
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
// The period is read a day at a time, and each day is added up before the
// next is read, so a long period of a busy site needs neither one huge sacct
// answer nor the memory to hold it.
func measureSite(o UsageOptions, run command.Runner) (*UsageReport, error) {
	since := o.Since
	if since == "" {
		since = DefaultSince
	}
	until := o.Until
	if until == "" {
		until = "now"
	}
	r := &UsageReport{Site: true, Since: since, Until: until}
	byKey := map[string]*ProcessUsage{}
	byRun := map[string]*ProcessUsage{} // user, then the run's work directory
	byAccount := map[string]*ProcessUsage{}
	accountUsers := map[string]map[string]bool{}
	users := map[string]bool{}
	seen := map[string]bool{} // a job running across midnight is in two days
	for _, p := range periods(since, until, time.Now()) {
		args := []string{"-n", "-P", "--delimiter=" + siteDelimiter, "-S", p[0], "-E", p[1],
			"-o", "JobID,JobName,User,State,ExitCode,ReqMem,Timelimit,Elapsed,MaxRSS,AllocCPUS,TotalCPU,Account,WorkDir"}
		if o.Users != "" {
			args = append(args, "-u", o.Users)
		} else {
			args = append(args, "--allusers")
		}
		if o.Accounts != "" {
			args = append(args, "-A", o.Accounts)
		}
		out, err := run(10*time.Minute, "sacct", args...)
		if err != nil {
			return nil, fmt.Errorf("sacct for %s to %s: %w: %s", p[0], p[1], err, firstLines(out, 5))
		}
		for _, x := range siteRows(out, seen) {
			users[x.user] = true
			key := x.user + "\x00" + x.process
			if byKey[key] == nil {
				byKey[key] = &ProcessUsage{User: x.user, Process: x.process, Selector: selectorOf(x.process)}
			}
			// The trace is not read: the work directories are other users', and many.
			if !byKey[key].add(x.j, 0) {
				r.Skipped++
			}
			runKey := x.user + "\x00" + x.workDir
			if byRun[runKey] == nil {
				byRun[runKey] = &ProcessUsage{User: x.user, Process: x.workDir}
			}
			byRun[runKey].add(x.j, 0)
			if byAccount[x.account] == nil {
				byAccount[x.account] = &ProcessUsage{Process: x.account}
				accountUsers[x.account] = map[string]bool{}
			}
			if byAccount[x.account].add(x.j, 0) {
				accountUsers[x.account][x.user] = true
			}
		}
	}
	r.Processes = collect(byKey, o.MinTasks)
	r.Users = perUser(r.Processes, byRun)
	r.Accounts = perAccount(byAccount, accountUsers)
	if me, err := user.Current(); err == nil && o.Users == "" && len(users) == 1 && users[me.Username] {
		r.OnlyCaller = me.Username
	}
	return r, nil
}

type siteRow struct {
	user, process, account, workDir string
	j                               job
}

// siteRows reads one sacct answer: Nextflow's jobs not seen before, with the
// memory peak of their steps.
func siteRows(out string, seen map[string]bool) []siteRow {
	var rows []siteRow
	index := map[string]int{}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(line, siteDelimiter)
		if len(f) < 13 {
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
		if !ok || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		state, _, _ := strings.Cut(f[3], " ")
		cpus, _ := strconv.Atoi(f[9])
		cpuTime, _ := slurm.Seconds(f[10])
		index[f[0]] = len(rows)
		// WorkDir is last: a path may contain the delimiter.
		rows = append(rows, siteRow{f[2], process, f[11], runWorkDir(strings.Join(f[12:], siteDelimiter)),
			job{id: f[0], state: state, exit: f[4], reqMem: f[5], limit: f[6], elapsed: f[7], cpus: cpus, cpuSeconds: cpuTime}})
	}
	return rows
}

// runWorkDir is the run's work directory, from a task's: Nextflow puts each
// task in WORK/ab/cdef0123...
func runWorkDir(taskDir string) string {
	dir := filepath.Clean(taskDir)
	if taskDir == "" || dir == "/" || dir == "." {
		return "unknown"
	}
	return filepath.Dir(filepath.Dir(dir))
}

// periods splits a period into days, when sacct's -S and -E values can be read
// here: "now", "now-7days" (or hours, minutes, weeks) and dates such as
// 2026-11-01 or 2026-11-01T08:00. Otherwise sacct gets the period whole.
func periods(since, until string, now time.Time) [][2]string {
	from, ok1 := sacctTime(since, now)
	to, ok2 := sacctTime(until, now)
	if !ok1 || !ok2 || !from.Before(to) {
		return [][2]string{{since, until}}
	}
	const layout = "2006-01-02T15:04:05"
	var list [][2]string
	for start := from; start.Before(to); start = start.Add(24 * time.Hour) {
		end := start.Add(24 * time.Hour)
		if end.After(to) {
			end = to
		}
		list = append(list, [2]string{start.Format(layout), end.Format(layout)})
	}
	return list
}

var relativeTime = regexp.MustCompile(`^now(?:-(\d+)(minutes?|hours?|days?|weeks?))?$`)

func sacctTime(s string, now time.Time) (time.Time, bool) {
	if m := relativeTime.FindStringSubmatch(s); m != nil {
		if m[1] == "" {
			return now, true
		}
		n, _ := strconv.Atoi(m[1])
		unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[m[2][0]]
		return now.Add(-time.Duration(n) * unit), true
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func perUser(processes []ProcessUsage, byRun map[string]*ProcessUsage) []UserUsage {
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
	for _, run := range byRun {
		if u := byUser[run.User]; u != nil && run.Tasks > 0 {
			u.Runs = append(u.Runs, RunUsage{WorkDir: run.Process, Tasks: run.Tasks,
				IdleCPUHours: run.IdleCPUHours, IdleMemGBHrs: run.IdleMemGBHrs})
		}
	}
	var list []UserUsage
	for _, u := range byUser {
		slices.SortFunc(u.Runs, func(a, b RunUsage) int {
			if c := -cmpFloat(a.IdleCPUHours+a.IdleMemGBHrs/4, b.IdleCPUHours+b.IdleMemGBHrs/4); c != 0 {
				return c
			}
			return strings.Compare(a.WorkDir, b.WorkDir)
		})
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

// perAccount totals each account's jobs, the largest waste first.
func perAccount(byAccount map[string]*ProcessUsage, users map[string]map[string]bool) []AccountUsage {
	var list []AccountUsage
	for name, a := range byAccount {
		if a.Tasks > 0 {
			list = append(list, AccountUsage{Account: cmp.Or(name, "none"), Users: len(users[name]), Tasks: a.Tasks,
				IdleCPUHours: a.IdleCPUHours, IdleMemGBHrs: a.IdleMemGBHrs})
		}
	}
	slices.SortFunc(list, func(a, b AccountUsage) int {
		if c := -cmpFloat(a.IdleCPUHours+a.IdleMemGBHrs/4, b.IdleCPUHours+b.IdleMemGBHrs/4); c != 0 {
			return c
		}
		return strings.Compare(a.Account, b.Account)
	})
	return list
}

func (r *UsageReport) writeAccounts(w io.Writer) {
	if len(r.Accounts) == 0 {
		return
	}
	fmt.Fprintln(w, "By Slurm account:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  account\tusers\ttasks\tidle cpu-h\tidle GB-h\t")
	for _, a := range r.Accounts {
		fmt.Fprintf(tw, "  %s\t%d\t%d\t%.1f\t%.1f\t\n", a.Account, a.Users, a.Tasks, a.IdleCPUHours, a.IdleMemGBHrs)
	}
	_ = tw.Flush() // writes to w; its errors are w's
	fmt.Fprintln(w)
}

func (r *UsageReport) writeUsers(w io.Writer) {
	fmt.Fprintln(w, "\nBy user, and by the work directory of their runs:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  \ttasks\tidle cpu-h\tidle GB-h\t")
	for _, u := range r.Users {
		fmt.Fprintf(tw, "  %s\t%d\t%.1f\t%.1f\t\n", u.User, u.Tasks, u.IdleCPUHours, u.IdleMemGBHrs)
		for _, run := range u.Runs {
			fmt.Fprintf(tw, "    %s\t%d\t%.1f\t%.1f\t\n", run.WorkDir, run.Tasks, run.IdleCPUHours, run.IdleMemGBHrs)
		}
	}
	_ = tw.Flush() // writes to w; its errors are w's
	fmt.Fprintln(w)
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	return strings.Join(lines[:min(n, len(lines))], "\n")
}
