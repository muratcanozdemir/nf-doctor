package preflight

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A selector that matches nothing is not an error to Nextflow, so a misspelled
// one leaves the process with its old settings. Nextflow warns about withName,
// not about withLabel. Only selectors written in the user's own files are
// reported: pipelines such as nf-core's configure processes a run does not
// include.

var (
	selectorKey    = regexp.MustCompile(`^process\..*?'with(Label|Name):([^']+)'`)
	unmatchedName  = regexp.MustCompile(`There's no process matching config selector: (.+?)(?: -- Did you mean: (.+)\?)?\s*$`)
	literalLabel   = regexp.MustCompile(`(?m)(?:^|[{;])[ \t]*label[ \t]+(?:'([^'\n]*)'|"([^"\n]*)")`)
	computedLabel  = regexp.MustCompile(`(?m)(?:^|[{;])[ \t]*label[ \t]+[A-Za-z_(]`)
	includedModule = regexp.MustCompile(`\bfrom[ \t]+['"](\.{1,2}/[^'"\n]+)['"]`)
	quoted         = regexp.MustCompile(`'([^']*)'`)
)

// checkSelectors warns about selectors of the user's files that match nothing.
// log is the dry run's log.
func checkSelectors(o Options, config map[string]string, log string, report func(string, string)) {
	yours := writtenSelectors(o)

	for line := range strings.SplitSeq(log, "\n") {
		m := unmatchedName.FindStringSubmatch(line)
		if m != nil && yours("Name", m[1]) {
			report("WARN", unmatched("Name", m[1], "process", m[2]))
		}
	}

	var selectors []string
	for key := range maps.Keys(config) {
		m := selectorKey.FindStringSubmatch(key)
		if m != nil && m[1] == "Label" && yours("Label", m[2]) && !slices.Contains(selectors, m[2]) {
			selectors = append(selectors, m[2])
		}
	}
	if len(selectors) == 0 {
		return
	}
	labels, ok := pipelineLabels(pipelineDir(o.Pipeline), config)
	if !ok {
		report("INFO", "withLabel selectors were not checked: the labels of the pipeline's processes cannot be read from its sources")
		return
	}
	slices.Sort(selectors)
	for _, selector := range selectors {
		// As Nextflow: the whole label must match; "!" negates.
		re, err := regexp.Compile(`^(?:` + selector + `)$`)
		if strings.HasPrefix(selector, "!") || err != nil || slices.ContainsFunc(labels, re.MatchString) {
			continue
		}
		report("WARN", unmatched("Label", selector, "label of any process", closest(selector, labels)))
	}
}

// writtenSelectors reports whether a selector is written in the user's files.
func writtenSelectors(o Options) func(kind, selector string) bool {
	var own strings.Builder
	for _, file := range append([]string{"nextflow.config"}, o.Configs...) {
		data, err := os.ReadFile(file)
		if err == nil {
			own.Write(data)
			own.WriteByte('\n')
		}
	}
	return func(kind, selector string) bool {
		return regexp.MustCompile(`with` + kind + `[ \t]*:[ \t]*['"]?` + regexp.QuoteMeta(selector) + `(?:['"{\s]|$)`).MatchString(own.String())
	}
}

func unmatched(kind, selector, what, meant string) string {
	msg := fmt.Sprintf("with%s: %s matches no %s, so its settings are never used", kind, selector, what)
	if meant != "" {
		msg += ". Did you mean " + meant + "?"
	}
	return msg
}

// pipelineDir is where the pipeline's sources are, or "" if not known: a local
// script or directory, or a repository Nextflow has pulled.
func pipelineDir(pipeline string) string {
	if info, err := os.Stat(pipeline); err == nil {
		if info.IsDir() {
			return pipeline
		}
		return filepath.Dir(pipeline)
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(pipeline, "/"), ".git"), "/")
	if len(parts) < 2 || assetsDir() == "" {
		return ""
	}
	dir := filepath.Join(assetsDir(), parts[len(parts)-2], parts[len(parts)-1])
	if _, err := os.Stat(dir); err != nil {
		return ""
	}
	return dir
}

// pipelineLabels collects the labels written in the pipeline's scripts, in the
// modules they include from elsewhere, and in configuration. It reports false
// when it cannot be sure it has them all.
func pipelineLabels(dir string, config map[string]string) ([]string, bool) {
	if dir == "" {
		return nil, false
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "work"):
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(path, ".nf"):
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	if err != nil || len(files) == 0 {
		return nil, false
	}
	var labels []string
	// files grows as includes lead outside dir.
	for i := 0; i < len(files); i++ {
		data, err := os.ReadFile(files[i])
		if err != nil || computedLabel.Match(data) {
			return nil, false
		}
		for _, m := range literalLabel.FindAllStringSubmatch(string(data), -1) {
			label := m[1] + m[2]
			if strings.Contains(label, "$") {
				return nil, false
			}
			labels = append(labels, label)
		}
		for _, m := range includedModule.FindAllStringSubmatch(string(data), -1) {
			module := filepath.Join(filepath.Dir(files[i]), m[1])
			if info, err := os.Stat(module); err == nil && info.IsDir() {
				module = filepath.Join(module, "main.nf")
			} else if !strings.HasSuffix(module, ".nf") {
				module += ".nf"
			}
			if _, err := os.Stat(module); err != nil {
				return nil, false
			}
			if !slices.Contains(files, module) {
				files = append(files, module)
			}
		}
	}
	for key, value := range config {
		if strings.HasPrefix(key, "process.") && strings.HasSuffix(key, ".label") {
			// Flat configuration has lost the quotes around a single string.
			if m := quoted.FindAllStringSubmatch(value, -1); m != nil {
				for _, q := range m {
					labels = append(labels, q[1])
				}
			} else {
				labels = append(labels, value)
			}
		}
	}
	slices.Sort(labels)
	return slices.Compact(labels), true
}

// closest is the candidate within two edits of word, or "".
func closest(word string, candidates []string) string {
	best, distance := "", 3
	for _, c := range candidates {
		if d := editDistance(word, c); d < distance {
			best, distance = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		previous := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := previous
			if a[i-1] != b[j-1] {
				cost++
			}
			previous = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}
