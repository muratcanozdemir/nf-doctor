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
		{Nextflow, "No such variable: ch_report", "does not exist at that point"},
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
		{Nextflow, "Project `nf-core/nascent` is currently stuck on revision: main -- you need to explicitly specify a revision", "asked for none"},
		{Nextflow, "ERROR ~ Cannot find version for nf-schema plugin -- plugin versions MUST be specified in offline mode", "cannot fetch the plugins"},
		{Nextflow, "Process requirement exceeds available CPUs -- req: 164; avail: 112", "more than the machine"},
		{Nextflow, "ERROR ~ Path string cannot be empty", "is a plain string"},
		{Nextflow, "Not a valid path value type: groovyx.gpars.dataflow.DataflowBroadcast", "is a plain string"},
		{Nextflow, "ERROR ~ Cannot get property 'baseName' on null object", "never set"},
		{Nextflow, "A DataflowVariable can only be assigned once. Use bind() to allow for equal values to be passed", "two different values"},
		{Nextflow, "Missing process or function demo()", "cannot find"},
		{Nextflow, "Variable `dbsnp` already defined in the process scope @ line 26, column 29.", "declared twice"},
		{Nextflow, "UnsupportedClassVersionError: nextflow/lsp/NextflowLanguageServer has been compiled by a more recent version", "newer Java"},
		{Nextflow, "ERROR ~ The `-entry` option is not supported with the strict syntax", "no -entry"},
		{Nextflow, "Process exceeded running time limit (8h)", "time directive"},
		{Task, "RuntimeError: CUDA error: CUDA-capable device(s) is/are busy or unavailable", "GPU"},
		{Command, "/bin/bash: /usr/bin/ls: Argument list too long", "too many files"},
		{Task, "samtools: Too many open files", "open files"},
		{Task, "tar: .: Stale file handle", "network filesystem"},
		{Command, ".command.sh: line 8: gghist.R: command not found", "PATH"},
		{Task, "gzip: stdin: unexpected end of file", "cut short"},
		{Task, "[E::bgzf_read] EOF marker is absent. The input is probably truncated", "cut short"},
		{Task, "Read data length does not match expected size - bytes read: 4093", "cut short"},
		{Task, "EXITING because of FATAL ERROR: Genome version: 2.7.4a is INCOMPATIBLE with running STAR version: 2.7.11b", "STAR index"},
		{Task, "bwa: /lib/x86_64-linux-gnu/libc.so.6: version `GLIBC_2.34' not found", "C library"},
		{Task, "Input files reference and reads have incompatible contigs: No overlapping contigs found.", "same contigs"},
		{Nextflow, "ERROR ~ Script compilation error\n - file : main.nf", "syntax error"},
		{Nextflow, "ERROR ~ Cannot read write-only property: from", "DSL1"},
		{Nextflow, "ERROR ~ Invalid method invocation `call` with arguments: [barcode01, [HS8]] (java.util.ArrayList) on QC type", "different number"},
		{Nextflow, "Process `T` declares 2 input channels but 1 were specified", "different number"},
		{Nextflow, "Exception: Unknown process directive: `path`", "not a directive"},
		{Nextflow, "ERROR ~ Unknown method invocation `split` on UnixPath type", "method"},
		{Nextflow, "Process `X` has been already used -- If you need to reuse the same component include it with a different name", "twice"},
		{Nextflow, "Access to undefined parameter `fasta` -- Initialise it to a default value", "no configuration"},
		{Nextflow, "ERROR ~ .nextflow/plr/x/nf-validation-1.1.3: Function not implemented", "does not support an operation"},
		// As copied from a terminal, where the carriage return hid the name.
		{Command, "': No such file or directory", "line endings"},
	} {
		a, ok := c.explain(c.message)
		if !ok || !strings.Contains(a.Cause, c.cause) {
			t.Errorf("%q: got %v %q, want a cause with %q", c.message, ok, a.Cause, c.cause)
		}
	}
	if a, ok := Task(".command.sh: line 9: syntax error: unexpected end of file"); ok {
		t.Errorf("a shell syntax error is not %q", a.Cause)
	}
	if a, ok := Command(".command.sh: line 2: $'\\r': command not found"); !ok || !strings.Contains(a.Cause, "line endings") {
		t.Errorf("line endings must win over a missing command: %q", a.Cause)
	}
}
