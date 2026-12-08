package preflight

import (
	"fmt"
	"math"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// DefaultQueueSize is how many jobs Nextflow's grid executors keep queued or
// running at once unless executor.queueSize says otherwise.
const DefaultQueueSize = 100

// jobLimit is one limit on how many of the user's jobs Slurm takes at once.
type jobLimit struct {
	submit bool   // limits queued and running jobs; otherwise running ones
	max    int    // the limit
	used   int    // jobs counting against it now
	about  string // which limit, for the report
}

func (l jobLimit) left() int { return max(0, l.max-l.used) }

func (l jobLimit) String() string {
	return fmt.Sprintf("%s: %d, %d in use", l.about, l.max, l.used)
}

// assocRecord is one association from `scontrol show assoc_mgr flags=assoc`.
type assocRecord struct {
	account, user, partition, lineage string
	isDefault                         bool
	limits                            map[string]string // GrpJobs -> "4(0)"
}

var assocField = regexp.MustCompile(`(\w+)=(\S*)`)

func parseAssocMgr(out string) []assocRecord {
	var records []assocRecord
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "ClusterName=") {
			records = append(records, assocRecord{limits: map[string]string{}})
		}
		if len(records) == 0 {
			continue
		}
		r := &records[len(records)-1]
		for _, m := range assocField.FindAllStringSubmatch(line, -1) {
			switch key, value := m[1], m[2]; key {
			case "Account":
				r.account = value
			case "UserName":
				r.user, _, _ = strings.Cut(value, "(") // alice(1002)
			case "Partition":
				r.partition = value
			case "Lineage":
				r.lineage = value
			case "DefAssoc":
				r.isDefault = value == "Yes"
			case "GrpJobs", "GrpSubmitJobs", "MaxJobs", "MaxSubmitJobs":
				r.limits[key] = value
			}
		}
	}
	return records
}

// limitValue reads "5(2)": limit 5, 2 in use. "N(0)" and "" are no limit,
// and so is a negative number, which is how sacctmgr is told to remove one.
func limitValue(s string) (limit, used int, ok bool) {
	v, rest, _ := strings.Cut(s, "(")
	limit, err := strconv.Atoi(v)
	if err != nil || limit < 0 {
		return 0, 0, false
	}
	used, _ = strconv.Atoi(strings.TrimSuffix(rest, ")"))
	return limit, max(used, 0), true
}

// assocLimits are the job-count limits of the user's association in the
// account, and the group limits of the accounts above it, which their other
// users share.
func assocLimits(records []assocRecord, me, account string) ([]jobLimit, string) {
	var mine *assocRecord
	for i, r := range records {
		if r.user != me || r.partition != "" {
			continue
		}
		if (account != "" && r.account == account) || (account == "" && r.isDefault) {
			mine = &records[i]
		}
	}
	if mine == nil {
		return nil, ""
	}
	var limits []jobLimit
	add := func(r assocRecord, key string, submit bool, about string) {
		if limit, used, ok := limitValue(r.limits[key]); ok {
			limits = append(limits, jobLimit{submit, limit, used, about})
		}
	}
	who := fmt.Sprintf("%s in account %s", me, mine.account)
	add(*mine, "MaxSubmitJobs", true, "MaxSubmitJobs of "+who)
	add(*mine, "GrpSubmitJobs", true, "GrpSubmitJobs of "+who)
	add(*mine, "MaxJobs", false, "MaxJobs of "+who)
	add(*mine, "GrpJobs", false, "GrpJobs of "+who)
	for _, r := range records {
		// Accounts above the user's association: their lineage is a prefix of it.
		if r.user != "" || r.partition != "" || r.lineage == "" || !strings.HasPrefix(mine.lineage, r.lineage) {
			continue
		}
		add(r, "GrpSubmitJobs", true, "GrpSubmitJobs of account "+r.account+", shared by its users")
		add(r, "GrpJobs", false, "GrpJobs of account "+r.account+", shared by its users")
	}
	return limits, mine.account
}

// qosLimits are the job-count limits of a QOS. Jobs in use are counted from
// squeue, which shows only the user's own jobs where PrivateData hides others.
func qosLimits(qos, me, account string, run command.Runner) []jobLimit {
	return qosLimitsOf(qos, "--qos="+qos, "QOS "+qos, me, account, run)
}

// partitionQOS is the QOS a partition imposes on every job in it, if any.
func partitionQOS(partition string, run command.Runner) string {
	out, err := run(30*time.Second, "scontrol", "--oneliner", "show", "partition", partition)
	if err != nil {
		return ""
	}
	for f := range strings.FieldsSeq(out) {
		if qos, found := strings.CutPrefix(f, "QoS="); found && qos != "N/A" {
			return qos
		}
	}
	return ""
}

// partitionLimits are the job-count limits of a partition's QOS. They count
// every job in the partition, whatever QOS the job asked for.
func partitionLimits(partition, me, account string, run command.Runner) []jobLimit {
	qos := partitionQOS(partition, run)
	if qos == "" {
		return nil
	}
	return qosLimitsOf(qos, "--partition="+partition, "QOS "+qos+" of partition "+partition, me, account, run)
}

// qosLimitsOf reads a QOS's limits, counting the jobs squeue's filter selects.
func qosLimitsOf(qos, filter, name, me, account string, run command.Runner) []jobLimit {
	out, err := run(30*time.Second, "sacctmgr", "--noheader", "--parsable2", "show", "qos", "where", "name="+qos,
		"format=MaxJobsPU,MaxSubmitPU,MaxJobsPA,MaxSubmitPA,GrpJobs,GrpSubmit")
	if err != nil {
		return nil
	}
	f := strings.Split(strings.TrimSpace(firstLine(out)), "|")
	if len(f) != 6 {
		return nil
	}
	queue, _ := run(30*time.Second, "squeue", "--noheader", filter, "--format=%u|%a|%t")
	var userAll, userRun, acctAll, acctRun, all, running int
	for line := range strings.SplitSeq(queue, "\n") {
		p := strings.Split(strings.TrimSpace(line), "|")
		if len(p) != 3 {
			continue
		}
		isRun := p[2] == "R" || p[2] == "CG"
		all++
		if isRun {
			running++
		}
		if p[0] == me {
			userAll++
			if isRun {
				userRun++
			}
		}
		if p[1] == account {
			acctAll++
			if isRun {
				acctRun++
			}
		}
	}
	var limits []jobLimit
	for i, l := range []struct {
		submit bool
		used   int
		about  string
	}{
		{false, userRun, "MaxJobsPerUser of " + name},
		{true, userAll, "MaxSubmitJobsPerUser of " + name},
		{false, acctRun, "MaxJobsPerAccount of " + name},
		{true, acctAll, "MaxSubmitJobsPerAccount of " + name},
		{false, running, "GrpJobs of " + name + ", shared by its users"},
		{true, all, "GrpSubmitJobs of " + name + ", shared by its users"},
	} {
		if n, err := strconv.Atoi(f[i]); err == nil {
			limits = append(limits, jobLimit{l.submit, n, l.used, l.about})
		}
	}
	return limits
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// queueSize is how many jobs Nextflow keeps queued at once in this pipeline.
// 0 means no limit, from Nextflow 23.10.0 on; before, it was ignored
// (nextflow-io/nextflow#4228). nf is the Nextflow version, if known.
func queueSize(config map[string]string, nf *version) (n int, unlimited bool, from string) {
	for _, key := range []string{"executor.$slurm.queueSize", "executor.queueSize"} {
		v, err := strconv.Atoi(config[key])
		switch {
		case err != nil || v < 0:
			continue
		case v > 0:
			return v, false, key + " = " + config[key]
		case nf == nil || !nf.before(version{23, 10, 0}):
			return 0, true, key + " = 0, no limit"
		}
	}
	return DefaultQueueSize, false, fmt.Sprintf("Nextflow's default executor.queueSize of %d", DefaultQueueSize)
}

// checkJobLimits compares the jobs Nextflow will queue at once with what Slurm
// takes from the user. Past a submit limit sbatch refuses the job, and the run
// stops; past a run limit, jobs wait. tasks is the dry run's number of tasks,
// 0 if unknown.
func checkJobLimits(o Options, config map[string]string, nf *version, partitions []string, tasks int, run command.Runner, report func(string, string)) {
	enforce, err := run(30*time.Second, "scontrol", "show", "config")
	if err != nil {
		report("SKIP", "could not read Slurm's configuration: "+command.OneLine(enforce, err))
		return
	}
	if !strings.Contains(configValue(enforce, "AccountingStorageEnforce"), "limits") {
		report("OK", "Slurm does not enforce job-count limits here (AccountingStorageEnforce)")
		return
	}
	u, err := user.Current()
	if err != nil {
		report("SKIP", "could not tell who you are: "+err.Error())
		return
	}
	args := []string{"show", "assoc_mgr", "users=" + u.Username, "flags=assoc"}
	out, err := run(30*time.Second, "scontrol", args...)
	if err != nil {
		report("SKIP", "could not read your association's limits: "+command.OneLine(out, err))
		return
	}
	limits, account := assocLimits(parseAssocMgr(out), u.Username, o.Account)
	qos := o.QOS
	if qos == "" {
		qos = defaultQOS(u.Username, account, run)
	}
	if qos != "" {
		limits = append(limits, qosLimits(qos, u.Username, account, run)...)
	}
	for _, p := range partitions {
		limits = append(limits, partitionLimits(p, u.Username, account, run)...)
	}

	size, unlimited, sizeFrom := queueSize(config, nf)
	want, wantFrom := size, sizeFrom
	if tasks > 0 && (unlimited || tasks < size) {
		want, wantFrom = tasks, fmt.Sprintf("the pipeline has %d tasks in the dry run", tasks)
	} else if unlimited {
		// No limit and no task count: as many as become ready at once.
		want, wantFrom = math.MaxInt, sizeFrom
	}
	tightest := func(submit bool) (jobLimit, bool) {
		var best jobLimit
		found := false
		for _, l := range limits {
			if l.submit == submit && (!found || l.left() < best.left()) {
				best, found = l, true
			}
		}
		return best, found
	}
	sub, hasSub := tightest(true)
	runL, hasRun := tightest(false)
	switch {
	case hasSub && sub.left() == 0:
		// No queue size helps: sbatch refuses the first job.
		report("FAIL", fmt.Sprintf("Slurm takes no more queued jobs from you (%s): sbatch refuses every job until some of "+
			"those finish. Wait for them, or cancel the ones you do not need (squeue --me)", sub))
	case hasSub && want > sub.left() && tasks > 0:
		report("FAIL", fmt.Sprintf("Slurm takes %d more queued jobs from you (%s), but Nextflow queues up to %d at once (%s; %s): "+
			"sbatch refuses the rest and the run stops. Set executor.queueSize = %d, or less if you run other pipelines at the same time",
			sub.left(), sub, want, sizeFrom, wantFrom, max(1, sub.left())))
	case hasSub && want > sub.left():
		report("WARN", fmt.Sprintf("Slurm takes %d more queued jobs from you (%s), but Nextflow queues %s at once (%s): "+
			"once that many tasks are ready, sbatch refuses the rest and the run stops. Set executor.queueSize = %d",
			sub.left(), sub, upTo(want), sizeFrom, max(1, sub.left())))
	case hasSub:
		report("OK", fmt.Sprintf("Slurm takes %d more queued jobs from you (%s); Nextflow queues %s (%s)", sub.left(), sub, upTo(want), wantFrom))
	}
	switch {
	case hasRun && runL.left() == 0:
		report("INFO", fmt.Sprintf("none of your jobs start until some of those running finish (%s); they wait in the queue", runL))
	case hasRun && want > runL.left():
		report("INFO", fmt.Sprintf("at most %d more of your jobs run at once (%s); the rest wait in the queue", runL.left(), runL))
	case !hasSub && !hasRun:
		report("OK", "no job-count limits apply to you"+qosNote(qos))
	}
}

// upTo says how many jobs Nextflow queues at once.
func upTo(n int) string {
	if n == math.MaxInt {
		return "every ready task"
	}
	return fmt.Sprintf("up to %d", n)
}

func qosNote(qos string) string {
	if qos == "" {
		return ""
	}
	return " or QOS " + qos
}

// configValue reads one setting from `scontrol show config`.
func configValue(out, key string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if k, v, found := strings.Cut(line, "="); found && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// defaultQOS is the QOS a job gets without --qos: the association's default.
func defaultQOS(me, account string, run command.Runner) string {
	args := []string{"--noheader", "--parsable2", "show", "assoc", "where", "users=" + me}
	if account != "" {
		args = append(args, "accounts="+account)
	}
	out, err := run(30*time.Second, "sacctmgr", append(args, "format=Partition,DefaultQOS,QOS")...)
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 3 || f[0] != "" {
			continue
		}
		if f[1] != "" {
			return f[1]
		}
		// Without a default, a single allowed QOS is the one used.
		if list := strings.Split(f[2], ","); len(list) == 1 && list[0] != "" {
			return list[0]
		}
	}
	return ""
}
