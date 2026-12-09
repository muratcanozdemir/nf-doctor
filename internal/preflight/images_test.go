package preflight

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type reports []string

func (r *reports) add(status, msg string) { *r = append(*r, status+" "+msg) }
func (r *reports) text() string           { return strings.Join(*r, "\n") }

func TestCheckImages(t *testing.T) {
	cache, dir := t.TempDir(), t.TempDir()
	local := filepath.Join(dir, "local.sif")
	for _, path := range []string{local, filepath.Join(cache, "cached-1.img")} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var pulled []string
	run := func(_ time.Duration, _ string, args ...string) (string, error) {
		if args[0] != "pull" {
			return "ok", nil
		}
		source := args[len(args)-1]
		pulled = append(pulled, source)
		if strings.Contains(source, "missing") {
			return "INFO: x\nFATAL:   not found", errors.New("exit status 255")
		}
		return "", nil
	}
	var r reports
	files := checkImages([]string{local, "/no/such.sif", "cached:1", "fresh:2", "missing:3", "oras://host/img:4"},
		cache, dir, time.Minute, run, r.add)
	if got := strings.Join(pulled, " "); got != "docker://fresh:2 docker://missing:3 oras://host/img:4" {
		t.Errorf("pulled %s", got)
	}
	if len(files) != 4 {
		t.Errorf("usable images: %v", files)
	}
	for _, want := range []string{
		"OK local image exists", "FAIL local image is missing", "OK already cached: cached:1",
		"OK pulled fresh:2", "FAIL cannot pull missing:3: FATAL: not found",
	} {
		if !strings.Contains(r.text(), want) {
			t.Errorf("missing %q in\n%s", want, r.text())
		}
	}
}

func TestCheckImagesWithoutAContainerTool(t *testing.T) {
	var r reports
	run := func(time.Duration, string, ...string) (string, error) { return "", errors.New("not found") }
	if files := checkImages([]string{"a:1"}, t.TempDir(), t.TempDir(), time.Minute, run, r.add); files != nil || !strings.Contains(r.text(), "FAIL neither") {
		t.Errorf("%v\n%s", files, r.text())
	}
}

func TestRunWithPipeline(t *testing.T) {
	f := &fakeSlurm{probe: "OK|fine\n", trace: traceHeader}
	run := func(timeout time.Duration, name string, args ...string) (string, error) {
		switch {
		case name == "env" && slices.Contains(args, "config"):
			return "apptainer.enabled = true\napptainer.pullTimeout = '5 min'\napptainer.runOptions = '-B /a:/b'", nil
		case name == "env" && slices.Contains(args, "inspect"):
			return `{"processes":[{"name":"A","container":"ubuntu:24.04"}]}`, nil
		case name == "apptainer":
			return "", nil
		}
		return f.run(timeout, name, args...)
	}
	var out strings.Builder
	ok, err := Run(Options{Work: t.TempDir(), Partitions: "main", Pipeline: "main.nf", Profile: "p"}, run, &out)
	if !ok || err != nil || !strings.Contains(out.String(), "pulled ubuntu:24.04") {
		t.Fatalf("ok=%v err=%v\n%s", ok, err, out.String())
	}
	if calls := strings.Join(f.calls, "\n"); !strings.Contains(calls, "-B /a:/b") || !strings.Contains(calls, "ubuntu-24.04.img") {
		t.Errorf("probe did not get runOptions and the image:\n%s", calls)
	}
}

func TestInspectFailures(t *testing.T) {
	boom := errors.New("exit status 1")
	for _, failing := range []string{"config", "inspect"} {
		run := func(_ time.Duration, _ string, args ...string) (string, error) {
			if slices.Contains(args, failing) {
				return "ERROR ~ boom", boom
			}
			return "", nil
		}
		if _, err := inspectPipeline(Options{Pipeline: "main.nf"}, t.TempDir(), run); !errors.Is(err, boom) {
			t.Errorf("%s: %v", failing, err)
		}
	}
	for _, out := range []string{"no json", "{broken"} {
		if _, _, err := parseInspect(out); err == nil {
			t.Errorf("%q accepted", out)
		}
	}
}

func TestParseInspectNames(t *testing.T) {
	images, found, err := parseInspect(`notice {"processes":[{"name":"NFCORE_X:FASTQC","container":"q/f:1"},{"name":"B","container":""}]}`)
	if err != nil || !slices.Equal(images, []string{"q/f:1"}) || found["FASTQC"] != "q/f:1" || found["B"] != "" {
		t.Errorf("%v %v %v", images, found, err)
	}
}

// inspect starts a session: its reports and work directory must not land in the launch directory.
func TestInspectStaysInScratch(t *testing.T) {
	var calls []string
	run := func(_ time.Duration, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if slices.Contains(args, "inspect") {
			return `{"processes":[]}`, nil
		}
		return "", nil
	}
	scratch := t.TempDir()
	o := Options{Pipeline: "nf-core/demo", Revision: "1.0.2", Profile: "test", ParamsFile: "p.yml"}
	if _, err := inspectPipeline(o, scratch, run); err != nil {
		t.Fatal(err)
	}
	config, inspect := calls[0], calls[1]
	for _, want := range []string{"NXF_CACHE_DIR=" + scratch, "NXF_WORK=" + scratch, "-profile test"} {
		if !strings.Contains(config, want) || !strings.Contains(inspect, want) {
			t.Errorf("missing %q in\n%s\n%s", want, config, inspect)
		}
	}
	for _, want := range []string{"-r 1.0.2", "-params-file p.yml", "--outdir " + scratch} {
		if !strings.Contains(inspect, want) {
			t.Errorf("missing %q in %s", want, inspect)
		}
	}
	if strings.Contains(config, "-r ") { // nextflow config has no -r
		t.Error(config)
	}
}

func TestRunWithReachedImages(t *testing.T) {
	for _, c := range []struct {
		trace string
		want  []string
	}{
		{traceHeader + "W:A\tnfd|stub|\t1\t1\t-\t-\t-\t-\n", []string{
			"pulled a:1", "!pulled b:1", "SKIP  1 images, used only by processes the dry run did not reach, were not pulled (-images reached): b:1"}},
		// The dry run reached nothing: every image is pulled, with a warning.
		{traceHeader, []string{"WARN  the dry run reached no process, so every image is pulled", "pulled a:1", "pulled b:1"}},
	} {
		f := &fakeSlurm{probe: "OK|fine\n", trace: c.trace}
		run := func(timeout time.Duration, name string, args ...string) (string, error) {
			switch {
			case name == "env" && slices.Contains(args, "config"):
				return "apptainer.enabled = true\napptainer.pullTimeout = '5 min'\nprocess.executor = 'slurm'", nil
			case name == "env" && slices.Contains(args, "inspect"):
				return `{"processes":[{"name":"A","container":"a:1"},{"name":"B","container":"b:1"}]}`, nil
			case name == "apptainer":
				return "", nil
			}
			return f.run(timeout, name, args...)
		}
		var out strings.Builder
		// Images not pulled make the check incomplete.
		if _, err := Run(Options{Work: t.TempDir(), Partitions: "main", Pipeline: "main.nf", Images: ImagesReached}, run, &out); err != nil && !errors.Is(err, ErrIncomplete) {
			t.Fatal(err)
		}
		for _, w := range c.want {
			if neg, found := strings.CutPrefix(w, "!"); found {
				if strings.Contains(out.String(), neg) {
					t.Errorf("unwanted %q in\n%s", neg, out.String())
				}
			} else if !strings.Contains(out.String(), w) {
				t.Errorf("missing %q in\n%s", w, out.String())
			}
		}
	}
}

func TestSettingFollowsEnabledEngine(t *testing.T) {
	config := map[string]string{"apptainer.runOptions": "a", "singularity.runOptions": "s", "apptainer.cacheDir": "/a"}
	for engine, want := range map[string]string{"": "a", "apptainer": "a", "singularity": "s"} {
		p := pipelineInfo{config: maps.Clone(config)}
		if engine != "" {
			p.config[engine+".enabled"] = "true"
		}
		if got := p.setting("runOptions"); got != want {
			t.Errorf("%q: %q", engine, got)
		}
	}
	p := pipelineInfo{config: map[string]string{"singularity.enabled": "true", "apptainer.cacheDir": "/a"}}
	if got := p.setting("cacheDir"); got != "" {
		t.Errorf("the other engine's cacheDir was used: %q", got)
	}
}

func TestNotPulled(t *testing.T) {
	got := notPulled([]string{"biocontainers/fq:1", "biocontainers/salmon:1"}, []string{"quay.io/biocontainers/fq:1"}, "quay.io")
	if !slices.Equal(got, []string{"biocontainers/salmon:1"}) {
		t.Errorf("%v", got)
	}
}
