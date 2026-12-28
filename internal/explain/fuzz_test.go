package explain

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzParseLog(f *testing.F) {
	logs, _ := filepath.Glob("testdata/*.log")
	for _, p := range logs {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(string(b))
		}
	}
	f.Add("")
	// Lines the parser looks for and no log in testdata has: a fuzzer is
	// unlikely to assemble them by chance.
	f.Add("[c1/40fd24] NOTE: Process `T (a)` terminated with an error -- Execution is retried (1)")
	f.Add("[99/df319e] Re-submitted process > T (a)")
	f.Add("ERROR nextflow.cli.Launcher - boom")
	f.Fuzz(func(_ *testing.T, text string) {
		parseLog(text) // must not panic
	})
}

func FuzzSiteRows(f *testing.F) {
	f.Add(sacctRow("6", "nf-A_(x)", "alice", "COMPLETED", "0:0", "1G", "01:00:00", "00:01:00", "", "1", "00:01:00", "lab", "/w/ab/cd") + "\n" +
		sacctRow("6.batch", "batch", "", "COMPLETED", "0:0", "", "", "00:01:00", "3G", "1", "00:01:00", "", ""))
	f.Add(sacctRow("7", "nf-B", "bob", "CANCELLED by 1", "0:15", "", "", "", "", "x", "", "", "/w|~|x"))
	f.Add("")
	f.Fuzz(func(t *testing.T, out string) {
		seen := map[string]bool{}
		rows := siteRows(out, seen)
		ids := map[string]bool{}
		for _, r := range rows {
			if ids[r.j.id] || !seen[r.j.id] {
				t.Fatalf("job %q twice, or not marked seen", r.j.id)
			}
			ids[r.j.id] = true
		}
		// Jobs read once are not counted again (sacct is asked day by day).
		if again := siteRows(out, seen); len(again) != 0 {
			t.Fatalf("%d jobs counted twice", len(again))
		}
	})
}
