package preflight

import (
	"strings"
	"testing"
	"time"
)

func TestSlurmSeconds(t *testing.T) {
	for in, want := range map[string]int{"90": 5400, "1:30": 90, "1:00:00": 3600, "2-00:00:00": 172800, "1-2": 93600} {
		if got, ok := slurmSeconds(in); !ok || got != want {
			t.Errorf("%s: got %d %v", in, got, ok)
		}
	}
}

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
	got, err := parseInspect("notice\n" + `{"processes":[{"name":"A","container":"b"},{"name":"B","container":"a"},{"name":"C","container":"b"}]}`)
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
