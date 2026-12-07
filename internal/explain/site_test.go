package explain

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProcessOfJob(t *testing.T) {
	for name, want := range map[string]string{
		"nf-NF_SORT_(sample_1)": "NF_SORT",
		"nf-FIT":                "FIT",
		"nf-A_B_(x_(y))":        "A_B",
		"batch":                 "",
		"nf-":                   "",
	} {
		got, ok := processOfJob(name)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", name, got, ok)
		}
	}
	if s := selectorOf("NF_SORT.X"); s != `NF[_:]SORT\.X` {
		t.Error(s)
	}
	if s := selectorOf("FIT"); s != "FIT" {
		t.Error(s)
	}
}

func sacctRow(fields ...string) string { return strings.Join(fields, siteDelimiter) }

func TestUsageSite(t *testing.T) {
	var rows []string
	for i, u := range []string{"alice", "alice", "alice", "bob"} {
		id := string(rune('1' + i))
		rows = append(rows,
			sacctRow(id, "nf-NF_SORT_(s"+id+")", u, "COMPLETED", "0:0", "32G", "08:00:00", "00:30:00", "", "8", "00:30:00", "/proj/"+u+"/work/ab/cdef0"+id),
			sacctRow(id+".batch", "batch", "", "COMPLETED", "0:0", "", "", "00:30:00", "2G", "8", "00:30:00", ""))
	}
	rows = append(rows,
		sacctRow("9", "nf-FIT_(a)", "bob", "OUT_OF_MEMORY", "0:125", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00", "/proj/bob/work/12/345678"),
		sacctRow("10", "interactive", "carol", "COMPLETED", "0:0", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00", "/home/carol"),
		"sacct: warning: something")
	var args []string
	calls := 0
	run := func(_ time.Duration, name string, a ...string) (string, error) {
		args = append([]string{name}, a...)
		calls++
		// Every day answers with the same jobs: they are counted once.
		return strings.Join(rows, "\n"), nil
	}
	var out strings.Builder
	if err := Usage(UsageOptions{Site: true, MinTasks: 3}, run, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"from now-7days to now",
		"alice  NF_SORT  3",
		"bob    FIT      0",
		"By user, and by the work directory of their runs:",
		"    /proj/alice/work  3 ",
		"// for alice\nprocess {\n    withName: 'NF[_:]SORT' { cpus = 2; memory = '3 GB'; time = '1h' }\n}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "carol") || strings.Contains(text, "// for bob") {
		t.Errorf("only Nextflow jobs, and suggestions only with enough tasks:\n%s", text)
	}
	if !slices.Contains(args, "--allusers") || calls != 7 {
		t.Errorf("%d calls, last sacct %q", calls, args)
	}

	out.Reset()
	if err := Usage(UsageOptions{Site: true, MinTasks: 3, JSON: true, Users: "bob", Since: "2026-01-01"}, run, &out); err != nil {
		t.Fatal(err)
	}
	var r UsageReport
	if err := json.Unmarshal([]byte(out.String()), &r); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(args, "-u") || slices.Contains(args, "--allusers") || r.Since != "2026-01-01" {
		t.Errorf("sacct %q, since %q", args, r.Since)
	}
	if len(r.Users) != 2 || r.Users[0].User != "alice" || r.Users[0].Tasks != 3 || r.OnlyCaller != "" ||
		len(r.Users[0].Runs) != 1 || r.Users[0].Runs[0].WorkDir != "/proj/alice/work" {
		t.Errorf("%+v", r.Users)
	}
	if p := r.Processes[0]; p.User != "alice" || p.Selector != "NF[_:]SORT" || p.PeakMB != 2048 {
		t.Errorf("%+v", p)
	}
}

func TestPeriods(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 30, 0, 0, time.UTC)
	p := periods("now-2days", "now", now)
	if len(p) != 2 || p[0] != [2]string{"2026-12-05T10:30:00", "2026-12-06T10:30:00"} || p[1][1] != "2026-12-07T10:30:00" {
		t.Errorf("%q", p)
	}
	if p := periods("2026-12-06", "2026-12-06T12:00", now); len(p) != 1 || p[0][1] != "2026-12-06T12:00:00" {
		t.Errorf("%q", p)
	}
	// What cannot be read here goes to sacct whole.
	if p := periods("midnight", "now", now); len(p) != 1 || p[0] != [2]string{"midnight", "now"} {
		t.Errorf("%q", p)
	}
	if w := runWorkDir("/proj/a/work/ab/cdef01"); w != "/proj/a/work" {
		t.Error(w)
	}
}
