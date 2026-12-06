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

func siteRow(fields ...string) string { return strings.Join(fields, siteDelimiter) }

func TestUsageSite(t *testing.T) {
	var rows []string
	for i, u := range []string{"alice", "alice", "alice", "bob"} {
		id := string(rune('1' + i))
		rows = append(rows,
			siteRow(id, "nf-NF_SORT_(s"+id+")", u, "COMPLETED", "0:0", "32G", "08:00:00", "00:30:00", "", "8", "00:30:00"),
			siteRow(id+".batch", "batch", "", "COMPLETED", "0:0", "", "", "00:30:00", "2G", "8", "00:30:00"))
	}
	rows = append(rows,
		siteRow("9", "nf-FIT_(a)", "bob", "OUT_OF_MEMORY", "0:125", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00"),
		siteRow("10", "interactive", "carol", "COMPLETED", "0:0", "4G", "01:00:00", "00:05:00", "", "1", "00:05:00"),
		"sacct: warning: something")
	var args []string
	run := func(_ time.Duration, name string, a ...string) (string, error) {
		args = append([]string{name}, a...)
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
		"By user:",
		"// for alice\nprocess {\n    withName: 'NF[_:]SORT' { cpus = 2; memory = '3 GB'; time = '1h' }\n}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "carol") || strings.Contains(text, "// for bob") {
		t.Errorf("only Nextflow jobs, and suggestions only with enough tasks:\n%s", text)
	}
	if !slices.Contains(args, "--allusers") || !slices.Contains(args, "now-7days") {
		t.Errorf("sacct %q", args)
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
	if len(r.Users) != 2 || r.Users[0].User != "alice" || r.Users[0].Tasks != 3 || r.OnlyCaller != "" {
		t.Errorf("%+v", r.Users)
	}
	if p := r.Processes[0]; p.User != "alice" || p.Selector != "NF[_:]SORT" || p.PeakMB != 2048 {
		t.Errorf("%+v", p)
	}
}
