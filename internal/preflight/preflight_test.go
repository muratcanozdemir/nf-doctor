package preflight

import (
	"strings"
	"testing"
	"time"
)

func TestCacheName(t *testing.T) {
	// Names observed from Nextflow 25.10.0.
	for image, want := range map[string]string{
		"alpine:3.20": "alpine-3.20.img",
		"docker://quay.io/biocontainers/does-not-exist:0.0": "quay.io-biocontainers-does-not-exist-0.0.img",
	} {
		if got := cacheName(image); got != want {
			t.Errorf("%s: got %s", image, got)
		}
	}
}

func TestParseInspect(t *testing.T) {
	got, _, err := parseInspect("notice\n" + `{"processes":[{"name":"A","container":"b"},{"name":"B","container":"a"},{"name":"C","container":"b"}]}`)
	if err != nil || strings.Join(got, ",") != "a,b" {
		t.Errorf("got %v %v", got, err)
	}
}

func TestKnownBugs(t *testing.T) {
	enabled := "apptainer.enabled = true\n"
	for _, c := range []struct {
		version, config string
		want            bool
	}{
		{"25.10.0", enabled, true},
		{"25.10.1", enabled, false},
		{"25.10.0", enabled + "apptainer.pullTimeout = '5 min'\n", false},
		{"25.10.0", "singularity.enabled = true\n", false},
	} {
		run := func(time.Duration, string, ...string) (string, error) {
			return "      version " + c.version + " build 1", nil
		}
		failed := false
		knownBugs(parseConfig(c.config), run, func(status, _ string) { failed = failed || status == "FAIL" })
		if failed != c.want {
			t.Errorf("%s %q: failed=%v", c.version, c.config, failed)
		}
	}
}

func TestAssetsHint(t *testing.T) {
	const assets = "/home/alice/.nextflow/assets"
	own := "input /home/alice/.nextflow/assets/nf-core/rnaseq/assets/multiqc_config.yml is not readable on this node"
	if got := assetsHint(own, assets); !strings.Contains(got, "set NXF_ASSETS") {
		t.Error(got)
	}
	for _, msg := range []string{
		"input /home/alice/reads/a.fq is not readable on this node",
		"input /home/alice/.nextflow/assets-old/x is not readable on this node",
		"all 3 input files of the dry run are readable",
	} {
		if got := assetsHint(msg, assets); got != msg {
			t.Error(got)
		}
	}
	if got := assetsHint(own, ""); got != own {
		t.Error(got)
	}
}
