package preflight

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoadError(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"nextflow config: exit status 1: ERROR ~ Unable to parse config file: '/x/nextflow.config'\n\n  2: Unexpected character: '‘' @ line 2, column 15.", "nextflow.config' Unexpected character: '‘' @ line 2, column 15"},
		{"nextflow config: exit status 1: Unknown configuration profile: 'nope'\n", "Unknown configuration profile: 'nope'"},
		{"nextflow inspect: exit status 1: A process named 'T' is already defined or included in script: main.nf", "already defined"},
		{"nextflow config: exit status 127: env: 'nextflow': No such file or directory", ""},
		{"nextflow config: signal: killed: ", ""},
	} {
		got, ok := loadError(errors.New(c.out))
		if ok != (c.want != "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: got %q %v", c.out, got, ok)
		}
	}
}

func TestStartErrorDropsNextflowsBanner(t *testing.T) {
	out := "N E X T F L O W  ~  version 25.10.0\nLaunching `main.nf` [x] DSL2 - revision: 1\nWARN: Access to undefined parameter `input`\nDuplicate sample names\n"
	got := startError(out, errors.New("exit status 1"))
	if !strings.Contains(got, "Duplicate sample names") || strings.Contains(got, "Launching") || strings.Contains(got, "N E X T") {
		t.Errorf("got %q", got)
	}
}

func TestCheckUnits(t *testing.T) {
	var lines []string
	checkUnits(map[string]string{
		"process.'withLabel:low'.time": "4", "process.memory": "8", "process.time": "2h",
		"process.cpus": "4", "process.maxRetries": "2", "params.time": "5",
	}, func(status, msg string) { lines = append(lines, status+" "+msg) })
	if len(lines) != 2 || !strings.Contains(lines[0], "milliseconds") || !strings.Contains(lines[1], "bytes") {
		t.Errorf("got %q", lines)
	}
}

func TestExtraConfigsReachNextflow(t *testing.T) {
	var calls [][]string
	run := func(_ time.Duration, _ string, args ...string) (string, error) {
		calls = append(calls, args)
		return "{}", nil
	}
	o := Options{Pipeline: "main.nf", Configs: []string{"a.config", "b.config"}}
	if _, err := inspectPipeline(o, t.TempDir(), run); err != nil {
		t.Fatal(err)
	}
	if _, err := runDryRun(o, t.TempDir(), run); err == nil {
		t.Fatal("the fake wrote no trace")
	}
	if len(calls) != 3 {
		t.Fatalf("calls: %q", calls)
	}
	for i, call := range calls {
		a, b := slices.Index(call, "a.config"), slices.Index(call, "b.config")
		if a < 0 || b < a {
			t.Errorf("call %d: %q", i, call)
		}
	}
	// The dry run's own configuration must override the user's.
	dry := calls[2]
	if own := slices.IndexFunc(dry, func(s string) bool { return strings.HasSuffix(s, "dryrun.config") }); own < slices.Index(dry, "b.config") {
		t.Errorf("dry run order: %q", dry)
	}
}
