package preflight

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const traceHeader = "process\ttag\tattempt\tcpus\tmemory\ttime\tqueue\n"

func TestParseTrace(t *testing.T) {
	trace := traceHeader +
		"NFCORE_X:A\tnfd|stub|\t1\t16\t100 GB\t2h\t-\n" +
		"NFCORE_X:A\tnfd|stub|\t1\t16\t100 GB\t2h\t-\n" + // another task
		"NFCORE_X:B\tnfd|nostub|--qos=tiny --account lab\t1\t1\t-\t2d 1h\tshort\n" +
		"NFCORE_X:A\tnfd|stub|\t2\t16\t200 GB\t4h\t-\n" + // its retry
		"NFCORE_X:A\tnfd|stub|\t2\t16\t200 GB\t4h\t-\n" +
		"C\tnfd|stub|\t1\t2\t1.5 GB\t30m 10s\t-\n"
	requests, noStub, err := parseTrace(trace)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]request{
		"NFCORE_X:A": {{cpus: 16, memMB: 102400, time: "0-02:00:00"}, {cpus: 16, memMB: 204800, time: "0-04:00:00"}},
		"NFCORE_X:B": {{cpus: 1, time: "2-01:00:00", queue: "short", clusterOptions: "--qos=tiny --account lab"}},
		"C":          {{cpus: 2, memMB: 1536, time: "0-00:30:10"}},
	}
	for name, r := range want {
		if !slices.Equal(requests[name], r) {
			t.Errorf("%s: got %+v, want %+v", name, requests[name], r)
		}
	}
	if !slices.Equal(noStub, []string{"NFCORE_X:B"}) {
		t.Errorf("noStub %v", noStub)
	}
	for _, bad := range []string{traceHeader + "A\tnfd|stub|\tX\n", traceHeader + "A\tt\t1\t1\t3 parsecs\t-\t-\n", traceHeader + "A\tt\t1\t1\t-\t3 fortnights\t-\n", traceHeader + "A\tt\tx\t1\t-\t-\t-\n"} {
		if _, _, err := parseTrace(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if r, _, err := parseTrace(""); err != nil || len(r) != 0 {
		t.Errorf("empty trace: %v %v", r, err)
	}
}

func TestNextflowUnits(t *testing.T) {
	for in, want := range map[string]int64{"-": 0, "512 MB": 512, "1 GB": 1024, "1.5 TB": 1572864, "100 KB": 0} {
		if got, ok := nextflowMemoryMB(in); !ok || got != want {
			t.Errorf("%s: %d %v", in, got, ok)
		}
	}
	for in, want := range map[string]string{"-": "", "1d 2h 3m 4s": "1-02:03:04", "90m": "0-01:30:00", "1.5h": "0-01:30:00", "500ms": "0-00:00:01"} {
		if got, ok := nextflowDuration(in); !ok || got != want {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
}

func TestSbatchArgs(t *testing.T) {
	r := request{cpus: 4, memMB: 8192, time: "0-01:00:00", clusterOptions: "--qos=x"}
	if got := strings.Join(r.sbatchArgs(false, "main"), " "); got != "--partition=main --cpus-per-task=4 --mem=8192M --time=0-01:00:00 --qos=x" {
		t.Error(got)
	}
	if got := strings.Join(r.sbatchArgs(true, ""), " "); got != "--cpus-per-task=4 --mem-per-cpu=2048M --time=0-01:00:00 --qos=x" {
		t.Error(got)
	}
	for options, want := range map[string]string{"-p big": "big", "--partition big": "big", "--partition=big": "big", "-pbig": "big", "--qos=x": "main"} {
		r := request{cpus: 1, clusterOptions: options}
		if got := r.partition("main"); got != want {
			t.Errorf("%s: %s", options, got)
		}
		if hasPartition(options) == (want == "main") {
			t.Errorf("hasPartition(%q)", options)
		}
	}
	if got := (request{cpus: 1, queue: "q"}).partition("main"); got != "q" {
		t.Error(got)
	}
}

func TestCheckRequests(t *testing.T) {
	d := dryRun{
		requests: map[string][]request{
			"SMALL":   {{cpus: 1, memMB: 1024, time: "0-00:30:00"}},
			"SMALL2":  {{cpus: 1, memMB: 1024, time: "0-00:30:00"}},
			"HUGE":    {{cpus: 64, memMB: 900 * 1024}},
			"LONG":    {{cpus: 1, time: "2-00:00:00", queue: "big"}},
			"OPTIONS": {{cpus: 1, clusterOptions: "--qos=nope"}},
			"GROWS":   {{cpus: 1, memMB: 1024, time: "0-00:30:00"}, {cpus: 1, memMB: 921600, time: "0-00:30:00"}},
		},
		noStub:    []string{"OPTIONS"},
		unreached: []string{"NEVER"},
	}
	f := &fakeSlurm{testFn: func(args []string) (string, error) {
		line := strings.Join(args, " ")
		switch {
		case strings.Contains(line, "--mem=921600M"):
			return "sbatch: error: Memory specification can not be satisfied", errors.New("exit status 1")
		case strings.Contains(line, "--qos=nope"):
			return "sbatch: error: Invalid qos specification", errors.New("exit status 1")
		}
		return "Job would start", nil
	}}
	var r reports
	used := checkRequests(d, map[string]string{"process.executor": "slurm"}, []string{"--account=lab"}, f.run, r.add)
	text := r.text()
	for _, want := range []string{
		"FAIL Slurm refuses GROWS on retry 1 (1 CPU, 900 GB, 0-00:30:00): sbatch: error: Memory specification",
		"FAIL Slurm refuses HUGE (64 CPU, 900 GB): sbatch: error: Memory specification",
		"FAIL Slurm refuses OPTIONS (1 CPU, default memory, options --qos=nope)",
		"FAIL LONG: time 2-00:00:00 exceeds the partition limit 1:00:00",
		"OK Slurm accepts every request of 2 of 6 processes",
		"INFO OPTIONS has no stub, so it was not run",
		"SKIP 1 processes created no task in the dry run, so their requests were not checked: NEVER",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	// SMALL and SMALL2 ask for the same thing: one sbatch call answers both.
	tests := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "sbatch --test-only") {
			tests++
			if !strings.Contains(c, "--account=lab") {
				t.Errorf("account missing: %s", c)
			}
		}
	}
	if tests != 5 {
		t.Errorf("%d sbatch tests:\n%s", tests, strings.Join(f.calls, "\n"))
	}
	if !slices.Equal(used, []string{"big", "main"}) {
		t.Errorf("partitions %v", used)
	}
}

func TestCheckRequestsWithoutSlurm(t *testing.T) {
	var r reports
	if used := checkRequests(dryRun{startErr: "No such file: samples.csv"}, nil, nil, nil, r.add); used != nil ||
		!strings.Contains(r.text(), "FAIL the pipeline did not start in a dry run: No such file: samples.csv") {
		t.Error(r.text())
	}
	r = nil
	checkRequests(dryRun{}, map[string]string{"process.executor": "local"}, nil, nil, r.add)
	if !strings.Contains(r.text(), `WARN process.executor is "local"`) {
		t.Error(r.text())
	}
}

func TestDryRunConfigIsFilledIn(t *testing.T) {
	config := dryRunReplacer("/t/trace.tsv", 3).Replace(dryRunConfig)
	for _, placeholder := range []string{"TRACE_FILE", "ATTEMPTS"} {
		if strings.Contains(config, placeholder) {
			t.Errorf("%s left in:\n%s", placeholder, config)
		}
	}
	if !strings.Contains(config, "task.attempt < 3") || !strings.Contains(config, "file = '/t/trace.tsv'") {
		t.Error(config)
	}
	if dryRunReplacer("x", 0).Replace("ATTEMPTS") != "1" {
		t.Error("attempts below 1")
	}
}

func TestRunDryRun(t *testing.T) {
	f := &fakeSlurm{
		trace:  traceHeader + "A\tnfd|stub|\t1\t2\t1 GB\t1h\t-\n",
		dryLog: "x - Creating process 'A': maxForks=0\nx - Creating process 'B': maxForks=0\nx - Creating process 'A': again\n",
	}
	o := Options{Pipeline: "main.nf", Profile: "test", ParamsFile: "p.yml", DryRunTimeout: time.Minute}
	d, err := runDryRun(o, t.TempDir(), f.run)
	if err != nil || d.requests["A"][0].cpus != 2 || !slices.Equal(d.unreached, []string{"B"}) {
		t.Fatalf("%+v %v", d, err)
	}
	call := f.calls[0]
	for _, want := range []string{"NXF_CACHE_DIR=", "nextflow -log", "run main.nf -stub-run", "-profile test", "-params-file p.yml", "--outdir"} {
		if !strings.Contains(call, want) {
			t.Errorf("missing %q in %s", want, call)
		}
	}

	// The pipeline fails before any task: its error is the finding.
	f = &fakeSlurm{dryOut: "N E X T F L O W\nERROR ~ No such file: samples.csv\n\n -- Check '.nextflow.log'"}
	if d, err := runDryRun(o, t.TempDir(), f.run); err != nil || d.startErr != "No such file: samples.csv" {
		t.Errorf("%+v %v", d, err)
	}
	// It fails after some tasks: what they asked for is still checked.
	f = &fakeSlurm{trace: traceHeader + "A\tnfd|stub|\t1\t2\t1 GB\t1h\t-\n", dryOut: "ERROR ~ Invalid method invocation", fail: true}
	if d, err := runDryRun(o, t.TempDir(), f.run); err != nil || d.stopErr != "Invalid method invocation" || len(d.requests) != 1 {
		t.Errorf("%+v %v", d, err)
	}
	// Nextflow writes the trace header before the pipeline fails to start.
	f = &fakeSlurm{trace: traceHeader, dryOut: "ERROR ~ No such file: x.csv", fail: true}
	if d, err := runDryRun(o, t.TempDir(), f.run); err != nil || d.startErr != "No such file: x.csv" {
		t.Errorf("%+v %v", d, err)
	}
	var r reports
	checkRequests(dryRun{stopErr: "boom", requests: map[string][]request{}}, map[string]string{"process.executor": "slurm"}, nil, (&fakeSlurm{}).run, r.add)
	if !strings.Contains(r.text(), "FAIL the pipeline stopped during the dry run: boom") {
		t.Error(r.text())
	}
	f = &fakeSlurm{dryOut: "something\nelse\nbroke"}
	if d, _ := runDryRun(o, t.TempDir(), f.run); d.startErr != "something else broke" {
		t.Errorf("%q", d.startErr)
	}
}
