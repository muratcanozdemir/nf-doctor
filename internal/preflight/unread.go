package preflight

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Nextflow reads nextflow.config of the launch directory and the files given
// with -c; a custom.config lying beside them is ignored without a message, and
// the run goes on with the pipeline's own settings.

// checkUnreadConfigs warns about configuration files in the launch directory
// that the run does not read.
func checkUnreadConfigs(o Options, report func(string, string)) {
	files, _ := filepath.Glob("*.config")
	read := []string{"nextflow.config"}
	var text strings.Builder
	for _, f := range append(slices.Clone(o.Configs), "nextflow.config") {
		if data, err := os.ReadFile(f); err == nil {
			text.Write(data)
			text.WriteByte('\n')
		}
		read = append(read, filepath.Base(f))
	}
	for _, f := range files {
		if slices.Contains(read, f) || strings.Contains(text.String(), f) {
			continue
		}
		report("WARN", f+" is in the launch directory but Nextflow does not read it: only nextflow.config and files given with -c are")
		report("FIX", "Pass it with -c "+f+" (preflight takes -c too), or include it from nextflow.config with includeConfig '"+f+"'.")
	}
}
