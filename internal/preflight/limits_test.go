package preflight

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseLimits(t *testing.T) {
	got := parseLimits(`[cpus:4, memory:'15 GB', time:"1d 12h"]`)
	if got["cpus"] != "4" || got["memory"] != "15 GB" || got["time"] != "1d 12h" || len(got) != 3 {
		t.Errorf("%q", got)
	}
}

func TestCheckLimits(t *testing.T) {
	// The largest node in the fake has 16 CPUs and 125 GB; the longest limit is a day.
	for _, c := range []struct {
		limits string
		want   []string
	}{
		{"", []string{"WARN process.resourceLimits is not set", "(16 CPUs, 125.0 GB, time limit 1-00:00:00 in partitions main, big)",
			"Set: process.resourceLimits = [cpus: 16, memory: '125 GB', time: '1d']"}},
		{"[cpus:16, memory:'120 GB', time:'1d']", []string{"OK process.resourceLimits fit partitions main, big"}},
		{"[cpus:64, memory:'512 GB', time:'7d']", []string{"WARN process.resourceLimits allow more than partitions main, big offers",
			"64 CPUs, the largest node has 16", "512 GB of memory, the largest node has 125.0 GB", "time 7d, the longest limit is 1-00:00:00",
			"refused, not capped"}},
		{"[cpus:4, memory:'15 GB', time:'1h']", []string{"INFO process.resourceLimits are well below", "4 CPUs, the largest node has 16",
			"15 GB of memory", "time 1h, the longest limit is 1-00:00:00"}},
	} {
		var r reports
		config := map[string]string{}
		if c.limits != "" {
			config["process.resourceLimits"] = c.limits
		}
		checkLimits(config, []string{"main", "big"}, (&fakeSlurm{}).run, r.add)
		for _, want := range c.want {
			if !strings.Contains(r.text(), want) {
				t.Errorf("%s: missing %q in\n%s", c.limits, want, r.text())
			}
		}
	}
}

func TestCheckLimitsWithoutTimeLimit(t *testing.T) {
	var r reports
	f := &fakeSlurm{sizes: "8+|32000|infinite\n4|16000|1:00:00\n"}
	checkLimits(map[string]string{"process.resourceLimits": "[cpus:8, memory:'31 GB', time:'100d']"}, []string{"main"}, f.run, r.add)
	if !strings.Contains(r.text(), "OK process.resourceLimits fit partition main") {
		t.Errorf("an unlimited partition takes any time:\n%s", r.text())
	}
	r = reports{}
	checkLimits(map[string]string{}, []string{"main"}, f.run, r.add)
	if !strings.Contains(r.text(), "no time limit in partition main) is refused instead of capped. Set: process.resourceLimits = [cpus: 8, memory: '31 GB']") {
		t.Errorf("%s", r.text())
	}
	r = reports{}
	checkLimits(map[string]string{}, []string{"main"}, (&fakeSlurm{sizes: "garbage"}).run, r.add)
	if !strings.Contains(r.text(), "WARN could not read node sizes") {
		t.Errorf("%s", r.text())
	}
}

func TestCheckProfile(t *testing.T) {
	var r reports
	checkProfile(map[string]string{"params.config_profile_name": "Full test profile"}, r.add)
	checkProfile(map[string]string{"params.config_profile_name": "Lab cluster"}, r.add)
	checkProfile(map[string]string{}, r.add)
	if got := r.text(); strings.Count(got, "WARN") != 1 || !strings.Contains(got, "'Full test profile'") {
		t.Errorf("%s", got)
	}
}

func TestStagedInputs(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	task := filepath.Join(work, "ab", "cdef")
	if err := os.MkdirAll(task, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"a.fq":     "/data/a.fq",
		"b.fq":     "../../../data/b.fq", // relative, as stageInMode 'rellink' writes
		"same.fq":  "/data/a.fq",
		"upstream": filepath.Join(work, "12", "3456", "out.bam"), // another task's output
	} {
		if err := os.Symlink(target, filepath.Join(task, name)); err != nil {
			t.Fatal(err)
		}
	}
	got := stagedInputs(work)
	if want := []string{"/data/a.fq", filepath.Join(root, "data", "b.fq")}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	var r reports
	dir := root
	if path := writeInputs(dir, r.add); path != filepath.Join(dir, "inputs.txt") || !strings.Contains(r.text(), "staged 2 local input file(s)") {
		t.Errorf("%s %s", path, r.text())
	}
	if path := writeInputs(t.TempDir(), r.add); path != "" {
		t.Errorf("no inputs, no list: %s", path)
	}
}

func TestRunPassesInputsToTheProbe(t *testing.T) {
	data := t.TempDir()
	input := filepath.Join(data, "a.fq")
	f := &fakeSlurm{probe: "OK|fine\n", trace: traceHeader, staged: map[string]string{"a.fq": input}}
	var list string
	f.probeFn = func(args []string) (string, error) {
		for i, a := range args {
			if strings.HasSuffix(a, "probe.sh") && len(args) > i+4 {
				text, err := os.ReadFile(args[i+4])
				list = string(text)
				if err != nil {
					t.Error(err)
				}
			}
		}
		return "1", nil
	}
	run := func(timeout time.Duration, name string, args ...string) (string, error) {
		switch {
		case name == "env" && slices.Contains(args, "config"):
			return "process.executor = 'slurm'\nparams.config_profile_name = 'Test profile'\nprocess.resourceLimits = [cpus:4, memory:'15 GB', time:'1h']", nil
		case name == "env" && slices.Contains(args, "inspect"):
			return `{"processes":[]}`, nil
		}
		return f.run(timeout, name, args...)
	}
	var out strings.Builder
	_, err := Run(Options{Work: t.TempDir(), Partitions: "main", Pipeline: "main.nf", Profile: "test"}, run, &out)
	if err != nil {
		t.Fatal(err)
	}
	if list != input+"\n" {
		t.Errorf("probe got %q", list)
	}
	for _, want := range []string{"WARN  a test profile is active", "resource limits\n", "INFO  process.resourceLimits are well below"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
}
