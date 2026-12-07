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
	with := func(exitFile, stderr string) evidence {
		return evidence{dirVisible: true, exitFile: exitFile, stderr: stderr}
	}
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
	n         int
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
	f.rowWith(id, state, exit, "1G", "01:00:00", "00:00:01", "", dir)
}

// rowWith adds a job row and, if maxRSS is set, its batch step.
func (f *fixture) rowWith(id, state, exit, reqMem, limit, elapsed, maxRSS, dir string) {
	fmt.Fprintf(&f.rows, "%s|%s|%s|%s|%s|%s|n1|2026-12-06T00:00:%02d||1|00:00:00|%s\n", id, state, exit, reqMem, limit, elapsed, f.n, dir)
	f.n++
	if maxRSS != "" {
		fmt.Fprintf(&f.rows, "%s.batch|%s|%s||||n1||%s|||\n", id, state, exit, maxRSS)
	}
}

func (f *fixture) run() (bool, string, error) {
	path := filepath.Join(f.root, "nextflow.log")
	if err := os.WriteFile(path, []byte(f.log.String()), 0o600); err != nil {
		f.t.Fatal(err)
	}
	var out strings.Builder
	ok, err := Run(Options{Log: path}, command.Runner(func(time.Duration, string, ...string) (string, error) {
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
	f.expect(false, false, "failed 2 times this way (jobs 2, 3)")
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
	_, err := Run(Options{Log: "testdata/oom.log"}, func(time.Duration, string, ...string) (string, error) {
		return "slurm_persist_conn_open failed", errors.New("exit status 1")
	}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "slurm_persist_conn_open") {
		t.Errorf("err=%v", err)
	}
}

func TestPullTimeoutBug(t *testing.T) {
	var out strings.Builder
	ok, err := Run(Options{Log: "testdata/pulltimeout.log"}, nil, &out)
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

// sacctFor answers sacct with one row per submission in a real log.
func sacctFor(t *testing.T, path string, rows map[string]string) command.Runner {
	t.Helper()
	var b strings.Builder
	for _, s := range parseLog(read(t, path)).submitted {
		if row, ok := rows[s.jobID]; ok {
			fmt.Fprintf(&b, "%s|%s|1|00:00:00|%s\n", s.jobID, row, s.workDir)
		}
	}
	return func(time.Duration, string, ...string) (string, error) { return b.String(), nil }
}

// testdata/cascade.log: FAILFAST failed and Nextflow cancelled three LONG tasks.
func TestFirstFailureAndCascade(t *testing.T) {
	run := sacctFor(t, "testdata/cascade.log", map[string]string{
		"2": "CANCELLED by 1002|0:0|1G|01:00:00|00:00:21|n2|2026-12-06T04:19:17|",
		"3": "CANCELLED by 1002|0:0|1G|01:00:00|00:00:21|n2|2026-12-06T04:19:17|",
		"4": "CANCELLED by 1002|0:0|1G|01:00:00|00:00:21|n2|2026-12-06T04:19:17|",
		"5": "FAILED|1:0|1G|01:00:00|00:00:20|n2|2026-12-06T04:19:16|",
	})
	var out strings.Builder
	ok, err := Run(Options{Log: "testdata/cascade.log"}, run, &out)
	text := out.String()
	if ok || err != nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
	for _, want := range []string{
		"The run stopped because FAILFAST failed.",
		"3 task(s) were cancelled when Nextflow stopped the run, not because they failed:\n  LONG (2), LONG (1), LONG (3)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Other failures") || strings.Count(text, "(job ") != 1 {
		t.Errorf("cancelled tasks reported as failures:\n%s", text)
	}
}

// testdata/killed.log: the Nextflow process was killed with SIGKILL while its job ran.
func TestLostNextflowProcess(t *testing.T) {
	log := filepath.Join(t.TempDir(), "nextflow.log")
	if err := os.WriteFile(log, []byte(read(t, "testdata/killed.log")), 0o600); err != nil {
		t.Fatal(err)
	}
	run := sacctFor(t, "testdata/killed.log", map[string]string{"7": "RUNNING|0:0|1G|01:00:00|00:02:02|n2|Unknown|"})

	// A recent log may belong to a run that is still going.
	var out strings.Builder
	if ok, err := Run(Options{Log: log}, run, &out); !ok || !errors.Is(err, ErrIncomplete) || strings.Contains(out.String(), "without Nextflow finishing") {
		t.Errorf("fresh log: ok=%v err=%v\n%s", ok, err, out.String())
	}
	old := time.Now().Add(-StaleAfter - time.Minute)
	if err := os.Chtimes(log, old, old); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	ok, err := Run(Options{Log: log}, run, &out)
	if ok || err != nil {
		t.Errorf("ok=%v err=%v", ok, err)
	}
	for _, want := range []string{"The run ended without Nextflow finishing", "1 job(s) it submitted are still running unattended", "-resume"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
}

func TestQuantitiesAndSuggestions(t *testing.T) {
	f := newFixture(t)
	hog1, hog2, hog3 := f.dir("h1", "0"), f.dir("h2", ""), f.dir("h3", "")
	slow1, slow2 := f.dir("s1", "0"), f.dir("s2", "")
	f.submit("NF:HOG (1)", "1", hog1)
	f.submit("NF:HOG (2)", "2", hog2)
	f.submit("NF:HOG (3)", "3", hog3)
	f.submit("NF:SLOW (1)", "4", slow1)
	f.submit("NF:SLOW (2)", "5", slow2)
	f.rowWith("1", "COMPLETED", "0:0", "2G", "01:00:00", "00:10:00", "1900M", hog1)
	f.rowWith("2", "OUT_OF_MEMORY", "0:125", "2G", "01:00:00", "00:05:00", "2040M", hog2)
	f.rowWith("3", "OUT_OF_MEMORY", "0:125", "2G", "01:00:00", "00:00:20", "", hog3)
	f.rowWith("4", "COMPLETED", "0:0", "1G", "02:00:00", "01:50:00", "", slow1)
	f.rowWith("5", "TIMEOUT", "0:0", "1G", "02:00:00", "02:00:04", "", slow2)
	if err := os.WriteFile(filepath.Join(hog3, ".command.trace"), []byte("nextflow.trace/v2\npeak_rss=524288\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.expect(false, false,
		"NF:HOG failed 2 times this way (jobs 2, 3)",
		"memory: requested 2.0 GB, peak seen 2.0 GB (100%)",
		"time: limit 02:00:00, ran 02:00:04 (100%)",
		"withName: 'NF:HOG' { memory = '4 GB' }",
		"withName: 'NF:SLOW' { time = '4h' }",
	)
	// A spike between samples: the peak seen is far below the request.
	f = newFixture(t)
	dir := f.dir("x", "")
	f.submit("SPIKE", "9", dir)
	f.rowWith("9", "OUT_OF_MEMORY", "0:125", "4G", "01:00:00", "00:00:03", "100M", dir)
	f.expect(false, false, "peak seen 100 MB; Slurm samples memory every 30 s", "withName: 'SPIKE' { memory = '8 GB' }")
}

func TestSuggestionsGrowPastSuccessfulPeaks(t *testing.T) {
	f := newFixture(t)
	ok1, bad := f.dir("a", "0"), f.dir("b", "")
	f.submit("P (1)", "1", ok1)
	f.submit("P (2)", "2", bad)
	// A successful task used more than twice what the failed one asked for:
	// the failed one must have had less memory (a lower retry tier, say).
	f.rowWith("1", "COMPLETED", "0:0", "8G", "01:00:00", "00:10:00", "7G", ok1)
	f.rowWith("2", "OUT_OF_MEMORY", "0:125", "1G", "00:20:00", "00:00:10", "", bad)
	f.expect(false, false, "withName: 'P' { memory = '9 GB' }")
}

func TestStepsAndUnits(t *testing.T) {
	jobs, err := sacct([]string{"1"}, func(time.Duration, string, ...string) (string, error) {
		return "1|CANCELLED by 1000|0:0|1G|1:00:00|00:00:01|n1|2026-12-06T00:00:00||2|00:00:01|/w|d\n" +
			"1.batch|CANCELLED|0:15||||n1||300M|||\n1.extern|COMPLETED|0:0||||n1||1024K|||\n" +
			"2.batch|FAILED|1:0||||n1||x|||\nshort|row\n", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if j := jobs["1"]; j.state != "CANCELLED" || j.maxRSS != 300 || j.workDir != "/w|d" || j.cpus != 2 || j.cpuSeconds != 1 || len(jobs) != 1 {
		t.Errorf("%+v", jobs)
	}
	if roundMB(300) != 512 || roundMB(1500) != 2048 || roundSeconds(700) != 1200 || roundSeconds(3700) != 7200 {
		t.Error("rounding")
	}
	if nextflowMemory(512) != "512 MB" || nextflowTime(1200) != "20m" {
		t.Error("units")
	}
}

func TestUsageOnlyWhenRelevant(t *testing.T) {
	for _, c := range []struct {
		j    job
		e    evidence
		want string
	}{
		{job{state: "FAILED", exit: "1:0", reqMem: "1G", limit: "01:00:00", elapsed: "00:00:20", maxRSS: 1}, evidence{}, ""},
		{job{state: "FAILED", exit: "1:0", reqMem: "1G", limit: "01:00:00", elapsed: "00:55:00", maxRSS: 1000}, evidence{},
			"memory: requested 1.0 GB, peak seen 1000 MB (98%); time: limit 01:00:00, ran 00:55:00 (91%)"},
		{job{state: "OUT_OF_MEMORY", reqMem: "2G", limit: "01:00:00", elapsed: "00:00:01"}, evidence{}, "memory: requested 2.0 GB; Slurm recorded no peak"},
		{job{state: "OUT_OF_MEMORY", reqMem: "2G"}, evidence{peakMB: 2000}, "memory: requested 2.0 GB, peak seen 2.0 GB (98%)"},
		{job{state: "FAILED", exit: "12:0", reqMem: "0", limit: "00:01:00", elapsed: "00:00:31"}, evidence{}, "time: limit 00:01:00, ran 00:00:31 (51%)"},
	} {
		if got := usageLine(finding{attempt: attempt{job: c.j}, evidence: c.e}.failure()); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.j, got, c.want)
		}
	}
}

// An old log of a run that ended normally is not mistaken for a lost Nextflow process.
func TestOldFinishedLogIsNotLost(t *testing.T) {
	log := filepath.Join(t.TempDir(), "nextflow.log")
	if err := os.WriteFile(log, []byte(read(t, "testdata/oom.log")), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(log, old, old); err != nil {
		t.Fatal(err)
	}
	run := sacctFor(t, "testdata/oom.log", map[string]string{"2": "OUT_OF_MEMORY|0:125|50M|01:00:00|00:00:01|n1|2026-12-05T00:00:00|"})
	var out strings.Builder
	if _, err := Run(Options{Log: log}, run, &out); err != nil || strings.Contains(out.String(), "without Nextflow finishing") || !strings.Contains(out.String(), "Ran out of memory") {
		t.Errorf("%v\n%s", err, out.String())
	}
}

// Two tasks with the same name both fail and are retried; one retry succeeds.
// From Nextflow 25.10.0 on the test cluster.
func TestRetryChain(t *testing.T) {
	log := parseLog(`
[Task submitter] DEBUG nextflow.executor.GridTaskHandler - [SLURM] submitted process T (same) > jobId: 18; workDir: /w/b1/2d2969aa
[Task submitter] DEBUG nextflow.executor.GridTaskHandler - [SLURM] submitted process T (same) > jobId: 20; workDir: /w/c1/40fd24bb
[TaskFinalizer-3] INFO  nextflow.processor.TaskProcessor - [c1/40fd24] NOTE: Process ` + "`T (same)`" + ` terminated with an error exit status (1) -- Execution is retried (1)
[TaskFinalizer-1] INFO  nextflow.processor.TaskProcessor - [b1/2d2969] NOTE: Process ` + "`T (same)`" + ` terminated with an error exit status (1) -- Execution is retried (1)
[Task submitter] DEBUG nextflow.executor.GridTaskHandler - [SLURM] submitted process T (same) > jobId: 21; workDir: /w/99/df319ecc
[Task submitter] INFO  nextflow.Session - [99/df319e] Re-submitted process > T (same)
[Task submitter] DEBUG nextflow.executor.GridTaskHandler - [SLURM] submitted process T (same) > jobId: 22; workDir: /w/69/4d0d13dd
[Task submitter] INFO  nextflow.Session - [69/4d0d13] Re-submitted process > T (same)
[TaskFinalizer-4] INFO  nextflow.processor.TaskProcessor - [99/df319e] NOTE: Process ` + "`T (same)`" + ` terminated with an error exit status (1) -- Error is ignored
`)
	at := func(id, dir, state string) attempt {
		return attempt{task{"T (same)", id, dir}, job{id: id, state: state}}
	}
	attempts := []attempt{
		at("18", "/w/b1/2d2969aa", "FAILED"), at("20", "/w/c1/40fd24bb", "FAILED"),
		at("21", "/w/99/df319ecc", "FAILED"), at("22", "/w/69/4d0d13dd", "COMPLETED"),
	}
	for i, want := range []bool{true, false, false} {
		if got := recoveredByRetry(log, attempts, i); got != want {
			t.Errorf("job %s: recovered %v, want %v", attempts[i].jobID, got, want)
		}
	}
	if h := shortHash("/w/3b/c6ff1b226a0892573e61cd3d93d856/"); h != "3b/c6ff1b" {
		t.Error(h)
	}
}
