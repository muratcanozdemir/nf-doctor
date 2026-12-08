package preflight

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCacheName(t *testing.T) {
	// Names observed from Nextflow 25.10.0.
	for image, want := range map[string]string{
		"alpine:3.20": "alpine-3.20.img",
		"docker://quay.io/biocontainers/does-not-exist:0.0": "quay.io-biocontainers-does-not-exist-0.0.img",
		// From nf-core/rnaseq 3.26.0 on the test cluster.
		"https://depot.galaxyproject.org/singularity/gffread:0.12.7--hdcf5f25_4":                   "depot.galaxyproject.org-singularity-gffread-0.12.7--hdcf5f25_4.img",
		"https://depot.galaxyproject.org/singularity/bioconductor-tximeta%3A1.20.1--r43hdfd78af_0": "depot.galaxyproject.org-singularity-bioconductor-tximeta%3A1.20.1--r43hdfd78af_0.img",
		// SingularityCache.simpleName's other rules: .sif keeps its extension, and
		// a name.sif:tag reference becomes name-tag.sif; anything else gets .img,
		// even when it already ends in .img.
		"oras://ghcr.io/org/tool.sif:1.0":     "ghcr.io-org-tool-1.0.sif",
		"https://example.org/images/tool.sif": "example.org-images-tool.sif",
		"https://example.org/images/tool.img": "example.org-images-tool.img.img",
		"ubuntu":                              "ubuntu.img",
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
		want            string // the issue reported, "" for none
	}{
		// nextflow-io/nextflow#6517: 25.10.0 only, Apptainer without pullTimeout.
		{"25.10.0", enabled, "FAIL #6517"},
		{"25.10.1", enabled, ""},
		{"25.04.8", enabled, ""},
		{"25.10.0", enabled + "apptainer.pullTimeout = '5 min'\n", ""},
		{"25.10.0", "singularity.enabled = true\n", ""},
		// nextflow-io/nextflow#5456: stub runs from 24.09.1-edge to 24.10.4.
		{"24.10.4", "", "WARN #5456"},
		{"24.10.0", "", "WARN #5456"},
		{"24.09.1", "", "WARN #5456"},
		{"24.09.0", "", ""},
		{"24.10.5", "", ""},
		{"24.04.4", "", ""},
		// nextflow-io/nextflow#4228: queueSize = 0 ignored before 23.09.0-edge.
		{"23.04.3", "executor.queueSize = 0\n", "INFO #4228"},
		{"23.04.3", "executor.$slurm.queueSize = 0\n", "INFO #4228"},
		{"23.04.3", "executor.queueSize = 10\n", ""},
		{"23.10.0", "executor.queueSize = 0\n", ""},
	} {
		run := func(time.Duration, string, ...string) (string, error) {
			return "      version " + c.version + " build 1", nil
		}
		var got []string
		v, ok := knownBugs(parseConfig(c.config), run, func(status, msg string) {
			_, issue, _ := strings.Cut(msg, "nextflow-io/nextflow")
			got = append(got, status+" "+strings.TrimSuffix(issue, ")"))
		})
		if strings.Join(got, ",") != c.want || !ok || v.String() != c.version {
			t.Errorf("%s %q: got %q (%v %v), want %q", c.version, c.config, got, v, ok, c.want)
		}
	}
	// No version: says so, and checks nothing.
	var got []string
	run := func(time.Duration, string, ...string) (string, error) {
		return "command not found", errors.New("exit status 127")
	}
	if _, ok := knownBugs(parseConfig(enabled), run, func(status, msg string) { got = append(got, status) }); ok || strings.Join(got, ",") != "WARN" {
		t.Errorf("%v %q", ok, got)
	}
}

func TestVersionOrder(t *testing.T) {
	v := func(s string) version {
		x, ok := parseVersion("version " + s)
		if !ok {
			t.Fatalf("cannot parse %s", s)
		}
		return x
	}
	for _, c := range [][2]string{{"24.10.4", "24.10.5"}, {"24.9.1", "24.10.0"}, {"23.4.3", "23.10.0"}, {"9.0.0", "10.0.0"}} {
		if !v(c[0]).before(v(c[1])) || v(c[1]).before(v(c[0])) {
			t.Errorf("%s < %s", c[0], c[1])
		}
	}
	if v("25.10.0").before(v("25.10.0")) {
		t.Error("equal versions")
	}
	// Edge releases are read by their numbers.
	if x := v("25.09.2-edge"); x != (version{25, 9, 2}) {
		t.Error(x)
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
