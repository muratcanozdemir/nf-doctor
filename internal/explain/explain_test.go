package explain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// The logs in testdata come from Nextflow 25.10.0 on the dev cluster.
func TestParseRealLogs(t *testing.T) {
	for file, name := range map[string]string{"oom": "OOM", "bad": "BAD", "slow": "SLOW"} {
		log := parseLog(read(t, "testdata/"+file+".log"))
		if len(log.submitted) != 1 || log.submitted[0].name != name || len(log.rejected) != 0 {
			t.Errorf("%s: %+v", file, log)
		}
	}
	if log := parseLog(read(t, "testdata/big.log")); len(log.submitted) != 0 || len(log.rejected) != 2 {
		t.Errorf("big: %+v", log)
	}
	pull := parseLog(read(t, "testdata/pull.log")).pullFailed
	if len(pull) != 1 || !strings.Contains(pull["docker://quay.io/biocontainers/does-not-exist:0.0"], "unauthorized") {
		t.Errorf("pull: %v", pull)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDiagnose(t *testing.T) {
	seen := evidence{dirVisible: true}
	with := func(exitFile, stderr string) evidence { return evidence{true, exitFile, stderr} }
	for _, c := range []struct {
		state, exit string
		evidence    evidence
		want        outcome
		cause       string
	}{
		{"PENDING", "0:0", seen, unfinished, ""},
		{"RUNNING", "0:0", seen, unfinished, ""},
		{"COMPLETING", "0:0", seen, unfinished, ""},
		{"SUSPENDED", "0:0", seen, unfinished, ""},
		{"COMPLETED", "0:0", with("0", ""), succeeded, ""},
		{"COMPLETED", "0:0", evidence{}, succeeded, ""},
		{"COMPLETED", "0:0", with("3", ""), failed, "reports success"},
		{"OUT_OF_MEMORY", "0:125", with("137", ""), failed, "out of memory"},
		{"TIMEOUT", "0:0", with("143", ""), failed, "time limit"},
		{"NODE_FAIL", "0:0", with("143", ""), failed, "node failed"},
		{"NODE_FAIL", "0:0", seen, failed, "node failed"},
		{"BOOT_FAIL", "0:0", seen, failed, "did not boot"},
		{"PREEMPTED", "0:0", seen, failed, "Preempted"},
		{"DEADLINE", "0:0", seen, failed, "deadline"},
		{"CANCELLED", "0:0", with("143", ""), failed, "cancelled"},
		{"FAILED", "12:0", with("140", ""), failed, "SIGUSR2"},
		{"FAILED", "1:0", with("1", "write error: No space left on device"), failed, "filled up"},
		{"FAILED", "1:0", with("1", "cp: Disk quota exceeded"), failed, "quota"},
		{"FAILED", "127:0", with("127", ""), failed, "not found"},
		{"FAILED", "126:0", with("126", ""), failed, "could not be executed"},
		{"FAILED", "1:0", evidence{}, failed, "not visible"},
		{"FAILED", "0:9", seen, failed, "signal 9"},
		{"FAILED", "1:0", seen, failed, "No .exitcode"},
		{"FAILED", "1:0", with("0", ""), failed, "failed afterwards"},
		{"FAILED", "2:0", with("2", ""), failed, "script exited 2"},
		{"SOMETHING_NEW", "1:0", with("1", ""), failed, "script exited 1"},
	} {
		got, cause := diagnose(job{state: c.state, exit: c.exit}, c.evidence)
		if got != c.want || !strings.Contains(cause, c.cause) || (c.cause == "") != (cause == "") {
			t.Errorf("%s %s %+v: got %v %q", c.state, c.exit, c.evidence, got, cause)
		}
	}
}

// fixture builds a log and work directories, and fakes sacct's answer.
type fixture struct {
	t         *testing.T
	root      string
	log, rows strings.Builder
}

func newFixture(t *testing.T) *fixture { return &fixture{t: t, root: t.TempDir()} }

func (f *fixture) dir(name, exitFile string) string {
	dir := filepath.Join(f.root, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		f.t.Fatal(err)
	}
	if exitFile != "" {
		if err := os.WriteFile(filepath.Join(dir, ".exitcode"), []byte(exitFile), 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	return dir
}

func (f *fixture) line(format string, args ...any) {
	fmt.Fprintf(&f.log, "Dec-06 00:00:00.000 [x] DEBUG y - "+format+"\n", args...)
}

func (f *fixture) submit(name, id, dir string) {
	f.line("[SLURM] submitted process %s > jobId: %s; workDir: %s", name, id, dir)
}

func (f *fixture) row(id, state, exit, dir string) {
	fmt.Fprintf(&f.rows, "%s|%s|%s|1G|01:00:00|00:00:01|n1|%s\n", id, state, exit, dir)
}

func (f *fixture) run() (bool, string, error) {
	path := filepath.Join(f.root, "nextflow.log")
	if err := os.WriteFile(path, []byte(f.log.String()), 0o600); err != nil {
		f.t.Fatal(err)
	}
	var out strings.Builder
	ok, err := Run(path, command.Runner(func(time.Duration, string, ...string) (string, error) {
		return f.rows.String(), nil
	}), &out)
	return ok, out.String(), err
}

func (f *fixture) expect(wantOK, wantErr bool, contains ...string) string {
	f.t.Helper()
	ok, out, err := f.run()
	text := out
	if err != nil {
		text += err.Error()
	}
	if ok != wantOK || (err != nil) != wantErr {
		f.t.Errorf("ok=%v err=%v\n%s", ok, err, out)
	}
	for _, want := range contains {
		if !strings.Contains(text, want) {
			f.t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	return out
}

func TestArrayElementFailureIsFound(t *testing.T) {
	f := newFixture(t)
	parent, first, second := f.dir("array", "0"), f.dir("a", "3"), f.dir("b", "0")
	f.submit("MANY (1)", "8", parent)
	f.line("Task completed > TaskHandler[jobId: 8_0; id: 2; name: MANY (2); status: COMPLETED; exit: 3; error: -; workDir: %s started: 1; exited: x; ]", first)
	f.line("Task completed > TaskHandler[jobId: 8_1; id: 1; name: MANY (1); status: COMPLETED; exit: 0; error: -; workDir: %s started: 1; exited: x; ]", second)
	f.row("8_0", "FAILED", "3:0", parent)
	f.row("8_1", "COMPLETED", "0:0", parent)
	out := f.expect(false, false, "MANY (2) (job 8_0)", "exited 3", first)
	if strings.Contains(out, "job 8_1") {
		t.Errorf("successful element reported:\n%s", out)
	}
}

func TestArrayElementWithoutCompletionLine(t *testing.T) {
	f := newFixture(t)
	parent := f.dir("array", "0")
	f.submit("MANY (1)", "8", parent)
	f.row("8_0", "OUT_OF_MEMORY", "0:125", parent)
	f.expect(false, false, "array element 8_0", "work dir: unknown")
}

func TestPendingArray(t *testing.T) {
	f := newFixture(t)
	parent := f.dir("array", "")
	f.submit("MANY (1)", "8", parent)
	f.row("8_[0-1]", "PENDING", "0:0", parent)
	f.expect(true, true, "still pending or running")
}

func TestStillRunningIsNotSuccess(t *testing.T) {
	f := newFixture(t)
	dir := f.dir("w", "")
	f.submit("A", "1", dir)
	f.row("1", "RUNNING", "0:0", dir)
	_, _, err := f.run()
	if !errors.Is(err, ErrIncomplete) {
		t.Errorf("err=%v", err)
	}
}

func TestFailureBeatsRunning(t *testing.T) {
	f := newFixture(t)
	a, b := f.dir("a", "1"), f.dir("b", "")
	f.submit("A", "1", a)
	f.submit("B", "2", b)
	f.row("1", "FAILED", "1:0", a)
	f.row("2", "RUNNING", "0:0", b)
	f.expect(false, false, "script exited 1", "still pending or running")
}

func TestRecoveredByRetry(t *testing.T) {
	f := newFixture(t)
	a, b := f.dir("a", "1"), f.dir("b", "0")
	f.submit("FLAKY", "2", a)
	f.line("[11/24bac6] Re-submitted process > FLAKY")
	f.submit("FLAKY", "3", b)
	f.row("2", "FAILED", "1:0", a)
	f.row("3", "COMPLETED", "0:0", b)
	f.expect(true, false, "failed, then succeeded on retry")
}

func TestRetryThatKeepsFailing(t *testing.T) {
	f := newFixture(t)
	a, b := f.dir("a", "1"), f.dir("b", "1")
	f.submit("FLAKY", "2", a)
	f.line("[11/24bac6] Re-submitted process > FLAKY")
	f.submit("FLAKY", "3", b)
	f.row("2", "FAILED", "1:0", a)
	f.row("3", "FAILED", "1:0", b)
	f.expect(false, false, "job 2", "job 3")
}

func TestReusedJobIDIsNotBelieved(t *testing.T) {
	f := newFixture(t)
	f.submit("A", "1", f.dir("mine", ""))
	f.row("1", "FAILED", "1:0", "/somewhere/else")
	f.expect(true, true, "belong to another run")
}

func TestMissingAccounting(t *testing.T) {
	f := newFixture(t)
	f.submit("A", "1", f.dir("w", ""))
	f.expect(true, true, "no record of 1 of 1")
}

func TestRemovedWorkDirectory(t *testing.T) {
	f := newFixture(t)
	f.submit("A", "1", "/no/such/dir")
	f.row("1", "FAILED", "1:0", "/no/such/dir")
	f.expect(false, false, "not visible from this host")
}

func TestAllCached(t *testing.T) {
	f := newFixture(t)
	f.line("[47/beaa94] Cached process > OK")
	f.expect(true, false, "all 1 tasks were cached")
}

func TestOtherExecutor(t *testing.T) {
	f := newFixture(t)
	f.line("[47/beaa94] Submitted process > OK")
	f.expect(false, true, "none through Slurm")
}

func TestEmptyLog(t *testing.T) {
	newFixture(t).expect(false, true, "no Slurm submissions")
}

func TestCRLFAndSpacesInPaths(t *testing.T) {
	f := newFixture(t)
	dir := f.dir("work with space", "127")
	fmt.Fprintf(&f.log, "x [SLURM] submitted process NF:CORE:ALIGN (sample 1 > rep 2) > jobId: 4; workDir: %s\r\n", dir)
	f.row("4", "FAILED", "127:0", dir)
	f.expect(false, false, "NF:CORE:ALIGN (sample 1 > rep 2)", "not found")
}

func TestSacctFailure(t *testing.T) {
	_, err := Run("testdata/oom.log", func(time.Duration, string, ...string) (string, error) {
		return "slurm_persist_conn_open failed", errors.New("exit status 1")
	}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "slurm_persist_conn_open") {
		t.Errorf("err=%v", err)
	}
}

func TestPullTimeoutBug(t *testing.T) {
	var out strings.Builder
	ok, err := Run("testdata/pulltimeout.log", nil, &out)
	if ok || err != nil || !strings.Contains(out.String(), "#6517") {
		t.Errorf("ok=%v err=%v out=%q", ok, err, out.String())
	}
}

func TestTailReadsOnlyTheEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "err")
	if err := os.WriteFile(path, []byte(strings.Repeat("noise\n", 100_000)+"one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tail(path, 2); got != "one\ntwo" {
		t.Errorf("got %q", got)
	}
}
