package preflight

import (
	"errors"
	"os/user"
	"strings"
	"testing"
	"time"
)

// Edge cases of the job-limit, image and configuration helpers.

func TestLimitValueEdges(t *testing.T) {
	for in, want := range map[string][3]int{
		"N":     {0, 0, 0}, // no limit, no usage shown
		"0(0)":  {0, 0, 1}, // a limit of zero: no jobs at all
		"5(x)":  {5, 0, 1}, // unreadable usage counts as none
		"12(7)": {12, 7, 1},
	} {
		l, u, ok := limitValue(in)
		if l != want[0] || u != want[1] || ok != (want[2] == 1) {
			t.Errorf("%q: %d %d %v", in, l, u, ok)
		}
	}
	if l := (jobLimit{max: 3, used: 5}).left(); l != 0 {
		t.Errorf("over the limit: %d left", l)
	}
}

// Captured on the test cluster after `sacctmgr modify account lab set
// MaxSubmitJobs=2`: Slurm shows the account's Max* limit on the user's
// association too, so reading the user's record is enough.
const inheritedAssoc = `ClusterName=nfd Account=root UserName= Partition= Priority=0 ID=1
    ParentAccount= Lineage=/ DefAssoc=No
    MaxJobs= MaxJobsAccrue= MaxSubmitJobs= MaxWallPJ=
ClusterName=nfd Account=lab UserName= Partition= Priority=0 ID=3
    ParentAccount=root(1) Lineage=/lab/ DefAssoc=Yes
    MaxJobs= MaxJobsAccrue= MaxSubmitJobs=2(0) MaxWallPJ=
ClusterName=nfd Account=lab UserName=alice(1002) Partition= Priority=0 ID=4
    ParentAccount= Lineage=/lab/0-alice/ DefAssoc=Yes
    MaxJobs= MaxJobsAccrue= MaxSubmitJobs=2(0) MaxWallPJ=
`

func TestAssocLimitsEdges(t *testing.T) {
	limits, account := assocLimits(parseAssocMgr(inheritedAssoc), "alice", "")
	if account != "lab" || len(limits) != 1 || !limits[0].submit || limits[0].max != 2 ||
		!strings.Contains(limits[0].about, "MaxSubmitJobs of alice in account lab") {
		t.Errorf("inherited: %q %+v", account, limits)
	}

	two := `ClusterName=c Account=lab UserName= Partition= ID=2
    Lineage=/lab/ DefAssoc=No
    GrpJobs=4(1) GrpSubmitJobs=N(3)
ClusterName=c Account=lab2 UserName= Partition= ID=3
    Lineage=/lab2/ DefAssoc=No
    GrpJobs=1(1)
ClusterName=c Account=lab UserName=alice(1) Partition= ID=4
    Lineage=/lab/0-alice/ DefAssoc=Yes
    MaxSubmitJobs=10(2)
ClusterName=c Account=lab UserName=alice(1) Partition=gpu ID=5
    Lineage=/lab/0-alice/gpu/ DefAssoc=No
    MaxSubmitJobs=1(0)
ClusterName=c Account=other UserName=alice(1) Partition= ID=6
    Lineage=/other/0-alice/ DefAssoc=No
    MaxSubmitJobs=3(0)
`
	records := parseAssocMgr(two)
	limits, account = assocLimits(records, "alice", "")
	var got strings.Builder
	for _, l := range limits {
		got.WriteString(l.String() + "\n")
	}
	// The default association; lab's GrpJobs, not lab2's, whose lineage only
	// starts with the same letters; not the partition-specific association.
	for _, want := range []string{"MaxSubmitJobs of alice in account lab: 10, 2 in use", "GrpJobs of account lab, shared by its users: 4, 1 in use"} {
		if !strings.Contains(got.String(), want) {
			t.Errorf("missing %q in\n%s", want, got.String())
		}
	}
	if account != "lab" || strings.Contains(got.String(), "lab2") || strings.Contains(got.String(), ": 1, 0 in use") || len(limits) != 2 {
		t.Errorf("%q\n%s", account, got.String())
	}
	// An account given with -account is used, not the default.
	if limits, account := assocLimits(records, "alice", "other"); account != "other" || len(limits) != 1 || limits[0].max != 3 {
		t.Errorf("-account other: %q %+v", account, limits)
	}
	// An account the user has no association in: no limits known.
	if limits, account := assocLimits(records, "alice", "nope"); limits != nil || account != "" {
		t.Errorf("-account nope: %q %+v", account, limits)
	}
}

// fakeQOS answers sacctmgr and squeue for qosLimits.
func fakeQOS(limits, queue string, fail bool) func(time.Duration, string, ...string) (string, error) {
	return func(_ time.Duration, name string, _ ...string) (string, error) {
		switch {
		case name == "sacctmgr" && fail:
			return "sacctmgr: error: Problem talking to the database", errors.New("exit status 1")
		case name == "sacctmgr":
			return limits, nil
		case name == "squeue":
			return queue, nil
		}
		return "", nil
	}
}

func TestQOSLimits(t *testing.T) {
	queue := "alice|lab|R\nalice|lab|PD\nalice|other|CG\nbob|lab|R\nbob|lab|PD\ncarol|x|PD\n" +
		"garbage\n\n"
	// MaxJobsPU, MaxSubmitPU, MaxJobsPA, MaxSubmitPA, GrpJobs, GrpSubmit
	limits := qosLimits("normal", "alice", "lab", fakeQOS("2|5|3|4|10|20\n", queue, false))
	want := map[string][3]int{ // max, used, submit
		"MaxJobsPerUser of QOS normal":                     {2, 2, 0}, // R and CG
		"MaxSubmitJobsPerUser of QOS normal":               {5, 3, 1},
		"MaxJobsPerAccount of QOS normal":                  {3, 2, 0}, // alice's and bob's R in lab
		"MaxSubmitJobsPerAccount of QOS normal":            {4, 4, 1},
		"GrpJobs of QOS normal, shared by its users":       {10, 3, 0},
		"GrpSubmitJobs of QOS normal, shared by its users": {20, 6, 1},
	}
	if len(limits) != len(want) {
		t.Fatalf("%+v", limits)
	}
	for _, l := range limits {
		w, found := want[l.about]
		if !found || l.max != w[0] || l.used != w[1] || l.submit != (w[2] == 1) {
			t.Errorf("%s: %+v", l.about, l)
		}
	}
	// Only the limits that are set.
	if l := qosLimits("normal", "alice", "lab", fakeQOS("|5||||\n", "", false)); len(l) != 1 || l[0].max != 5 || l[0].used != 0 {
		t.Errorf("one limit: %+v", l)
	}
	// An answer of the wrong shape, an unknown QOS or a failing sacctmgr: none.
	for _, f := range []func(time.Duration, string, ...string) (string, error){
		fakeQOS("1|2|3\n", "", false), fakeQOS("", "", false), fakeQOS("", "", true),
	} {
		if l := qosLimits("normal", "alice", "lab", f); l != nil {
			t.Errorf("%+v", l)
		}
	}
}

func TestDefaultQOS(t *testing.T) {
	for out, want := range map[string]string{
		"|normal|normal,long\n":               "normal",
		"gpu|gpuqos|gpuqos\n|normal|normal\n": "normal", // the partition's association is skipped
		"||long\n":                            "long",   // no default, one allowed QOS
		"||long,short\n":                      "",       // no default, a choice: unknown
		"":                                    "",
	} {
		run := func(time.Duration, string, ...string) (string, error) { return out, nil }
		if got := defaultQOS("alice", "lab", run); got != want {
			t.Errorf("%q: got %q, want %q", out, got, want)
		}
	}
	failing := func(time.Duration, string, ...string) (string, error) { return "", errors.New("x") }
	if got := defaultQOS("alice", "", failing); got != "" {
		t.Error(got)
	}
}

func TestCheckJobLimitsEdges(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	assoc := func(limits string) string {
		return "ClusterName=c Account=lab UserName=" + me.Username + "(1) Partition= ID=4\n" +
			"    Lineage=/lab/0-x/ DefAssoc=Yes\n    " + limits + "\n"
	}
	run := func(enforce, assocOut string, assocErr error) func(time.Duration, string, ...string) (string, error) {
		return func(_ time.Duration, name string, args ...string) (string, error) {
			if name == "scontrol" && args[1] == "config" {
				return "AccountingStorageEnforce = " + enforce, nil
			}
			if name == "scontrol" {
				return assocOut, assocErr
			}
			return "", nil
		}
	}
	cases := []struct {
		name  string
		run   func(time.Duration, string, ...string) (string, error)
		tasks int
		want  []string
	}{
		{"at the submit limit", run("limits", assoc("MaxSubmitJobs=4(4)"), nil), 2,
			[]string{"FAIL  Slurm takes no more queued jobs from you", "until some of those finish", "!queueSize = 1"}},
		{"over the submit limit, as after lowering it", run("limits", assoc("MaxSubmitJobs=2(5)"), nil), 0,
			[]string{"FAIL  Slurm takes no more queued jobs"}},
		{"at the run limit", run("limits", assoc("MaxJobs=2(2)"), nil), 3,
			[]string{"INFO  none of your jobs start until some of those running finish", "!OK"}},
		{"exactly enough", run("limits", assoc("MaxSubmitJobs=10(7)"), nil), 3,
			[]string{"OK    Slurm takes 3 more queued jobs", "!FAIL"}},
		{"one too few", run("limits", assoc("MaxSubmitJobs=10(8)"), nil), 3,
			[]string{"FAIL  Slurm takes 2 more", "Set executor.queueSize = 2"}},
		{"no association", run("associations,limits,qos", "", nil), 3,
			[]string{"OK    no job-count limits apply to you"}},
		{"assoc_mgr unreadable", run("limits", "Invalid user", errors.New("exit status 1")), 3,
			[]string{"SKIP  could not read your association's limits"}},
		{"limits enforced among others", run("qos,limits,safe", assoc("MaxSubmitJobs=1(0)"), nil), 3,
			[]string{"FAIL  Slurm takes 1 more"}},
	}
	for _, c := range cases {
		var out strings.Builder
		checkJobLimits(Options{}, nil, nil, nil, c.tasks, c.run, func(status, msg string) {
			out.WriteString(status + strings.Repeat(" ", 6-len(status)) + msg + "\n")
		})
		for _, w := range c.want {
			if neg, found := strings.CutPrefix(w, "!"); found {
				if strings.Contains(out.String(), neg) {
					t.Errorf("%s: unwanted %q in:\n%s", c.name, neg, out.String())
				}
			} else if !strings.Contains(out.String(), w) {
				t.Errorf("%s: missing %q in:\n%s", c.name, w, out.String())
			}
		}
	}
}

func TestQueueSizeEdges(t *testing.T) {
	old, current := &version{23, 4, 3}, &version{25, 10, 0}
	for _, c := range []struct {
		config    map[string]string
		nf        *version
		want      int
		unlimited bool
	}{
		{nil, nil, DefaultQueueSize, false},
		{map[string]string{"executor.queueSize": "0"}, current, 0, true},             // no limit
		{map[string]string{"executor.queueSize": "0"}, nil, 0, true},                 // version unknown: as today's
		{map[string]string{"executor.queueSize": "0"}, old, DefaultQueueSize, false}, // nextflow-io/nextflow#4228
		{map[string]string{"executor.$slurm.queueSize": "0", "executor.queueSize": "5"}, current, 0, true},
		{map[string]string{"executor.$slurm.queueSize": "0", "executor.queueSize": "5"}, old, 5, false},
		{map[string]string{"executor.queueSize": "-5"}, current, DefaultQueueSize, false},
		{map[string]string{"executor.queueSize": "lots"}, current, DefaultQueueSize, false},
		{map[string]string{"executor.queueSize": "20", "executor.$slurm.queueSize": "7"}, current, 7, false},
		{map[string]string{"executor.queueSize": "20", "executor.$slurm.queueSize": "x"}, current, 20, false},
		{map[string]string{"executor.$local.queueSize": "3"}, current, DefaultQueueSize, false}, // another executor's
	} {
		if got, unlimited, _ := queueSize(c.config, c.nf); got != c.want || unlimited != c.unlimited {
			t.Errorf("%v on %v: got %d %v, want %d %v", c.config, c.nf, got, unlimited, c.want, c.unlimited)
		}
	}
}

func TestJobLimitsWithoutQueueLimit(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	assoc := "ClusterName=c Account=lab UserName=" + me.Username + "(1) Partition= ID=4\n" +
		"    Lineage=/lab/0-x/ DefAssoc=Yes\n    MaxSubmitJobs=10(0)\n"
	run := func(_ time.Duration, name string, args ...string) (string, error) {
		if name == "scontrol" && args[1] == "config" {
			return "AccountingStorageEnforce = limits", nil
		}
		if name == "scontrol" {
			return assoc, nil
		}
		return "", nil
	}
	config := map[string]string{"executor.queueSize": "0"}
	for _, c := range []struct {
		tasks int
		want  string
	}{
		{0, "WARN  Slurm takes 10 more queued jobs from you (MaxSubmitJobs of " + me.Username +
			" in account lab: 10, 0 in use), but Nextflow queues every ready task at once (executor.queueSize = 0, no limit)"},
		{40, "FAIL  Slurm takes 10 more queued jobs"},
		{4, "OK    Slurm takes 10 more queued jobs from you"},
	} {
		var out strings.Builder
		checkJobLimits(Options{}, config, &version{25, 10, 0}, nil, c.tasks, run, func(status, msg string) {
			out.WriteString(status + strings.Repeat(" ", 6-len(status)) + msg + "\n")
		})
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("%d tasks: missing %q in\n%s", c.tasks, c.want, out.String())
		}
	}
}

func TestConfigValueEdges(t *testing.T) {
	out := "Configuration data as of 2026-12-07T10:00:00\nAccountingStorageEnforce = associations,limits\n" +
		"AccountingStorageEnforceX = no\nSlurmctldHost[0]  = head\nEmpty =\n"
	for key, want := range map[string]string{
		"AccountingStorageEnforce": "associations,limits",
		"SlurmctldHost[0]":         "head",
		"Empty":                    "",
		"Missing":                  "",
	} {
		if got := configValue(out, key); got != want {
			t.Errorf("%s: got %q, want %q", key, got, want)
		}
	}
}

func TestCountTasksEdges(t *testing.T) {
	for trace, want := range map[string]int{
		"":          0,
		traceHeader: 0,
		// Each task once, whatever its retries.
		traceHeader + "A\tt\t1\t1\t-\t-\t-\t-\nA\tt\t2\t1\t-\t-\t-\t-\nB\tt\t1\t1\t-\t-\t-\t-\n": 2,
		// A line cut short is not a task.
		traceHeader + "A\tt\n": 0,
	} {
		if got := countTasks(trace); got != want {
			t.Errorf("%q: got %d, want %d", trace, got, want)
		}
	}
}

func TestWithRegistryEdges(t *testing.T) {
	for image, want := range map[string]string{
		"ubuntu":                         "quay.io/ubuntu", // no tag
		"biocontainers/x@sha256:abcd":    "quay.io/biocontainers/x@sha256:abcd",
		"docker.io/library/ubuntu:24.04": "docker.io/library/ubuntu:24.04",
		"localhost/tool:1":               "quay.io/localhost/tool:1", // as Nextflow: no "." or ":"
		"library://alpine:3":             "library://alpine:3",
		"file:///images/x.sif":           "file:///images/x.sif",
	} {
		if got := withRegistry(image, "quay.io"); got != want {
			t.Errorf("%s: got %s, want %s", image, got, want)
		}
	}
	if got := withRegistry("biocontainers/x:1", "registry.example.org:5000/mirror/"); got != "registry.example.org:5000/mirror/biocontainers/x:1" {
		t.Error(got)
	}
}

func TestAssetsHintEdges(t *testing.T) {
	msg := "input /data/nxf/assets/nf-core/x/assets/a.yml is not readable on this node"
	if got := assetsHint(msg, "/data/nxf/assets/"); !strings.Contains(got, "set NXF_ASSETS") {
		t.Errorf("trailing slash: %s", got)
	}
	// The other probe lines are left alone.
	for _, other := range []string{
		"the input list /tmp/x is not readable on this node",
		"3 more of the 9 inputs are not readable on this node",
	} {
		if got := assetsHint(other, "/data/nxf/assets"); got != other {
			t.Error(got)
		}
	}
}

func TestAssetsDir(t *testing.T) {
	t.Setenv("NXF_ASSETS", "/a")
	t.Setenv("NXF_HOME", "/h")
	if got := assetsDir(); got != "/a" {
		t.Error(got)
	}
	t.Setenv("NXF_ASSETS", "")
	if got := assetsDir(); got != "/h/assets" {
		t.Error(got)
	}
	t.Setenv("NXF_HOME", "")
	t.Setenv("HOME", "/home/u")
	if got := assetsDir(); got != "/home/u/.nextflow/assets" {
		t.Error(got)
	}
}

func TestPartitionLimits(t *testing.T) {
	var queried []string
	run := func(_ time.Duration, name string, args ...string) (string, error) {
		switch {
		case name == "scontrol" && args[len(args)-1] == "main":
			return "PartitionName=main AllowGroups=ALL AllowQos=ALL QoS=pq Nodes=n1", nil
		case name == "scontrol" && args[len(args)-1] == "short":
			return "PartitionName=short AllowQos=ALL QoS=N/A Nodes=n1", nil
		case name == "scontrol":
			return "", errors.New("exit status 1") // no such partition
		case name == "sacctmgr":
			return "|2||||\n", nil // MaxSubmitJobsPerUser=2
		case name == "squeue":
			queried = append(queried, strings.Join(args, " "))
			return "alice|lab|PD\nbob|lab|R\n", nil
		}
		return "", nil
	}
	l := partitionLimits("main", "alice", "lab", run)
	if len(l) != 1 || l[0].about != "MaxSubmitJobsPerUser of QOS pq of partition main" || l[0].max != 2 || l[0].used != 1 {
		t.Errorf("%+v", l)
	}
	// Counted by partition, whatever QOS the jobs asked for.
	if len(queried) != 1 || !strings.Contains(queried[0], "--partition=main") || strings.Contains(queried[0], "--qos") {
		t.Errorf("squeue %q", queried)
	}
	for _, p := range []string{"short", "gone"} {
		if l := partitionLimits(p, "alice", "lab", run); l != nil {
			t.Errorf("%s: %+v", p, l)
		}
	}
}
