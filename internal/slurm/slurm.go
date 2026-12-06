// Package slurm parses the units Slurm prints.
package slurm

import (
	"fmt"
	"strconv"
	"strings"
)

// Seconds parses Slurm's time syntax: M, M:S, H:M:S, D-H, D-H:M, D-H:M:S.
// It also accepts the fractional seconds sacct prints for short jobs.
func Seconds(s string) (int, bool) {
	days, rest, hasDays := strings.Cut(s, "-")
	if !hasDays {
		days, rest = "0", s
	}
	d, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	var n []int
	for part := range strings.SplitSeq(rest, ":") {
		part, _, _ = strings.Cut(part, ".")
		v, err := strconv.Atoi(part)
		if err != nil {
			return 0, false
		}
		n = append(n, v)
	}
	if len(n) > 3 {
		return 0, false
	}
	var h, m, sec int
	switch {
	case hasDays:
		n = append(n, 0, 0)
		h, m, sec = n[0], n[1], n[2]
	case len(n) == 1:
		m = n[0]
	case len(n) == 2:
		m, sec = n[0], n[1]
	default:
		h, m, sec = n[0], n[1], n[2]
	}
	return ((d*24+h)*60+m)*60 + sec, true
}

// FormatSeconds writes seconds in Slurm's D-HH:MM:SS syntax.
func FormatSeconds(secs int) string {
	return fmt.Sprintf("%d-%02d:%02d:%02d", secs/86400, secs%86400/3600, secs%3600/60, secs%60)
}

// MB parses a size such as "300M", "1G", "261496K" or "4000Mn" into megabytes.
// A number without a unit is in megabytes, as in --mem.
func MB(s string) (float64, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "nc") // per node, per CPU
	if s == "" {
		return 0, false
	}
	unit := 1.0
	switch s[len(s)-1] {
	case 'K':
		unit = 1.0 / 1024
	case 'M':
	case 'G':
		unit = 1024
	case 'T':
		unit = 1024 * 1024
	default:
		v, err := strconv.ParseFloat(s, 64)
		return v, err == nil
	}
	v, err := strconv.ParseFloat(s[:len(s)-1], 64)
	return v * unit, err == nil
}

// HumanMB writes megabytes the way people read them.
func HumanMB(mb float64) string {
	switch {
	case mb >= 1024:
		return strconv.FormatFloat(mb/1024, 'f', 1, 64) + " GB"
	case mb >= 1:
		return strconv.FormatFloat(mb, 'f', 0, 64) + " MB"
	}
	return strconv.FormatFloat(mb*1024, 'f', 0, 64) + " KB"
}
