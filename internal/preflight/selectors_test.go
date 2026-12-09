package preflight

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// selectorWarnings runs checkSelectors in a launch directory with these files.
func selectorWarnings(t *testing.T, files map[string]string, o Options, config map[string]string, log string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		write(t, filepath.Join(root, name), text)
	}
	t.Chdir(filepath.Join(root, "launch"))
	var out strings.Builder
	checkSelectors(o, config, log, func(status, msg string) { out.WriteString(status + " " + msg + "\n") })
	return out.String()
}

func TestCheckSelectors(t *testing.T) {
	files := map[string]string{
		"launch/main.nf": "include { B } from '../shared/b'\nprocess A { label 'process_low'; script: 'true' }\n",
		"shared/b.nf":    "process B {\n  label \"process_high\"\n  script: 'true'\n}\n",
		"launch/nextflow.config": "process { withLabel: process_lwo { cpus = 1 }\n withLabel:'process_high|x' { cpus = 1 }\n" +
			" withLabel: '!nothing' { cpus = 1 }\n withName: 'ALIGNN' { cpus = 1 } }\n",
		"launch/site.config": "process.'withLabel:gpu'.cpus = 2\nprocess { withLabel: from_config { cpus = 1 } }\n",
	}
	config := map[string]string{
		"process.'withLabel:process_lwo'.cpus":    "1",
		"process.'withLabel:process_high|x'.cpus": "1",
		"process.'withLabel:!nothing'.cpus":       "1",
		"process.'withLabel:gpu'.cpus":            "2",
		"process.'withLabel:from_config'.cpus":    "1",
		"process.'withName:A'.label":              "from_config",
		"process.'withLabel:error_ignore'.cpus":   "1", // the pipeline's own
	}
	log := "WARN  nextflow.Session - There's no process matching config selector: ALIGNN -- Did you mean: ALIGN?\n" +
		"WARN  nextflow.Session - There's no process matching config selector: PIPELINES_OWN\n"
	got := selectorWarnings(t, files, Options{Pipeline: "main.nf", Configs: []string{"site.config"}}, config, log)
	want := "WARN withName: ALIGNN matches no process, so its settings are never used. Did you mean ALIGN?\n" +
		"WARN withLabel: gpu matches no label of any process, so its settings are never used\n" +
		"WARN withLabel: process_lwo matches no label of any process, so its settings are never used. Did you mean process_low?\n"
	if got != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
}

func TestCheckSelectorsUnsure(t *testing.T) {
	config := map[string]string{"process.'withLabel:big'.cpus": "1"}
	own := "process { withLabel: big { cpus = 1 } }\n"
	for name, main := range map[string]string{
		"computed label":     "process A { label params.size; script: 'true' }\n",
		"interpolated label": "process A {\n  label \"p_${params.size}\"\n}\n",
		"missing module":     "include { B } from './gone'\n",
	} {
		got := selectorWarnings(t, map[string]string{"launch/main.nf": main, "launch/nextflow.config": own},
			Options{Pipeline: "main.nf"}, config, "")
		if !strings.HasPrefix(got, "INFO withLabel selectors were not checked") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestPipelineDir(t *testing.T) {
	assets := t.TempDir()
	t.Setenv("NXF_ASSETS", assets)
	write(t, filepath.Join(assets, "nf-core", "demo", "main.nf"), "")
	want := filepath.Join(assets, "nf-core", "demo")
	for _, pipeline := range []string{"nf-core/demo", "https://github.com/nf-core/demo.git"} {
		if got := pipelineDir(pipeline); got != want {
			t.Errorf("%s: %q", pipeline, got)
		}
	}
	for _, pipeline := range []string{"demo", "nf-core/absent"} {
		if got := pipelineDir(pipeline); got != "" {
			t.Errorf("%s: %q", pipeline, got)
		}
	}
}
