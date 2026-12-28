package explain

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The shapes of Nextflow 25.10.0's log, as captured on the dev cluster.
func TestStopReason(t *testing.T) {
	const at = "Dec-08 13:00:00.000 [main] "
	for _, c := range []struct{ log, task, message string }{
		{at + "ERROR nextflow.processor.TaskProcessor - Error executing process > 'T'\n\nCaused by:\n  Missing output file(s) `a` expected by process `T`\n\n", "T", "Missing output file(s)"},
		{at + "ERROR n.processor.TaskPollingMonitor - Unexpected error while finalizing task 'T' - cause: Failed to create publish directory: /proc/nope\n", "T", "Failed to create publish directory"},
		{at + "ERROR nextflow.cli.Launcher - Unable to parse config file: '/x/nextflow.config'\n\n", "", "Unable to parse config"},
		{at + "ERROR nextflow.cli.Launcher - Unable to parse config file: '/x/c'\n\n  Cannot read config file include: https://x/a\n\n", "", "Cannot read config file include: https://x/a"},
		{at + "ERROR nextflow.cli.Launcher - Unable to parse config file: '/x/c'\n\n  Cannot read config file include: https://x/a\nCaused by: javax.net.ssl.SSLHandshakeException: PKIX path building failed: x\n", "", "https://x/a (PKIX path building failed)"},
		{at + "ERROR nextflow.cli.Launcher - @unknown\nnextflow.exception.WorkflowScriptErrorException: Missing required parameter: --input\n", "", "Missing required parameter"},
		{at + "ERROR nextflow.cli.Launcher - /no/such.fa\njava.nio.file.NoSuchFileException: /no/such.fa\n", "", "No such file or directory: /no/such.fa"},
		{at + "ERROR nextflow.extension.OperatorImpl - @unknown\nnextflow.exception.WorkflowScriptErrorException: bad content\n", "", "bad content"},
		{at + "DEBUG nextflow.cli.Launcher - Operation aborted\nnextflow.exception.AbortOperationException: Unknown configuration profile: 'nope'\n", "", "Unknown configuration profile"},
		// A hook that fails after the run does not stop it.
		{at + "ERROR nextflow.script.WorkflowMetadata - Failed to invoke `workflow.onComplete` event handler\n", "", ""},
		{at + "DEBUG nextflow.script.ScriptRunner - > Execution complete -- Goodbye\n", "", ""},
	} {
		task, message := stopReason(c.log)
		if task != c.task || !strings.Contains(message, c.message) || (c.message == "") != (message == "") {
			t.Errorf("%q: got %q, %q", c.log, task, message)
		}
	}
}

func TestStopProblemLeavesTaskFailuresToTheirJobs(t *testing.T) {
	for _, msg := range []string{"", "Process `T` terminated with an error exit status (1)", "Failed to submit process to grid scheduler for execution"} {
		if p, ok := stopProblem(runLog{stopMessage: msg}, "x"); ok {
			t.Errorf("%q: %+v", msg, p)
		}
	}
}

func TestTaskAdviceLeavesNotExecutableAlone(t *testing.T) {
	for exit, want := range map[string]string{"1": "refused access", "126": "could not be executed", "127": "not found"} {
		dir := t.TempDir()
		for name, text := range map[string]string{".exitcode": exit, ".command.err": "./f: Permission denied\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		log := filepath.Join(t.TempDir(), "run.log")
		line := "x [SLURM] submitted process T > jobId: 5; workDir: " + dir + "\n"
		if err := os.WriteFile(log, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := Analyze(log, func(_ time.Duration, _ string, _ ...string) (string, error) {
			return "5|FAILED|" + exit + ":0|1G|01:00:00|00:00:01|n1|x||1|00:00:01|" + dir, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Failures) != 1 || !strings.Contains(r.Failures[0].Cause, want) {
			t.Errorf("exit %s: %+v", exit, r.Failures)
		}
	}
}

// Lines as Nextflow 25.10.0 wrote them.
func TestPublishWarningsAndOptions(t *testing.T) {
	log := parseLog(`Dec-09 02:48:22.880 [main] DEBUG nextflow.cli.Launcher - $> nextflow run main.nf -c mine.config --profile test --resume
Dec-09 02:49:05.197 [PublishDir-1] DEBUG nextflow.processor.PublishDir - Failed to publish file: /w/o.txt; to: /ro/o.txt [copy] -- attempt: 4; reason: /ro/o.txt
Dec-09 02:49:05.198 [PublishDir-1] WARN  nextflow.processor.PublishDir - Failed to publish file: /w/o.txt; to: /ro/o.txt [copy] -- See log file for details
`)
	if log.unpublished != 1 || log.unpublishedFirst != "/ro/o.txt" {
		t.Errorf("unpublished %d %q", log.unpublished, log.unpublishedFirst)
	}
	if !slices.Equal(log.doubleDashed, []string{"profile", "resume"}) {
		t.Errorf("double-dashed %q", log.doubleDashed)
	}
	more := parseLog("x DEBUG nextflow.cli.Launcher - $> nextflow run nf-core/rnaseq --params-file p.yaml --with-report r.html --with_x\n")
	if !slices.Equal(more.doubleDashed, []string{"params-file", "with-report"}) {
		t.Errorf("double-dashed %q", more.doubleDashed)
	}
	ok := parseLog("x DEBUG nextflow.cli.Launcher - $> nextflow run main.nf -profile test -resume --profile_name x\n")
	if ok.doubleDashed != nil {
		t.Errorf("double-dashed %q", ok.doubleDashed)
	}
}

func TestIdleRunningJob(t *testing.T) {
	for _, c := range []struct {
		name, elapsed, cpus, cpu string
		idle                     bool
	}{
		{"idle", "02:00:00", "4", "00:05:00", true},
		{"busy", "02:00:00", "4", "06:00:00", false},
		{"young", "00:10:00", "4", "00:00:05", false},
		{"sstat gives nothing", "02:00:00", "4", "", false},
	} {
		dir := t.TempDir()
		log := filepath.Join(t.TempDir(), "run.log")
		line := "x [SLURM] submitted process T > jobId: 5; workDir: " + dir + "\n"
		if err := os.WriteFile(log, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := Analyze(log, func(_ time.Duration, name string, _ ...string) (string, error) {
			if name == "sstat" {
				if c.cpu == "" {
					return "", errors.New("sstat: not allowed")
				}
				return "5.batch|" + c.cpu, nil
			}
			return "5|RUNNING|0:0|1G|08:00:00|" + c.elapsed + "|n1|Unknown||" + c.cpus + "|00:00:00|" + dir, nil
		})
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got := len(r.Idle) == 1; got != c.idle {
			t.Errorf("%s: idle %v, want %v: %+v", c.name, got, c.idle, r.Idle)
		}
		if c.idle {
			var b strings.Builder
			r.WriteText(&b)
			if !strings.Contains(b.String(), "1.0% of the CPU time of its 4 CPU(s)") {
				t.Errorf("%s: %s", c.name, b.String())
			}
		}
	}
}

// A log can be cut off right after the error, with no newline: there is no next
// line to read.
func TestStopReasonOnLastLine(t *testing.T) {
	task, message := stopReason("ERROR nextflow.cli.Launcher - Unknown thing")
	if task != "" || message != "Unknown thing" {
		t.Errorf("stopReason = %q, %q", task, message)
	}
}
