package preflight

import (
	"os"
	"os/user"
	"strings"
	"testing"
	"time"
)

func TestAssocLimits(t *testing.T) {
	// From the test cluster: account lab has GrpJobs=1, alice's association none.
	data, err := os.ReadFile("testdata/assoc_mgr.txt")
	if err != nil {
		t.Fatal(err)
	}
	limits, account := assocLimits(parseAssocMgr(string(data)), "alice", "")
	if account != "lab" || len(limits) != 1 || limits[0].submit || limits[0].max != 1 ||
		!strings.Contains(limits[0].about, "account lab, shared") {
		t.Errorf("%q %+v", account, limits)
	}
	if limits, _ := assocLimits(parseAssocMgr(string(data)), "bob", ""); limits != nil {
		t.Errorf("no association: %+v", limits)
	}
	for in, want := range map[string][3]int{"5(2)": {5, 2, 1}, "N(0)": {0, 0, 0}, "": {0, 0, 0}, "3": {3, 0, 1}} {
		l, u, ok := limitValue(in)
		if l != want[0] || u != want[1] || ok != (want[2] == 1) {
			t.Errorf("%q: %d %d %v", in, l, u, ok)
		}
	}
}

func TestCheckJobLimits(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	assoc := "ClusterName=c Account=lab UserName=" + me.Username + "(1) Partition= Priority=0 ID=4\n" +
		"    ParentAccount= Lineage=/lab/0-x/ DefAssoc=Yes\n" +
		"    GrpJobs=N(0) GrpJobsAccrue=N(0)\n    GrpSubmitJobs=N(0) GrpWall=N(0.00)\n" +
		"    MaxJobs=3(1) MaxJobsAccrue= MaxSubmitJobs=10(4) MaxWallPJ=\n"
	runner := func(enforce string) func(time.Duration, string, ...string) (string, error) {
		return func(_ time.Duration, name string, args ...string) (string, error) {
			switch name + " " + args[0] {
			case "scontrol show":
				if args[1] == "config" {
					return "AccountingStorageEnforce = " + enforce, nil
				}
				return assoc, nil
			case "sacctmgr --noheader":
				return "", nil
			}
			return "", nil
		}
	}
	cases := []struct {
		enforce string
		config  map[string]string
		tasks   int
		want    []string
	}{
		{"associations,limits", nil, 0, []string{"WARN  Slurm takes 6 more queued jobs", "Set executor.queueSize = 6", "INFO  at most 2 more"}},
		{"associations,limits", map[string]string{"executor.queueSize": "50"}, 20, []string{"FAIL  ", "queues up to 20 at once (executor.queueSize = 50; the pipeline has 20 tasks"}},
		{"associations,limits", nil, 5, []string{"OK    Slurm takes 6 more", "INFO  at most 2 more"}},
		{"associations,limits", map[string]string{"executor.$slurm.queueSize": "2"}, 0, []string{"OK    ", "executor.$slurm.queueSize = 2", "!INFO"}},
		{"none", nil, 0, []string{"OK    Slurm does not enforce"}},
	}
	for _, c := range cases {
		var out strings.Builder
		checkJobLimits(Options{}, c.config, nil, nil, c.tasks, runner(c.enforce), func(status, msg string) {
			out.WriteString(status + strings.Repeat(" ", 6-len(status)) + msg + "\n")
		})
		for _, w := range c.want {
			if neg, found := strings.CutPrefix(w, "!"); found {
				if strings.Contains(out.String(), neg) {
					t.Errorf("unwanted %q in:\n%s", neg, out.String())
				}
			} else if !strings.Contains(out.String(), w) {
				t.Errorf("missing %q in:\n%s", w, out.String())
			}
		}
	}
}
