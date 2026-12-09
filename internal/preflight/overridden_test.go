package preflight

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckOverridden(t *testing.T) {
	t.Chdir(t.TempDir())
	mine := filepath.Join(t.TempDir(), "mine.config")
	err := os.WriteFile(mine, []byte(`process {
  withLabel: process_low { memory = '600 MB'; time = 1.h; cpus = 2 }
  withName: 'SORT' { memory = '1 GB' }
  withLabel: other { memory = { 2.GB * task.attempt } }
  withName: 'BWA' { container = 'quay.io/mine/bwa:1'; clusterOptions = '--account=lab' }
}`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// As `nextflow config -flat` and the dry run's trace gave them.
	config := map[string]string{
		"process.'withLabel:process_low'.memory": "600 MB",
		"process.'withLabel:process_low'.time":   "1h",
		"process.'withLabel:process_low'.cpus":   "2",
		"process.'withName:SORT'.memory":         "1 GB",
		"process.'withLabel:other'.memory":       "{ 2.GB * task.attempt }",
		"process.'withName:BWA'.container":       "quay.io/mine/bwa:1",
		"process.'withName:BWA'.clusterOptions":  "--account=lab",
		// Not in the user's files: the pipeline's business.
		"process.'withLabel:theirs'.memory": "9 GB",
	}
	trace := "process\ttag\tattempt\tcpus\tmemory\ttime\tqueue\tcontainer\n" +
		"WF:ALIGN\tnfd|stub;process_low,theirs|\t1\t2\t300 MB\t10m\t-\t-\n" +
		"WF:SORT\tnfd|stub;process_low,other|\t1\t2\t1 GB\t1h\t-\t-\n" +
		"WF:BWA\tnfd|stub;bwa|\t1\t2\t1 GB\t1h\t-\tquay.io/pipeline/bwa:0.7\n"
	requests, _, _, err := parseTrace(trace)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	checkOverridden(Options{Configs: []string{mine}}, config, dryRun{requests: requests, labels: traceLabels(trace)},
		func(level, msg string) { got = append(got, level+" "+msg) })
	want := []string{
		"WARN withLabel: process_low sets memory = 600 MB, but WF:ALIGN gets 300 MB",
		"WARN withLabel: process_low sets time = 0-01:00:00, but WF:ALIGN gets 0-00:10:00",
	}
	want = append(want,
		"WARN withName: BWA sets container = quay.io/mine/bwa:1, but WF:BWA gets quay.io/pipeline/bwa:0.7",
		"WARN withName: BWA sets clusterOptions = --account=lab, but WF:BWA gets none")
	if len(got) != 5 || !strings.HasPrefix(got[4], "FIX ") {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if !slices.Contains(got, want[i]) {
			t.Errorf("missing %q in %q", want[i], got)
		}
	}
}
