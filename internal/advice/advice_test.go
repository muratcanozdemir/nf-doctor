package advice

import (
	"strings"
	"testing"
)

func TestRules(t *testing.T) {
	for _, c := range []struct {
		match   func(string) (Advice, bool)
		message string
		cause   string
	}{
		// As Slurm 23.11 on the dev cluster printed them.
		{Sbatch, "allocation failure: Invalid account or account/partition combination specified", "the account"},
		{Sbatch, "allocation failure: Invalid qos specification", "the QOS"},
		{Sbatch, "sbatch: error: invalid partition specified: nosuch", "partition does not exist"},
		{Sbatch, "allocation failure: Invalid feature specification", "node feature"},
		{Sbatch, "sbatch: error: Invalid generic resource (gres) specification", "generic resource"},
		{Sbatch, "allocation failure: Requested node configuration is not available", "large enough"},
		{Sbatch, "sbatch: fatal: --mem, --mem-per-cpu, and --mem-per-gpu are mutually exclusive.", "Two memory options"},
		// As reported in public threads.
		{Sbatch, "sbatch: error: Account specification required, but not provided", "needs one"},
		{Sbatch, "sbatch: error: ClusterName needs to be specified", "not configured"},
		{Sbatch, "Batch job submission failed: Job violates accounting/QOS policy", "over a limit"},
		{Sbatch, "QOSMaxWallDurationPerJobLimit", "over a limit"},
		// As Nextflow 25.10.0 printed them.
		{Nextflow, "Unknown configuration profile: 'nope'", "no profile"},
		{Nextflow, "Unable to parse config file: '/x/nextflow.config'", "syntax error"},
		{Nextflow, "A process named 'T' is already defined or included in script: main.nf", "twice"},
		{Nextflow, "No such variable: ch_report", "not set"},
		{Nextflow, "Missing output file(s) `never.txt` expected by process `T`", "did not write"},
		{Nextflow, "Path value cannot be null", "empty value"},
		{Nextflow, "Can't stage file https://nonexistent.invalid/a.txt -- reason: nonexistent.invalid", "fetch an input"},
		{Nextflow, "Failed to create publish directory: /proc/nope", "publish directory"},
		{Nextflow, "No such file or directory: /shared/alice/no-such.fa", "does not exist"},
		{Nextflow, "Can't stage file https://localhost:8443/a.txt -- reason: (certificate_unknown) PKIX path building failed: sun.security", "TLS"},
		{Nextflow, "Cannot read config file include: https://x/a.config (PKIX path building failed)", "TLS"},
		{Nextflow, "Cannot read config file include: https://x/a.config", "included configuration"},
		// As Docker 29.1.3 printed it.
		{Task, "failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct", "Docker"},
		// As reported.
		{Nextflow, "Could not load nf-core/config profiles", "institutional"},
		{Nextflow, "ERROR ~ Validation of pipeline parameters failed!", "rejected a parameter"},
		{Task, ".command.sh: line 2: /proc/version: Permission denied", "refused access"},
		{Task, "write error: No space left on device", "filled up"},
		{Task, "cp: Disk quota exceeded", "quota"},
		{Task, "Cannot connect to the Docker daemon at unix:///var/run/docker.sock", "Docker"},
		{Task, "FATAL:   container creation failed: mount hook function failure", "set up the container"},
		{Task, "Exception in thread \"main\" java.lang.OutOfMemoryError: Java heap space", "Java"},
		{Task, ".command.sh: line 3: 12 Illegal instruction (core dumped)", "CPU instructions"},
		{Task, "touch: cannot touch '/opt/x': Read-only file system", "read-only"},
		// The last matching line is the closest to the failure.
		{Task, "mkdir: Permission denied\nwrite: No space left on device\ndone", "filled up"},
	} {
		a, ok := c.match(c.message)
		if !ok || !strings.Contains(a.Cause, c.cause) || a.Fix == "" {
			t.Errorf("%q: %+v %v", c.message, a, ok)
		}
		if strings.Contains(a.Fix, "task.attempt") {
			t.Errorf("%q: a fix suggests growing on retry", c.message)
		}
	}
	for _, match := range []func(string) (Advice, bool){Sbatch, Nextflow, Task} {
		if a, ok := match("all is well"); ok {
			t.Errorf("matched nothing wrong: %+v", a)
		}
	}
}

// Each message is as people posted it.
func TestMessagesFromThreads(t *testing.T) {
	for _, c := range []struct {
		explain func(string) (Advice, bool)
		message string
		cause   string
	}{
		{Nextflow, "Process `SVDB_MERGE` input file name collision -- There are multiple input files", "same name"},
		{Nextflow, "Unable to acquire lock on session with ID 3a2485f9-35c8-4380-9288-2f7a15d1c93b", "session"},
		{Nextflow, "Unknown config attribute `process.withName:SENTIEON_DEDUP.umi_tag`", "does not exist"},
		{Nextflow, "Remote resource not found: https://api.github.com/repos/nf-core/rna-seq/contents/main.nf?ref=3.17.0", "no such revision"},
		{Task, "ln: failed to create symbolic link 'a.txt': Operation not supported", "symbolic links"},
		{Task, "ln: failed to create symbolic link 'primary-f0-r6-c1-z0.tiff': File exists", "same name"},
		{Task, "error: the argument '--poly_a' cannot be used multiple times", "twice"},
		{Task, "UnicodeDecodeError: 'utf-8' codec can't decode byte 0x8b in position 1: invalid start byte", "gzip"},
		{Task, "ModuleNotFoundError: No module named 'my_model'", "Python module"},
		{Task, "spades.py: Cannot allocate memory", "memory"},
		{Command, ".command.sh: line 2: ./s.sh: cannot execute: required file not found", "line endings"},
		{Command, "bwa: error while loading shared libraries: libz.so.1: cannot open shared object file", "library"},
		{Command, "/bin/bash: /bin/bash: cannot execute binary file", "architecture"},
		{Command, ".command.sh: line 2: $'\\r': command not found", "line endings"},
		{Command, "/usr/bin/env: 'python\\r': No such file or directory", "line endings"},
		{Command, "/usr/bin/env: ‘bash\\r’: No such file or directory", "line endings"},
		// As copied from a terminal, where the carriage return hid the name.
		{Command, "': No such file or directory", "line endings"},
	} {
		a, ok := c.explain(c.message)
		if !ok || !strings.Contains(a.Cause, c.cause) {
			t.Errorf("%q: got %v %q, want a cause with %q", c.message, ok, a.Cause, c.cause)
		}
	}
	if a, ok := Command("foo: command not found"); ok {
		t.Errorf("a missing command is not %q", a.Cause)
	}
}
