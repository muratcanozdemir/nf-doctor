package preflight

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A setting in a selector loses to one of higher priority without any message:
// withName over withLabel, and the pipeline's own selectors are often more
// specific than the user's. The dry run shows what each process gets, so the
// user's selectors can be compared with it.

var selectorSetting = regexp.MustCompile(`^process\..*?'with(Label|Name):([^']+)'\.(cpus|memory|time|queue|clusterOptions|container)$`)

type setting struct {
	kind, selector, name, value string
	re                          *regexp.Regexp
	negated                     bool
}

func (s setting) matches(process string, labels []string) bool {
	candidates := labels
	if s.kind == "Name" {
		candidates = []string{process, process[strings.LastIndex(process, ":")+1:]}
	}
	return slices.ContainsFunc(candidates, s.re.MatchString) != s.negated
}

// literal is a setting's value in the form a request holds it, or false for
// one that cannot be compared, such as a closure.
func literal(name, value string) (string, bool) {
	switch name {
	case "cpus":
		n, err := strconv.Atoi(value)
		return strconv.Itoa(n), err == nil
	case "memory":
		mb, ok := nextflowMemoryMB(value)
		return humanMB(mb), ok && mb > 0
	case "time":
		t, ok := nextflowDuration(value)
		return t, ok && t != ""
	}
	return value, value != "" && !strings.ContainsAny(value, "{$")
}

func (r request) value(name string) string {
	switch name {
	case "cpus":
		return strconv.Itoa(r.cpus)
	case "memory":
		if r.memMB == 0 {
			return "none"
		}
		return humanMB(r.memMB)
	case "time":
		if r.time == "" {
			return "none"
		}
		return r.time
	}
	field := r.queue
	switch name {
	case "clusterOptions":
		field = r.clusterOptions
	case "container":
		field = r.container
	}
	if field == "" {
		return "none"
	}
	return field
}

// maxOverridden is how many processes are named for one setting.
const maxOverridden = 3

// checkOverridden warns about a setting of the user's selectors that a process
// they match did not get.
func checkOverridden(o Options, config map[string]string, d dryRun, report func(string, string)) {
	yours := writtenSelectors(o)
	var settings []setting
	for _, key := range slices.Sorted(maps.Keys(config)) {
		m := selectorSetting.FindStringSubmatch(key)
		if m == nil || !yours(m[1], m[2]) {
			continue
		}
		pattern, negated := strings.CutPrefix(m[2], "!")
		re, err := regexp.Compile(`^(?:` + pattern + `)$`)
		value, ok := literal(m[3], config[key])
		if err == nil && ok {
			settings = append(settings, setting{m[1], m[2], m[3], value, re, negated})
		}
	}
	found := false
	for _, s := range settings {
		var lost []string
		for _, process := range slices.Sorted(maps.Keys(d.requests)) {
			labels := d.labels[process]
			if len(d.requests[process]) == 0 || !s.matches(process, labels) {
				continue
			}
			got := d.requests[process][0].value(s.name)
			// Another of the user's own selectors winning is what they wrote.
			if got == s.value || slices.ContainsFunc(settings, func(other setting) bool {
				return other.name == s.name && other.value == got && other.matches(process, labels)
			}) {
				continue
			}
			lost = append(lost, process+" gets "+got)
		}
		if len(lost) == 0 {
			continue
		}
		if len(lost) > maxOverridden {
			lost = append(lost[:maxOverridden], fmt.Sprintf("and %d more", len(lost)-maxOverridden))
		}
		found = true
		report("WARN", fmt.Sprintf("with%s: %s sets %s = %s, but %s", s.kind, s.selector, s.name, s.value, strings.Join(lost, ", ")))
	}
	if found {
		report("FIX", "A setting of higher priority wins: withName over withLabel, then the one read last. Set it in a withName: selector with the process's name in a file given with -c; process.resourceLimits also lowers requests.")
	}
}
