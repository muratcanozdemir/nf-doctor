package explain

import (
	"regexp"
	"testing"
	"time"
)

// Edge cases of retry matching and of usage -site's parsing.

func TestRetryChainEdges(t *testing.T) {
	note := func(hash, name string) string {
		return "[TaskFinalizer-1] INFO  nextflow.processor.TaskProcessor - [" + hash + "] NOTE: Process `" + name +
			"` terminated with an error exit status (137) -- Execution is retried (1)\n"
	}
	resubmit := func(hash, name string) string {
		return "[Task submitter] INFO  nextflow.Session - [" + hash + "] Re-submitted process > " + name + "\n"
	}
	at := func(dir, state string) attempt {
		return attempt{task{"A (x)", dir, "/w/" + dir + "0000"}, job{id: dir, state: state}}
	}
	// Three attempts: the first two fail, the third succeeds. Both failures
	// were recovered, through the chain.
	log := parseLog(note("aa/111111", "A (x)") + resubmit("bb/222222", "A (x)") +
		note("bb/222222", "A (x)") + resubmit("cc/333333", "A (x)"))
	attempts := []attempt{at("aa/111111", "OUT_OF_MEMORY"), at("bb/222222", "OUT_OF_MEMORY"), at("cc/333333", "COMPLETED")}
	for i := range 2 {
		if !recoveredByRetry(log, attempts, i) {
			t.Errorf("attempt %d of a chain ending in success: not recovered", i+1)
		}
	}
	// The same chain whose last attempt failed: none recovered.
	attempts[2].state = "FAILED"
	for i := range 3 {
		if recoveredByRetry(log, attempts, i) {
			t.Errorf("attempt %d of a chain ending in failure: recovered", i+1)
		}
	}
	// The retry was submitted, but its job is not among those found (purged
	// from accounting): not known to have succeeded.
	log = parseLog(note("aa/111111", "A (x)") + resubmit("bb/222222", "A (x)"))
	if recoveredByRetry(log, attempts[:1], 0) {
		t.Error("retry without a job: recovered")
	}
	// A note without a re-submission (the run stopped first): not recovered.
	log = parseLog(note("aa/111111", "A (x)"))
	if recoveredByRetry(log, []attempt{at("aa/111111", "FAILED"), at("dd/444444", "COMPLETED")}, 0) {
		t.Error("never re-submitted: recovered")
	}
	// A loop in the log (it cannot happen, but must not hang).
	log = parseLog(note("aa/111111", "A (x)") + resubmit("bb/222222", "A (x)") +
		note("bb/222222", "A (x)") + resubmit("aa/111111", "A (x)"))
	done := make(chan bool)
	go func() {
		done <- recoveredByRetry(log, []attempt{at("aa/111111", "FAILED"), at("bb/222222", "FAILED")}, 0)
	}()
	select {
	case got := <-done:
		if got {
			t.Error("loop: recovered")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("loop: recoveredByRetry did not return")
	}
}

func TestShortHashEdges(t *testing.T) {
	for dir, want := range map[string]string{
		"/w/3b/c6ff1b226a0892573e61cd3d93d856":   "3b/c6ff1b",
		"/w/3b/c6ff1b226a0892573e61cd3d93d856//": "3b/c6ff1b",
		"/w/3b/c6ff":                             "", // too short to be a task directory
		"c6ff1b226a":                             "",
		"":                                       "",
	} {
		if got := shortHash(dir); got != want {
			t.Errorf("%q: got %q, want %q", dir, got, want)
		}
	}
}

func TestProcessOfJobEdges(t *testing.T) {
	for name, want := range map[string]string{
		"nf-NF_SORT_(s1)":            "NF_SORT",
		"nf-NF_SORT":                 "NF_SORT",                 // no tag
		"nf-ALIGN_(a_(b))":           "ALIGN",                   // a tag with parentheses
		"nf-NFCORE_RNASEQ_RNASEQ_QC": "NFCORE_RNASEQ_RNASEQ_QC", // the workflow path, with _ for :
		"nf-A_(sample_1)_(again)":    "A",
	} {
		if got, ok := processOfJob(name); !ok || got != want {
			t.Errorf("%s: got %q %v, want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"nf-", "nfdoctor", "batch", "", "NF-SORT"} {
		if got, ok := processOfJob(name); ok {
			t.Errorf("%q is not Nextflow's: got %q", name, got)
		}
	}
}

func TestSelectorOfEdges(t *testing.T) {
	for _, c := range []struct{ process, matches, not string }{
		{"NF_SORT", "NF:SORT", "NFXSORT"},
		{"NF_SORT", "NF_SORT", "NF:SORTED"},
		{"SORT", "SORT", "SORTED"},
		{"A.B_C", "A.B:C", "AXB:C"}, // the "." is literal
	} {
		re := regexp.MustCompile("^(?:" + selectorOf(c.process) + ")$")
		if !re.MatchString(c.matches) || re.MatchString(c.not) {
			t.Errorf("%s: selector %s, %s %v, %s %v", c.process, selectorOf(c.process),
				c.matches, re.MatchString(c.matches), c.not, re.MatchString(c.not))
		}
	}
}

func TestPeriodsEdges(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		since, until string
		n            int
		last         string
	}{
		{"now-90minutes", "now", 1, "2026-12-07T10:30:00"},
		{"now-25hours", "now", 2, "2026-12-07T10:30:00"}, // a day and an hour
		{"now-1week", "now", 7, "2026-12-07T10:30:00"},
		{"now-1day", "now", 1, "2026-12-07T10:30:00"},
		{"2026-11-01", "2026-11-04", 3, "2026-11-04T00:00:00"},
		{"2026-11-01T08:00:30", "2026-11-01T09:00", 1, "2026-11-01T09:00:00"},
	} {
		p := periods(c.since, c.until, now)
		if len(p) != c.n || p[len(p)-1][1] != c.last {
			t.Errorf("%s to %s: %q", c.since, c.until, p)
		}
		for i := 1; i < len(p); i++ {
			if p[i][0] != p[i-1][1] {
				t.Errorf("%s to %s: gap or overlap between %q and %q", c.since, c.until, p[i-1], p[i])
			}
		}
	}
	// An empty or reversed period, and forms sacct reads but this does not,
	// go to sacct as given.
	for _, c := range [][2]string{
		{"now", "now"}, {"now", "now-1days"}, {"2026-11-05", "2026-11-01"},
		{"now-7d", "now"}, {"11/01", "now"}, {"now-1days", "midnight"}, {"", "now"},
	} {
		if p := periods(c[0], c[1], now); len(p) != 1 || p[0] != c {
			t.Errorf("%q: %q", c, p)
		}
	}
}

func TestRunWorkDirEdges(t *testing.T) {
	for dir, want := range map[string]string{
		"/proj/a/work/ab/cdef01":  "/proj/a/work",
		"/proj/a/work/ab/cdef01/": "/proj/a/work",
		"/proj/a//work/ab/cdef01": "/proj/a/work",
		"":                        "unknown",
		"/":                       "unknown",
	} {
		if got := runWorkDir(dir); got != want {
			t.Errorf("%q: got %q, want %q", dir, got, want)
		}
	}
}

func TestSiteRowsEdges(t *testing.T) {
	seen := map[string]bool{"7": true}
	out := sacctRow("5.batch", "batch", "", "COMPLETED", "0:0", "", "", "00:01:00", "9G", "1", "00:01:00", "", "") + "\n" + // a step before its job: no job to give it to
		sacctRow("6", "nf-A_(x)", "alice", "CANCELLED by 1002", "0:0", "1G", "01:00:00", "00:01:00", "", "1", "00:01:00", "lab", "/w/ab/cd|~|ef") + "\n" + // "|~|" in the directory
		sacctRow("6.batch", "batch", "", "CANCELLED", "0:15", "", "", "00:01:00", "3G", "1", "00:01:00", "", "") + "\n" +
		sacctRow("6.extern", "extern", "", "COMPLETED", "0:0", "", "", "00:01:00", "1G", "1", "00:00:00", "", "") + "\n" +
		sacctRow("7", "nf-B", "bob", "COMPLETED", "0:0", "1G", "01:00:00", "00:01:00", "", "1", "00:01:00", "bio", "/w/ab/cd") + "\n" + // read on an earlier day
		sacctRow("8", "interactive", "carol", "COMPLETED", "0:0", "1G", "01:00:00", "00:01:00", "", "1", "00:01:00", "lab", "/home/carol") + "\n" + // not Nextflow's
		"short|~|line\n\n"
	rows := siteRows(out, seen)
	if len(rows) != 1 {
		t.Fatalf("%+v", rows)
	}
	r := rows[0]
	if r.user != "alice" || r.process != "A" || r.j.state != "CANCELLED" || r.j.maxRSS != 3*1024 || r.workDir != "/w" {
		t.Errorf("%+v", r)
	}
	if !seen["6"] || seen["8"] {
		t.Errorf("seen: %v", seen)
	}
}
