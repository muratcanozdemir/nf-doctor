package preflight

import (
	"compress/gzip"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func addFile(f *testing.F, path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	if strings.HasSuffix(path, ".gz") {
		z, err := gzip.NewReader(strings.NewReader(string(b)))
		if err != nil {
			f.Fatal(err)
		}
		if b, err = io.ReadAll(z); err != nil {
			f.Fatal(err)
		}
	}
	f.Add(string(b))
}

// Any graph, cycles included, gives at most one line per process not reached.
func FuzzWhereItStopped(f *testing.F) {
	addFile(f, "testdata/rnaseq-3.26.0-stub.dot.gz")
	f.Add("digraph {\nv0 [label=\"A\"];\nv1 [label=\"B\"];\nv1 -> v0;\nv0 -> v1;\n}\n") // a cycle
	f.Add("v0 [label=\"A\"];\nv1 [shape=circle,label=\"\",xlabel=\"filter\"];\nv2 [label=\"B\"];\nv0 -> v1;\nv1 -> v2;\n")
	f.Fuzz(func(t *testing.T, dot string) {
		g := parseDOT(dot)
		names := slices.Sorted(maps.Values(g.name))
		names = slices.Compact(names)
		// Every third process ran, every fifth has no stub; the rest did not run.
		var reached, noStub, unreached []string
		for i, n := range names {
			switch {
			case i%3 == 0:
				reached = append(reached, n)
			case i%5 == 0:
				noStub = append(noStub, n)
			default:
				unreached = append(unreached, n)
			}
		}
		if lines := whereItStopped(dot, reached, noStub, unreached); len(lines) > len(unreached) {
			t.Fatalf("%d lines for %d processes", len(lines), len(unreached))
		}
	})
}

func FuzzParseTrace(f *testing.F) {
	addFile(f, "testdata/rnaseq-3.26.0-stub-trace.tsv")
	addFile(f, "testdata/capped.tsv")
	f.Add(traceHeader + "W:A\tnfd|stub|\t1\t1\t-\t-\t-\t-\n")
	f.Add("")
	f.Fuzz(func(t *testing.T, text string) {
		requests, _, _, err := parseTrace(text)
		if err != nil {
			return
		}
		for _, rs := range requests {
			for _, r := range rs {
				_ = r.String() // must not panic
				_ = r.sbatchArgs(true, "main")
			}
		}
	})
}

func FuzzParseAssocMgr(f *testing.F) {
	addFile(f, "testdata/assoc_mgr.txt")
	f.Add("ClusterName=c Account=lab UserName=alice(1) Partition= ID=4\n    MaxSubmitJobs=10(12)\n")
	f.Add("ClusterName=c Account=lab UserName=(\n MaxJobs=-1(x)\n")
	f.Fuzz(func(t *testing.T, out string) {
		limits, _ := assocLimits(parseAssocMgr(out), "alice", "lab")
		for _, l := range limits {
			if l.left() < 0 {
				t.Fatalf("%+v: %d left", l, l.left())
			}
			_ = l.String()
		}
	})
}

func FuzzLimitValue(f *testing.F) {
	for _, s := range []string{"4(0)", "10(12)", "N(0)", "", "(", "4(", "-1(3)", "99999999999999999999(1)"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if limit, used, ok := limitValue(s); ok && (limit < 0 || used < 0) {
			t.Fatalf("%q: limit %d, used %d", s, limit, used)
		}
	})
}

func FuzzParseInspect(f *testing.F) {
	f.Add(`{"processes":[{"name":"A","container":"a:1"},{"name":"W:B","container":"b:1"},{"name":"C","container":""}]}`)
	f.Add("notice\n{\"processes\":[]}\nmore")
	f.Add("{")
	f.Fuzz(func(t *testing.T, out string) {
		images, found, err := parseInspect(out)
		if err != nil {
			return
		}
		// Every process's image is listed, once.
		if !slices.IsSorted(images) || len(slices.Compact(slices.Clone(images))) != len(images) {
			t.Fatalf("%q", images)
		}
		for name, image := range found {
			if !slices.Contains(images, image) {
				t.Fatalf("%s's %q not in %q", name, image, images)
			}
		}
	})
}

func FuzzParseConfig(f *testing.F) {
	f.Add("apptainer.enabled = true\napptainer.pullTimeout = '5 min'\nexecutor.$slurm.queueSize = 0\n")
	f.Add("process {\n   executor = 'slurm'\n}\n")
	f.Add("a = \"x\ny = '")
	f.Fuzz(func(t *testing.T, out string) {
		config := parseConfig(out)
		queueSize(config, nil)
		queueSize(config, &version{23, 4, 0})
	})
}

// A version written back reads the same, and no version is before itself.
func FuzzParseVersion(f *testing.F) {
	for _, s := range []string{"      version 25.10.0 build 10289", "version 25.09.2-edge", "version 1.2", "", "version 99999999999999999999.1.1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, out string) {
		v, ok := parseVersion(out)
		if !ok {
			return
		}
		if v.before(v) {
			t.Fatalf("%v before itself", v)
		}
		if back, ok := parseVersion("version " + v.String()); !ok || back != v {
			t.Fatalf("%v -> %q -> %v", v, v.String(), back)
		}
	})
}

func FuzzPartitionQOS(f *testing.F) {
	f.Add("PartitionName=main AllowQos=ALL QoS=pq Nodes=n1")
	f.Add("QoS=N/A")
	f.Add("QoS=")
	f.Fuzz(func(t *testing.T, out string) {
		run := func(time.Duration, string, ...string) (string, error) { return out, nil }
		if qos := partitionQOS("main", run); qos == "N/A" || strings.ContainsAny(qos, " \t\n") {
			t.Fatalf("%q", qos)
		}
	})
}
