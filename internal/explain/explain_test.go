package explain

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// The logs in testdata come from Nextflow 25.10.0 on the dev cluster.
func TestParseRealLogs(t *testing.T) {
	for file, name := range map[string]string{"oom": "OOM", "bad": "BAD", "slow": "SLOW"} {
		data, err := os.ReadFile("testdata/" + file + ".log")
		if err != nil {
			t.Fatal(err)
		}
		tasks, rejected := parseLog(string(data))
		if len(tasks) != 1 || tasks[0].name != name || len(rejected) != 0 {
			t.Errorf("%s: tasks=%v rejected=%v", file, tasks, rejected)
		}
	}
	data, _ := os.ReadFile("testdata/big.log")
	if tasks, rejected := parseLog(string(data)); len(tasks) != 0 || len(rejected) != 2 {
		t.Errorf("big: tasks=%v rejected=%v", tasks, rejected)
	}
}

func TestDiagnose(t *testing.T) {
	for _, c := range []struct{ state, exit, file, want string }{
		{"OUT_OF_MEMORY", "0:125", "137", "out of memory"},
		{"FAILED", "12:0", "", "SIGUSR2"},
		{"FAILED", "127:0", "127", "not found"},
		{"FAILED", "1:0", "", "No .exitcode"},
		{"FAILED", "1:0", "1", "No rule"},
		{"COMPLETED", "0:0", "0", ""},
		{"RUNNING", "0:0", "", ""},
	} {
		got := diagnose(job{state: c.state, exit: c.exit}, c.file)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

func TestExplainMissingAccountingIsAnError(t *testing.T) {
	empty := func(time.Duration, string, ...string) (string, error) { return "", nil }
	if ok, err := Run("testdata/oom.log", empty, io.Discard); ok || err == nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
}

func TestParsePullFailures(t *testing.T) {
	data, err := os.ReadFile("testdata/pull.log")
	if err != nil {
		t.Fatal(err)
	}
	got := parsePullFailures(string(data))
	if len(got) != 1 || !strings.Contains(got["docker://quay.io/biocontainers/does-not-exist:0.0"], "unauthorized") {
		t.Errorf("got %v", got)
	}
}

func TestPullTimeoutBug(t *testing.T) {
	var out strings.Builder
	ok, err := Run("testdata/pulltimeout.log", nil, &out)
	if ok || err != nil || !strings.Contains(out.String(), "#6517") {
		t.Errorf("ok=%v err=%v out=%q", ok, err, out.String())
	}
}
