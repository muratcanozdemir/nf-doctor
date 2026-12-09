package preflight

import (
	"os"
	"strings"
	"testing"
)

func TestCheckUnreadConfigs(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, text := range map[string]string{
		"nextflow.config": "includeConfig 'included.config'\n",
		"included.config": "", "given.config": "", "custom.config": "process.cpus = 2\n",
	} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	checkUnreadConfigs(Options{Configs: []string{"./given.config"}}, func(level, msg string) { got = append(got, level+" "+msg) })
	if len(got) != 2 || !strings.HasPrefix(got[0], "WARN custom.config is in the launch directory") || !strings.Contains(got[1], "-c custom.config") {
		t.Errorf("got %q", got)
	}
}
