package preflight

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// version is a Nextflow version, as 25.10.0. Edge releases (25.09.1-edge)
// are ordered among the others by their numbers.
type version [3]int

var nextflowVersion = regexp.MustCompile(`version (\d+)\.(\d+)\.(\d+)`)

func parseVersion(out string) (version, bool) {
	m := nextflowVersion.FindStringSubmatch(out)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func (v version) before(o version) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

// String writes the month with two digits, as Nextflow does: 25.04.8.
func (v version) String() string { return fmt.Sprintf("%d.%02d.%d", v[0], v[1], v[2]) }

// knownBug is a Nextflow defect that a run with some configuration hits.
// Each is listed in docs/preflight.md, and was confirmed on the version range
// given, from Nextflow's changelog and issue, and where it touches preflight,
// on the test cluster.
type knownBug struct {
	issue     int
	from, fix version // affected: from <= v < fix
	applies   func(config map[string]string) bool
	status    string
	message   string
}

var knownBugList = []knownBug{
	{
		issue: 6517, from: version{25, 10, 0}, fix: version{25, 10, 1},
		applies: func(c map[string]string) bool {
			return c["apptainer.enabled"] == "true" && c["apptainer.pullTimeout"] == ""
		},
		status:  "FAIL",
		message: "Nextflow %s crashes when pulling an image unless apptainer.pullTimeout is set. Upgrade to 25.10.1 or later, or set apptainer.pullTimeout = '20 min'.",
	},
	{
		// Seen on 24.10.4 with the dry run: "Cannot invoke method clone() on
		// null object" for a process without a stub. Since 24.09.1-edge.
		issue: 5456, from: version{24, 9, 1}, fix: version{24, 10, 5},
		applies: func(map[string]string) bool { return true },
		status:  "WARN",
		message: "Nextflow %s stops a stub run at the first process without a stub, so the dry run below may not get far. Upgrade to 24.10.5 or later.",
	},
	{
		// Fixed in 23.09.0-edge: queueSize = 0, no limit, fell back to the default.
		issue: 4228, from: version{0, 0, 0}, fix: version{23, 9, 0},
		applies: func(c map[string]string) bool {
			return c["executor.queueSize"] == "0" || c["executor.$slurm.queueSize"] == "0"
		},
		status:  "INFO",
		message: "Nextflow %s ignores executor.queueSize = 0 (no limit) and queues up to 100 tasks at once. Upgrade to 23.10.0 or later for no limit.",
	},
}

// knownBugs reports the Nextflow defects that this configuration would
// trigger, and returns the version of Nextflow, if it could be read.
func knownBugs(config map[string]string, run command.Runner, report func(string, string)) (version, bool) {
	out, err := run(time.Minute, "nextflow", "-version")
	v, ok := parseVersion(out)
	if err != nil || !ok {
		report("WARN", "could not read the Nextflow version, so known bugs are not checked: "+command.OneLine(out, err))
		return version{}, false
	}
	for _, b := range knownBugList {
		if !v.before(b.from) && v.before(b.fix) && b.applies(config) {
			report(b.status, fmt.Sprintf(b.message, v)+fmt.Sprintf(" (nextflow-io/nextflow#%d)", b.issue))
		}
	}
	return v, true
}
