package preflight

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSlurm answers the commands preflight runs.
type fakeSlurm struct {
	probe   string // what the probe job prints; "" means no output
	probeFn func(args []string) (string, error)
	testFn  func(args []string) (string, error)
	calls   []string
	nodes   string
	trace   string            // the dry run's trace; "" writes none
	dryLog  string            // the dry run's Nextflow log
	dryOut  string            // what the dry run prints
	fail    bool              // the dry run exits non-zero even though it wrote a trace
	sizes   string            // sinfo's node sizes: CPUs|memory MB|time limit per line
	staged  map[string]string // links the dry run leaves in its work dir, name to target
}

func (f *fakeSlurm) run(_ time.Duration, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case name == "env":
		var dir, log string
		for i, a := range args {
			switch a {
			case "-c":
				dir = filepath.Dir(args[i+1])
			case "-log":
				log = args[i+1]
			}
		}
		if f.dryLog != "" {
			if err := os.WriteFile(log, []byte(f.dryLog), 0o600); err != nil {
				return "", err
			}
		}
		if f.trace == "" {
			return f.dryOut, errors.New("exit status 1")
		}
		for name, target := range f.staged {
			link := filepath.Join(dir, "work", "ab", "cdef", name)
			if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
				return "", err
			}
			if err := os.Symlink(target, link); err != nil {
				return "", err
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "trace.tsv"), []byte(f.trace), 0o600); err != nil {
			return "", err
		}
		if f.fail {
			return f.dryOut, errors.New("exit status 1")
		}
		return f.dryOut, nil
	case name == "sinfo" && strings.Contains(line, "--format=%c|%m|%l"):
		if f.sizes != "" {
			return f.sizes, nil
		}
		return "8|64000|1-00:00:00\n16|128000|1-00:00:00", nil
	case name == "sinfo" && strings.Contains(line, "--format=%P"):
		return "main*\nbig", nil
	case name == "sinfo" && strings.Contains(line, "--format=%R"):
		return "main\nmain\nbig", nil
	case name == "sinfo" && strings.Contains(line, "--Node"):
		return f.nodes, nil
	case name == "sinfo":
		return "1:00:00", nil
	case name == "sbatch" && args[0] == "--test-only":
		if f.testFn != nil {
			return f.testFn(args)
		}
		return "Job would start", nil
	case name == "sbatch":
		if f.probeFn != nil {
			return f.probeFn(args)
		}
		for _, a := range args {
			if path, found := strings.CutPrefix(a, "--output="); found && f.probe != "" {
				return "1", os.WriteFile(strings.ReplaceAll(path, "%%", "%"), []byte(f.probe), 0o600)
			}
		}
		return "1", nil
	}
	return "", nil
}

func check(t *testing.T, f *fakeSlurm, o Options) (bool, string, error) {
	t.Helper()
	if o.Work == "" {
		o.Work = t.TempDir()
	}
	var out strings.Builder
	ok, err := Run(o, f.run, &out)
	return ok, out.String(), err
}

func TestRunPasses(t *testing.T) {
	f := &fakeSlurm{probe: "OK|fine\n"}
	ok, out, err := check(t, f, Options{})
	if !ok || err != nil || strings.Count(out, "partition ") != 2 {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out)
	}
}

func TestRunProbeFailure(t *testing.T) {
	if ok, out, err := check(t, &fakeSlurm{probe: "FAIL|TMPDIR is not writable\n"}, Options{}); ok || err != nil {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out)
	}
}

func TestRunNoOutputMeansNotShared(t *testing.T) {
	ok, out, _ := check(t, &fakeSlurm{}, Options{Partitions: "main"})
	if ok || !strings.Contains(out, "is the work directory shared") {
		t.Errorf("%s", out)
	}
}

func TestRunSubmissionFailureIsNotBlamedOnStorage(t *testing.T) {
	f := &fakeSlurm{probeFn: func([]string) (string, error) {
		return "sbatch: error: Batch job submission failed: Invalid partition name specified", errors.New("exit status 1")
	}}
	ok, out, _ := check(t, f, Options{Partitions: "nope"})
	if ok || !strings.Contains(out, "could not submit") || strings.Contains(out, "shared") {
		t.Errorf("%s", out)
	}
}

func TestRunProbeTimeoutIsIncomplete(t *testing.T) {
	f := &fakeSlurm{probeFn: func([]string) (string, error) { return "", context.DeadlineExceeded }}
	ok, out, err := check(t, f, Options{Partitions: "main"})
	if !ok || !errors.Is(err, ErrIncomplete) {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out)
	}
	if !strings.Contains(strings.Join(f.calls, "\n"), "scancel --me --name=nfd-probe-") {
		t.Error("probe was not cancelled")
	}
}

func TestPendingStatus(t *testing.T) {
	for _, c := range []struct{ squeue, status, text string }{
		{"PENDING QOSMaxCpuPerJobLimit\n", "FAIL", "will never start it here: QOSMaxCpuPerJobLimit"},
		{"PENDING InvalidQOS", "FAIL", "InvalidQOS"},
		{"PENDING Priority", "SKIP", "it was pending: Priority"},
		{"PENDING PartitionDown", "SKIP", "it was pending: PartitionDown"},
		{"PENDING QOSMaxJobsPerUserLimit", "SKIP", "QOSMaxJobsPerUserLimit"},
		{"RUNNING None", "SKIP", "was cancelled"},
		{"", "SKIP", "was cancelled"},
	} {
		status, text := pendingStatus(c.squeue, time.Minute)
		if status != c.status || !strings.Contains(text, c.text) || !strings.Contains(text, "was cancelled") {
			t.Errorf("%q: %s %s", c.squeue, status, text)
		}
	}
}

func TestRunWithoutSlurm(t *testing.T) {
	f := &fakeSlurm{testFn: func([]string) (string, error) {
		return "", &exec.Error{Name: "sbatch", Err: exec.ErrNotFound}
	}}
	if _, _, err := check(t, f, Options{Partitions: "main"}); err == nil || !strings.Contains(err.Error(), "submit host") {
		t.Errorf("err=%v", err)
	}
}

func TestRunPassesLimitsAccountAndQOS(t *testing.T) {
	f := &fakeSlurm{probe: "OK|fine\n"}
	if _, _, err := check(t, f, Options{Partitions: "main", CPUs: 4, Mem: "8G", Time: "30", Account: "lab", QOS: "tiny"}); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(f.calls, "\n")
	for _, want := range []string{
		"sbatch --test-only --partition=main --account=lab --qos=tiny --cpus-per-task=4 --mem=8G --time=30 --wrap=true",
		"--account=lab --qos=tiny /",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in\n%s", want, calls)
		}
	}
}

func TestRunTimeOverPartitionLimit(t *testing.T) {
	ok, out, _ := check(t, &fakeSlurm{probe: "OK|fine\n"}, Options{Partitions: "main", Time: "2:00:00"})
	if ok || !strings.Contains(out, "exceeds the partition limit") {
		t.Errorf("%s", out)
	}
}

func TestRunExcludesSubmitHost(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ = strings.Cut(host, ".")
	f := &fakeSlurm{probe: "OK|fine\n", nodes: host + "\nother"}
	if _, _, err := check(t, f, Options{Partitions: "main"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(f.calls, "\n"), "--exclude="+host) {
		t.Error("submit host not excluded")
	}
	f = &fakeSlurm{probe: "OK|fine\n", nodes: host}
	if _, out, _ := check(t, f, Options{Partitions: "main"}); !strings.Contains(out, "only node is this host") {
		t.Errorf("%s", out)
	}
}

func TestRunPercentInWorkDirectory(t *testing.T) {
	work := filepath.Join(t.TempDir(), "p%j")
	if err := os.Mkdir(work, 0o750); err != nil {
		t.Fatal(err)
	}
	f := &fakeSlurm{probe: "OK|fine\n"}
	ok, out, err := check(t, f, Options{Work: work, Partitions: "main"})
	if !ok || err != nil || !strings.Contains(strings.Join(f.calls, "\n"), "p%%j") {
		t.Errorf("ok=%v err=%v\n%s", ok, err, out)
	}
}

func TestRunBadInputs(t *testing.T) {
	if _, err := Run(Options{}, nil, &strings.Builder{}); err == nil {
		t.Error("no -work accepted")
	}
	if _, _, err := check(t, &fakeSlurm{}, Options{Work: "/no/such/dir"}); err == nil {
		t.Error("missing work directory accepted")
	}
}

func TestCacheDirPrecedence(t *testing.T) {
	t.Setenv("NXF_APPTAINER_CACHEDIR", "/from/env")
	configured := pipelineInfo{config: map[string]string{"apptainer.cacheDir": "/from/config"}}
	for _, c := range []struct {
		flag string
		info pipelineInfo
		want string
	}{
		{"/from/flag", configured, "/from/flag"},
		{"", configured, "/from/config"},
		{"", pipelineInfo{}, "/from/env"},
	} {
		if got, err := cacheDir(c.flag, c.info, "/work"); err != nil || got != c.want {
			t.Errorf("got %q %v, want %q", got, err, c.want)
		}
	}
	t.Setenv("NXF_APPTAINER_CACHEDIR", "")
	if got, _ := cacheDir("", pipelineInfo{}, "/work"); got != "/work/singularity" {
		t.Errorf("default: %q", got)
	}
}

func TestWritable(t *testing.T) {
	dir := t.TempDir()
	if !writable(filepath.Join(dir, "not", "yet", "there")) {
		t.Error("creatable directory reported unwritable")
	}
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	if writable(locked) {
		t.Error("read-only directory reported writable")
	}
}

func TestProbeScript(t *testing.T) {
	work := t.TempDir()
	script := filepath.Join(work, "probe.sh")
	if err := os.WriteFile(script, []byte(probe), 0o700); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(work, "inputs.txt")
	if err := os.WriteFile(list, []byte(script+"\n/no/such/input\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", script, work, "/no/such/cache", "", list).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{"OK|work directory " + work + " is writable", "FAIL|image cache /no/such/cache",
		"FAIL|input /no/such/input is not readable on this node"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
