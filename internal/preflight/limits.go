package preflight

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/slurm"
)

// largest is the most a single job can get in a set of partitions.
type largest struct {
	cpus    int
	memMB   int64
	seconds int // 0 for no limit
	limit   string
}

// largestNode reads the biggest node and the longest time limit of the
// partitions from sinfo, one line per node and partition.
func largestNode(partitions []string, run command.Runner) (largest, error) {
	out, err := run(30*time.Second, "sinfo", "--noheader", "--Node", "--partition="+strings.Join(partitions, ","), "--format=%c|%m|%l")
	if err != nil {
		return largest{}, fmt.Errorf("%s", command.OneLine(out, err))
	}
	var l largest
	unlimited := false
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 3 {
			continue
		}
		cpus, _ := strconv.Atoi(strings.TrimRight(f[0], "+"))
		mem, _ := strconv.ParseInt(strings.TrimRight(f[1], "+"), 10, 64)
		l.cpus = max(l.cpus, cpus)
		l.memMB = max(l.memMB, mem)
		if f[2] == "infinite" || f[2] == "UNLIMITED" {
			unlimited = true
		} else if s, ok := slurm.Seconds(f[2]); ok && s > l.seconds {
			l.seconds, l.limit = s, f[2]
		}
	}
	if unlimited {
		l.seconds, l.limit = 0, ""
	}
	if l.cpus == 0 || l.memMB == 0 {
		return l, fmt.Errorf("sinfo reported no node sizes: %q", out)
	}
	return l, nil
}

// limitEntry reads one entry of a flattened map such as
// [cpus:4, memory:'15 GB', time:'1h'].
var limitEntry = regexp.MustCompile(`(\w+)\s*:\s*(?:'([^']*)'|"([^"]*)"|([^,\]]+))`)

func parseLimits(value string) map[string]string {
	limits := map[string]string{}
	for _, m := range limitEntry.FindAllStringSubmatch(value, -1) {
		limits[m[1]] = strings.TrimSpace(m[2] + m[3] + m[4])
	}
	return limits
}

// checkLimits compares process.resourceLimits with the partitions' largest
// node. Nextflow caps each request at the limits, so limits above the largest
// node let a request grow, on retry, to one Slurm refuses; limits far below it
// make tasks fail that the cluster could run.
func checkLimits(config map[string]string, partitions []string, run command.Runner, report func(string, string)) {
	l, err := largestNode(partitions, run)
	if err != nil {
		report("WARN", "could not read node sizes: "+err.Error())
		return
	}
	where := "partition " + partitions[0]
	if len(partitions) > 1 {
		where = "partitions " + strings.Join(partitions, ", ")
	}
	limitTime, timeDesc := "", "no time limit"
	if l.limit != "" {
		limitTime = slurm.FormatSeconds(l.seconds)
		timeDesc = "time limit " + limitTime
	}
	fit := fmt.Sprintf("process.resourceLimits = [cpus: %d, memory: '%d GB', time: '%s']", l.cpus, l.memMB/1024, nextflowTimeOf(l.seconds))
	if l.seconds == 0 {
		fit = fmt.Sprintf("process.resourceLimits = [cpus: %d, memory: '%d GB']", l.cpus, l.memMB/1024)
	}
	value, set := config["process.resourceLimits"]
	if !set {
		report("WARN", fmt.Sprintf("process.resourceLimits is not set, so a request that grows on retry past the largest node "+
			"(%d CPUs, %s, %s in %s) is refused instead of capped. Set: %s",
			l.cpus, slurm.HumanMB(float64(l.memMB)), timeDesc, where, fit))
		return
	}
	limits := parseLimits(value)
	var above, below []string
	if s, ok := limits["cpus"]; ok {
		if n, err := strconv.Atoi(s); err == nil {
			switch {
			case n > l.cpus:
				above = append(above, fmt.Sprintf("%d CPUs, the largest node has %d", n, l.cpus))
			case 4*n <= l.cpus:
				below = append(below, fmt.Sprintf("%d CPUs, the largest node has %d", n, l.cpus))
			}
		}
	}
	if s, ok := limits["memory"]; ok {
		if mb, ok := nextflowMemoryMB(s); ok && mb > 0 {
			switch {
			case mb > l.memMB:
				above = append(above, fmt.Sprintf("%s of memory, the largest node has %s", s, slurm.HumanMB(float64(l.memMB))))
			case 4*mb <= l.memMB:
				below = append(below, fmt.Sprintf("%s of memory, the largest node has %s", s, slurm.HumanMB(float64(l.memMB))))
			}
		}
	}
	if s, ok := limits["time"]; ok && l.seconds > 0 {
		if d, ok := nextflowDuration(s); ok && d != "" {
			if secs, ok := slurm.Seconds(d); ok {
				switch {
				case secs > l.seconds:
					above = append(above, fmt.Sprintf("time %s, the longest limit is %s", s, limitTime))
				case 4*secs <= l.seconds:
					below = append(below, fmt.Sprintf("time %s, the longest limit is %s", s, limitTime))
				}
			}
		}
	}
	if len(above) > 0 {
		report("WARN", fmt.Sprintf("process.resourceLimits allow more than %s offers (%s): a request between the two is refused, not capped. Set: %s",
			where, strings.Join(above, "; "), fit))
	}
	if len(below) > 0 {
		report("INFO", fmt.Sprintf("process.resourceLimits are well below what %s offers (%s): tasks that need more fail instead of using it",
			where, strings.Join(below, "; ")))
	}
	if len(above) == 0 && len(below) == 0 {
		report("OK", fmt.Sprintf("process.resourceLimits fit %s (%s)", where, value))
	}
}

// nextflowTimeOf writes seconds as a Nextflow duration.
func nextflowTimeOf(s int) string {
	switch {
	case s%86400 == 0:
		return fmt.Sprintf("%dd", s/86400)
	case s%3600 == 0:
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dm", s/60)
}

// checkProfile warns about a test profile: nf-core test profiles name
// themselves in params.config_profile_name, cap resources and use test data.
func checkProfile(config map[string]string, report func(string, string)) {
	name := config["params.config_profile_name"]
	if strings.Contains(strings.ToLower(name), "test") {
		report("WARN", fmt.Sprintf("a test profile is active (params.config_profile_name = '%s'): it runs on test data, "+
			"often with small resource limits. Leave it out of a production run.", name))
	}
}

// stagedInputs lists what the dry run's tasks linked to outside its work
// directory: the run's local input files.
func stagedInputs(work string) []string {
	var local []string
	seen := map[string]bool{}
	_ = filepath.WalkDir(work, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a directory that vanished or cannot be read: skip it
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return nil
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		target = filepath.Clean(target)
		if target != work && !strings.HasPrefix(target, work+string(filepath.Separator)) && !seen[target] {
			seen[target] = true
			local = append(local, target)
		}
		return nil
	})
	slices.Sort(local)
	return local
}

// maxInputs bounds the list the probe checks, which it reads line by line.
const maxInputs = 20000

// writeInputs writes the dry run's local inputs for the probe to check from a
// compute node. It returns the list's path, or "".
func writeInputs(dir string, report func(string, string)) string {
	local := stagedInputs(filepath.Join(dir, "work"))
	if len(local) == 0 {
		return ""
	}
	if len(local) > maxInputs {
		report("INFO", fmt.Sprintf("the dry run staged %d local input files; checking the first %d from a compute node", len(local), maxInputs))
		local = local[:maxInputs]
	} else {
		report("INFO", fmt.Sprintf("the dry run staged %d local input file(s); each partition's probe checks it can read them", len(local)))
	}
	path := filepath.Join(dir, "inputs.txt")
	if err := os.WriteFile(path, []byte(strings.Join(local, "\n")+"\n"), 0o600); err != nil {
		report("WARN", "could not write the input list: "+err.Error())
		return ""
	}
	return path
}
