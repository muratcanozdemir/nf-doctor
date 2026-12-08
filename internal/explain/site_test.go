package explain

import (
	"encoding/csv"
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
			sacctRow(id, "nf-NF_SORT_(s"+id+")", u, "COMPLETED", "0:0", "32G", "08:00:00", "00:30:00", "", "8", "00:30:00", map[string]string{"alice": "lab", "bob": "bio"}[u], "/proj/"+u+"/work/ab/cdef0"+id),
			sacctRow(id+".batch", "batch", "", "COMPLETED", "0:0", "", "", "00:30:00", "2G", "8", "00:30:00", "", ""))
	}
	rows = append(rows,
		sacctRow("9", "nf-FIT_(a)", "bob", "OUT_OF_MEMORY", "0:125", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00", "bio", "/proj/bob/work/12/345678"),
		sacctRow("10", "interactive", "carol", "COMPLETED", "0:0", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00", "lab", "/home/carol"),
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
		"By Slurm account:",
		"  lab      1      3      ", // alice's three; carol's job is not Nextflow's
		"  bio      1      1      ", // bob's successful one; FIT ran out of memory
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
	if len(r.Accounts) != 2 || r.Accounts[0].Account != "lab" || r.Accounts[0].Users != 1 || r.Accounts[0].Tasks != 3 {
		t.Errorf("%+v", r.Accounts)
	}

	out.Reset()
	if err := Usage(UsageOptions{Site: true, MinTasks: 3, CSV: true}, run, &out); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// alice's NF_SORT, bob's NF_SORT and bob's FIT.
	if len(records) != 4 || records[0][0] != "user" || records[0][1] != "process" || records[0][len(records[0])-1] != "suggestion" {
		t.Fatalf("%q", records)
	}
	if row := records[1]; row[0] != "alice" || row[1] != "NF_SORT" || row[2] != "NF[_:]SORT" || row[3] != "3" ||
		row[len(row)-1] != "withName: 'NF[_:]SORT' { cpus = 2; memory = '3 GB'; time = '1h' }" {
		t.Errorf("%q", row)
	}
	if row := records[3]; row[0] != "bob" || row[1] != "FIT" || row[3] != "0" || row[12] != "1" || row[len(row)-1] != "" {
		t.Errorf("%q", row)
	}
}

func TestPerAccountEdges(t *testing.T) {
	by := map[string]*ProcessUsage{
		"":      {Tasks: 2, IdleCPUHours: 1}, // jobs without an account
		"small": {Tasks: 1, IdleCPUHours: 1},
		"big":   {Tasks: 5, IdleCPUHours: 1, IdleMemGBHrs: 40},
		"fail":  {Tasks: 0}, // only failed jobs: nothing measured
	}
	users := map[string]map[string]bool{"": {"x": true}, "small": {"a": true, "b": true}, "big": {"a": true}}
	got := perAccount(by, users)
	if len(got) != 3 || got[0].Account != "big" || got[1].Account != "none" || got[2].Account != "small" || got[2].Users != 2 {
		t.Errorf("%+v", got)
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
