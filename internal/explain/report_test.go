package explain

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// logPath writes the fixture's log and returns its path.
func (f *fixture) logPath() string {
	f.t.Helper()
	path := filepath.Join(f.root, "nextflow.log")
	if err := os.WriteFile(path, []byte(f.log.String()), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return path
}

// runner answers sacct with the fixture's rows and other commands from out;
// it records the commands it was asked to run.
func (f *fixture) runner(out map[string]string, called *[]string) command.Runner {
	return func(_ time.Duration, name string, args ...string) (string, error) {
		if called != nil {
			*called = append(*called, name+" "+strings.Join(args, " "))
		}
		if name == "sacct" {
			return f.rows.String(), nil
		}
		if text, ok := out[name]; ok {
			return text, nil
		}
		return "", errors.New("not faked")
	}
}

func TestJSONReport(t *testing.T) {
	f := newFixture(t)
	a, b := f.dir("a", "1"), f.dir("b", "")
	if err := os.WriteFile(filepath.Join(a, ".command.err"), []byte("boom\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.submit("NF:ALIGN (s1)", "1", a)
	f.submit("NF:ALIGN (s2)", "2", b)
	f.line("Error executing process > 'NF:ALIGN (s1)'")
	f.rowWith("1", "FAILED", "1:0", "1G", "01:00:00", "00:00:01", "", a)
	f.rowWith("2", "OUT_OF_MEMORY", "0:125", "1G", "01:00:00", "00:00:05", "1000M", b)
	var out strings.Builder
	ok, err := Run(Options{Log: f.logPath(), JSON: true}, f.runner(nil, nil), &out)
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	var r Report
	if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if r.Result != "failed" || r.StoppedBy == nil || r.StoppedBy.Job != "1" || r.StoppedBy.Stderr[0] != "boom" ||
		len(r.Failures) != 1 || r.Failures[0].First.Memory.RequestedMB != 1024 || r.Failures[0].First.Memory.PeakMB != 1000 ||
		len(r.Suggestions) != 1 || r.Suggestions[0].Memory != "2 GB" || r.Jobs != 2 {
		t.Errorf("%s", out.String())
	}
	// Field names are an interface: a rename breaks scripts.
	for _, key := range []string{`"result"`, `"stopped_by"`, `"slurm_state"`, `"work_dir"`, `"requested_mb"`, `"suggestions"`} {
		if !strings.Contains(out.String(), key) {
			t.Errorf("missing %s", key)
		}
	}
}

func TestJSONIncompleteAndCached(t *testing.T) {
	f := newFixture(t)
	dir := f.dir("w", "")
	f.submit("A", "1", dir)
	f.row("1", "RUNNING", "0:0", dir)
	var out strings.Builder
	ok, err := Run(Options{Log: f.logPath(), JSON: true}, f.runner(nil, nil), &out)
	if !ok || !errors.Is(err, ErrIncomplete) || !strings.Contains(out.String(), `"result": "incomplete"`) {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out.String())
	}
	f = newFixture(t)
	f.line("[Task submitter] INFO  nextflow.Session - [ab/cdef12] Cached process > A (1)")
	out.Reset()
	ok, err = Run(Options{Log: f.logPath(), JSON: true}, nil, &out)
	if !ok || err != nil || !strings.Contains(out.String(), `"cached_tasks": 1`) {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out.String())
	}
}

func TestStuckJobs(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.dir("a", ""), f.dir("b", ""), f.dir("c", "")
	f.submit("BIG", "1", a)
	f.submit("SMALL", "2", b)
	f.submit("OTHER", "3", c)
	f.row("1", "PENDING", "0:0", a)
	f.row("2", "PENDING", "0:0", b)
	f.row("3", "PENDING", "0:0", c)
	var called []string
	run := f.runner(map[string]string{"squeue": "1|PENDING|QOSMaxCpuPerJobLimit\n2|PENDING|Priority\n"}, &called)
	var out strings.Builder
	ok, err := Run(Options{Log: f.logPath()}, run, &out)
	text := out.String()
	if ok || err != nil {
		t.Errorf("a job that never starts is a failure: ok=%v err=%v", ok, err)
	}
	for _, want := range []string{
		"BIG (job 1) will not start: Slurm holds it for QOSMaxCpuPerJobLimit, because it asks for more CPUs than the QOS allows a job.",
		"3 job(s) are still pending or running.",
		"SMALL (job 2) is pending for Priority: waiting for higher-priority jobs",
		"OTHER (job 3) is pending for unknown",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !strings.Contains(strings.Join(called, "\n"), "squeue --noheader --jobs=1,2,3 --format=%i|%T|%r") {
		t.Errorf("%q", called)
	}

	// Waiting only for resources is not a failure.
	f = newFixture(t)
	f.submit("SMALL", "2", b)
	f.row("2", "PENDING", "0:0", b)
	out.Reset()
	ok, err = Run(Options{Log: f.logPath()}, f.runner(map[string]string{"squeue": "2|PENDING|Resources\n"}, nil), &out)
	if !ok || !errors.Is(err, ErrIncomplete) || !strings.Contains(out.String(), "waiting for nodes to free up") {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out.String())
	}
}

// Slurm may leave a held or ineligible job out of accounting until it can start.
func TestPendingJobsUnknownToAccounting(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.dir("a", ""), f.dir("b", ""), f.dir("c", "")
	f.submit("STUCK", "1", a)
	f.submit("HELD", "2", b)
	f.submit("GONE", "3", c)
	run := func(_ time.Duration, name string, args ...string) (string, error) {
		if name == "squeue" && strings.Contains(strings.Join(args, " "), "%r") {
			return "1|PENDING|PartitionTimeLimit\n2|PENDING|JobHeldUser\n", nil
		}
		if name == "squeue" {
			return "1|PENDING\n2|PENDING\n", nil
		}
		return "", nil // sacct: no records
	}
	var out strings.Builder
	ok, err := Run(Options{Log: f.logPath()}, run, &out)
	text := out.String()
	if ok || err != nil || !strings.Contains(text, "STUCK (job 1) will not start: Slurm holds it for PartitionTimeLimit") ||
		!strings.Contains(text, "HELD (job 2) is pending for JobHeldUser") {
		t.Errorf("ok=%v err=%v\n%s", ok, err, text)
	}
	// A job neither knows is still reported as missing.
	f = newFixture(t)
	f.submit("GONE", "3", c)
	_, err = Run(Options{Log: f.logPath()}, func(_ time.Duration, name string, _ ...string) (string, error) {
		if name == "squeue" {
			return "slurm_load_jobs error: Invalid job id specified", errors.New("exit status 1")
		}
		return "", nil
	}, io.Discard)
	if !errors.Is(err, ErrIncomplete) || !strings.Contains(err.Error(), "no record of 1 of 1") {
		t.Errorf("%v", err)
	}
}

func TestRedact(t *testing.T) {
	counts := map[string]int{}
	in := strings.Join([]string{
		"aws.accessKey = 'AKIAABCDEFGHIJKLMNOP'",
		"export TOWER_ACCESS_TOKEN=eyJhbGciOi.secret.value",
		"git clone https://murat:hunter2@example.org/repo.git",
		"Authorization: Bearer abc.def",
		"token ghp_0123456789abcdefghijABCDEFGHIJ",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIE\n-----END RSA PRIVATE KEY-----",
		`params.db_password: "s3cr3t"`,
		"Copying 1 file in /home/murat/work/ab/cdef; samtools sort -@ 4 -m 2G",
	}, "\n")
	out := redact(in, counts)
	for _, secret := range []string{"AKIAABCDEFGHIJKLMNOP", "eyJhbGciOi", "hunter2", "abc.def", "ghp_0123", "MIIE", "s3cr3t"} {
		if strings.Contains(out, secret) {
			t.Errorf("%s survived:\n%s", secret, out)
		}
	}
	for _, kept := range []string{"https://murat:<redacted>@example.org", "TOWER_ACCESS_TOKEN=<redacted>", "/home/murat/work/ab/cdef", "samtools sort -@ 4 -m 2G"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%s lost:\n%s", kept, out)
		}
	}
	if sum(counts) < 7 {
		t.Errorf("%v", counts)
	}
}

func TestBundle(t *testing.T) {
	f := newFixture(t)
	a := f.dir("a", "1")
	for name, text := range map[string]string{
		".command.sh":  "#!/bin/bash\nexport API_KEY=topsecret\ntool --in x\n",
		".command.err": strings.Repeat("noise\n", 300) + "the last line\n",
	} {
		if err := os.WriteFile(filepath.Join(a, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.root, "nextflow.config"), []byte("process.executor = 'slurm'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.submit("NF:ALIGN (s1)", "1", a)
	f.line("Error executing process > 'NF:ALIGN (s1)'")
	f.row("1", "FAILED", "1:0", a)
	bundle := filepath.Join(t.TempDir(), "run-42.tar.gz")
	var called []string
	run := f.runner(map[string]string{"sinfo": "PARTITION AVAIL\n", "scontrol": "PartitionName=debug\n"}, &called)
	var out strings.Builder
	ok, err := Run(Options{Log: f.logPath(), Bundle: bundle}, run, &out)
	if ok || err != nil || !strings.Contains(out.String(), "Support bundle written to "+bundle) {
		t.Fatalf("ok=%v err=%v\n%s", ok, err, out.String())
	}
	files := readTarGz(t, bundle)
	for _, name := range []string{"report.txt", "report.json", "nextflow.log", "nextflow.config", "sacct.txt", "cluster.txt",
		"tasks/1/.command.sh", "tasks/1/.command.err", "tasks/1/.exitcode", "MANIFEST.txt"} {
		if _, ok := files["run-42/"+name]; !ok {
			t.Errorf("missing %s; have %v", name, keys(files))
		}
	}
	if s := files["run-42/tasks/1/.command.sh"]; strings.Contains(s, "topsecret") || !strings.Contains(s, "API_KEY=<redacted>") {
		t.Errorf("not redacted:\n%s", s)
	}
	if e := files["run-42/tasks/1/.command.err"]; strings.Count(e, "\n") != bundleTail || !strings.HasSuffix(e, "the last line\n") {
		t.Errorf("tail: %d lines", strings.Count(e, "\n"))
	}
	m := files["run-42/MANIFEST.txt"]
	if !strings.Contains(m, "(1 redacted)") || !strings.Contains(m, "cannot find every secret") {
		t.Errorf("%s", m)
	}
	if c := files["run-42/cluster.txt"]; !strings.Contains(c, "PartitionName=debug") || !strings.Contains(c, "$ squeue --me") {
		t.Errorf("%s", c)
	}
	if info, err := os.Stat(bundle); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info.Mode(), err)
	}
	// An existing file is not overwritten, and the report is still written.
	out.Reset()
	if _, err := Run(Options{Log: f.logPath(), Bundle: bundle}, run, &out); err == nil || !strings.Contains(out.String(), "NF:ALIGN (s1) failed") {
		t.Errorf("err=%v\n%s", err, out.String())
	}
}

func readTarGz(t *testing.T, path string) map[string]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name] = string(data)
	}
}

func keys(m map[string]string) []string {
	var list []string
	for k := range m {
		list = append(list, k)
	}
	return list
}

func TestUsage(t *testing.T) {
	f := newFixture(t)
	var dirs []string
	for i, id := range []string{"1", "2", "3", "4"} {
		dirs = append(dirs, f.dir(id, "0"))
		f.submit("NF:SORT (s"+id+")", id, dirs[i])
	}
	f.submit("NF:FIT (a)", "5", f.dir("5", "0"))
	f.submit("NF:FIT (b)", "6", f.dir("6", ""))
	f.submit("NF:FIT (c)", "7", f.dir("7", "0"))
	f.submit("NF:FIT (d)", "8", f.dir("8", "0"))
	// SORT: 8 CPUs, 32 GB and 8 h reserved; 1 core busy, 2 GB peak, 30 minutes.
	for _, id := range []string{"1", "2", "3"} {
		row(f, id, "COMPLETED", "0:0", "32G", "08:00:00", "00:30:00", "2G", "8", "00:30:00")
	}
	row(f, "4", "COMPLETED", "0:0", "32G", "08:00:00", "00:20:00", "", "8", "00:20:00") // no MaxRSS: peak 0, kept
	// FIT: one task ran out of memory, so its memory is not lowered.
	row(f, "5", "COMPLETED", "0:0", "4G", "01:00:00", "00:05:00", "1G", "1", "00:05:00")
	row(f, "6", "OUT_OF_MEMORY", "0:125", "4G", "01:00:00", "00:05:00", "4G", "1", "00:05:00")
	row(f, "7", "COMPLETED", "0:0", "4G", "01:00:00", "00:05:00", "1G", "1", "00:05:00")
	row(f, "8", "COMPLETED", "0:0", "4Gc", "01:00:00", "Unknown", "1G", "1", "00:05:00") // no elapsed: skipped
	f.submit("NF:QUICK (a)", "9", f.dir("9", "0"))
	row(f, "9", "COMPLETED", "0:0", "1G", "01:00:00", "00:00:00", "", "1", "00:00:00") // under a second: measured
	var out strings.Builder
	if err := Usage(UsageOptions{Logs: []string{f.logPath()}, MinTasks: 2}, f.runner(nil, nil), &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"withName: 'NF:SORT' { cpus = 2; memory = '3 GB'; time = '1h' }",
		"withName: 'NF:FIT' { time = '10m' }  // not lowered: 1 ran out of memory",
		"1 jobs without a complete accounting record left out",
		"NF:QUICK  1      1     0.0",
		"Reserved and not used: ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Index(text, "NF:SORT") > strings.Index(text, "NF:FIT") {
		t.Errorf("the most idle process comes first:\n%s", text)
	}

	out.Reset()
	if err := Usage(UsageOptions{Logs: []string{f.logPath()}, MinTasks: 2, JSON: true}, f.runner(nil, nil), &out); err != nil {
		t.Fatal(err)
	}
	var r UsageReport
	if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
		t.Fatal(err)
	}
	sort := r.Processes[0]
	// 4 tasks x 7 idle cores: 3 x 0.5 h + 1 x 1/3 h.
	if sort.Process != "NF:SORT" || sort.Tasks != 4 || sort.CPUsUsed != 1 || sort.SuggestedCPUs != 2 ||
		int(sort.IdleCPUHours*100) != 1283 || sort.PeakMB != 2048 {
		t.Errorf("%+v", sort)
	}

	// Too few tasks: nothing suggested.
	out.Reset()
	if err := Usage(UsageOptions{Logs: []string{f.logPath()}, MinTasks: 10}, f.runner(nil, nil), &out); err != nil ||
		!strings.Contains(out.String(), "No request is far above") {
		t.Errorf("%v\n%s", err, out.String())
	}
	if err := Usage(UsageOptions{Logs: []string{"/no/such/log"}}, nil, io.Discard); err == nil {
		t.Error("a missing log is an error")
	}
}

func TestRequestPerCPU(t *testing.T) {
	if mb, ok := requestMB(job{reqMem: "2Gc", cpus: 4}); !ok || mb != 8192 {
		t.Errorf("%v %v", mb, ok)
	}
	if mb, ok := requestMB(job{reqMem: "2G", cpus: 4}); !ok || mb != 2048 {
		t.Errorf("%v %v", mb, ok)
	}
}

func row(f *fixture, id, state, exit, reqMem, limit, elapsed, maxRSS, cpus, cpuTime string) {
	dir := filepath.Join(f.root, id)
	f.rows.WriteString(strings.Join([]string{id, state, exit, reqMem, limit, elapsed, "n1", "2026-12-06T00:00:00", "", cpus, cpuTime, dir}, "|") + "\n")
	if maxRSS != "" {
		f.rows.WriteString(id + ".batch|" + state + "|" + exit + "||||n1||" + maxRSS + "|||\n")
	}
}
