package preflight

import (
	"compress/gzip"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// rnaseqDryRun is nf-core/rnaseq 3.26.0's dry run with the test profile, on
// the test cluster: its graph and trace.
func rnaseqDryRun(t *testing.T) (dot string, reached, unreached []string) {
	t.Helper()
	f, err := os.Open("testdata/rnaseq-3.26.0-stub.dot.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	trace, err := os.ReadFile("testdata/rnaseq-3.26.0-stub-trace.tsv")
	if err != nil {
		t.Fatal(err)
	}
	requests, _, _, err := parseTrace(string(trace))
	if err != nil {
		t.Fatal(err)
	}
	reached = slices.Sorted(maps.Keys(requests))
	g := parseDOT(string(data))
	for _, name := range g.name {
		if strings.HasPrefix(name, "NFCORE_RNASEQ:") && !slices.Contains(reached, name) && !slices.Contains(unreached, name) {
			unreached = append(unreached, name)
		}
	}
	slices.Sort(unreached)
	return string(data), reached, unreached
}

func TestWhereItStoppedRNAseq(t *testing.T) {
	dot, reached, unreached := rnaseqDryRun(t)
	if len(reached) != 14 || len(unreached) != 53 {
		t.Fatalf("%d reached, %d unreached", len(reached), len(unreached))
	}
	// The one place it stopped: the samples were dropped after trimming, for
	// too few reads. The other 52 processes only wait on it.
	got := whereItStopped(dot, reached, nil, unreached)
	if len(got) != 1 || !strings.Contains(got[0], "stopped before FQ_LINT_AFTER_TRIMMING: what feeds it ran (TRIMGALORE), but nothing came through filter or join") {
		t.Errorf("%q", got)
	}
}

func TestWhereItStopped(t *testing.T) {
	// SRC -> A -> filter -> B -> C; A -> D (no stub) -> E; F fed by a
	// channel only; G fed by A directly.
	dot := `digraph "dag" {
v0 [shape=point,label="",fixedsize=true,width=0.1,xlabel="Channel.of"];
v1 [label="W:A"];
v0 -> v1 [label="ch"];
v2 [shape=circle,label="",fixedsize=true,width=0.1,xlabel="filter"];
v1 -> v2;
v2b [shape=circle,label="",fixedsize=true,width=0.1,xlabel="map"];
v2 -> v2b;
v3 [label="W:B"];
v2b -> v3 [label="x"];
v4 [label="W:C"];
v3 -> v4;
v5 [label="W:D"];
v1 -> v5;
v6 [label="W:E"];
v5 -> v6;
v7 [label="W:F"];
v0 -> v7;
v8 [label="W:G"];
v1 -> v8;
v1 [label="W:A"];
v1 -> v2;
}`
	got := whereItStopped(dot, []string{"W:A", "W:D"}, []string{"W:D"}, []string{"W:B", "W:C", "W:E", "W:F", "W:G"})
	want := []string{
		"E was not reached: it needs files from D, which has no stub and so created none",
		"the dry run stopped before B: what feeds it ran (A), but nothing came through filter. Stub outputs are empty files, " +
			"and a pipeline that checks their content, such as a read count, drops them there",
		"the dry run stopped before G: what feeds it ran (A), but sent it nothing",
	}
	// C waits on B, which did not run; F is fed by no process.
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	if got := whereItStopped("", []string{"A"}, nil, []string{"B"}); got != nil {
		t.Error(got)
	}
	if got := whereItStopped(dot, []string{"W:A"}, nil, nil); got != nil {
		t.Error(got)
	}
	// A graph that is not DOT, or names no process of the run: nothing to say.
	if got := whereItStopped("not a graph", []string{"A"}, nil, []string{"B"}); got != nil {
		t.Error(got)
	}
}

func TestParseDOTLabels(t *testing.T) {
	g := parseDOT(`v1 [label="P \"quoted\""];
v2 [shape=circle,label="",xlabel="branch"];
v1 -> v2 [label="out"];
v1 -> v2 [label="again"];
`)
	if g.name["v1"] != `P \"quoted\"` || g.name["v2"] != "branch" || len(g.upstream["v2"]) != 1 {
		t.Errorf("%+v", g)
	}
}
