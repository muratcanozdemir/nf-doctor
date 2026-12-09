---
title: Diagnoses
---

# Diagnoses

Rules are applied in order, per task. "Reproduced" means the end-to-end suite triggers the
case on a real cluster; "unit test" means it is only tested with a constructed record.

## Fixes

Where `explain` and `preflight` recognise an error message, they add a fix. The tables
below say which messages these are. "Reported" means the message is matched as people
posted it in public help threads and issues, but has not been produced here.

## Before any task ran

| Symptom | Cause named | Tested |
|---|---|---|
| `this.pullTimeout" is null` in the log | [Nextflow 25.10.0 bug](https://github.com/nextflow-io/nextflow/issues/6517) | reproduced |
| `Failed to pull singularity image` | The image could not be pulled, with Apptainer's reason | reproduced |
| `sbatch: error:` lines | Slurm rejected the submission | reproduced |

## Nextflow's own errors

When Nextflow stops for a reason that is not a failed job, `explain` quotes it. This
covers runs that submitted nothing, and tasks whose Slurm job succeeded. `preflight`
gives the same fixes for what stops its checks.

| Message | Cause named | Tested |
|---|---|---|
| `Unknown configuration profile` | No such profile | reproduced |
| `Unable to parse config file` | Configuration syntax error | reproduced |
| `is already defined` | Process or workflow defined twice | unit test, text from a real run |
| `Variable x already defined` | A variable declared twice in one scope | unit test, text from a real run |
| `No such variable` or `property` | A variable that does not exist there: typo, other scope, skipped step | unit test, text from a real run |
| `Missing output file(s)` | A declared output was not written | reproduced |
| `Path value cannot be null` | Empty value where a file is needed | unit test, text from a real run |
| `Can't stage file` | An input could not be fetched | unit test, text from a real run |
| `Failed to create publish directory` | Publish directory not writable | reproduced |
| missing file | A given file does not exist | reproduced |
| `PKIX path building failed` | Untrusted TLS certificate | reproduced |
| `Cannot read config file include` | An included configuration could not be read | reproduced with an untrusted certificate; other causes unit test |
| `input file name collision` | Two inputs have the same name | reported |
| `Unable to acquire lock on session` | Another Nextflow holds the session | reported |
| `Unknown config attribute` | A setting that does not exist is read | reported |
| `Remote resource not found`, `Cannot find revision` | No such revision or repository | reported |
| `Could not load nf-core/config` | Institutional profiles not fetched | reported |
| `Validation of pipeline parameters failed` | Parameter or samplesheet rejected | reported |
| `Missing process or function` | A name that is not defined or included | reproduced |
| `Cannot get property 'x' on null object` | A field of a value that was never set | reproduced |
| `Process requirement exceeds available CPUs` | A request larger than the machine of a local executor | reproduced |
| `Path string cannot be empty`, `Not a valid path value` | An empty or non-file input | reported |
| `is currently stuck on revision` | No `-r` given | reported |
| `plugin versions MUST be specified in offline mode`, `only core plugins` | Plugins cannot be fetched | reported |
| `A DataflowVariable can only be assigned once` | A value channel bound twice | reported |
| `UnsupportedClassVersionError` | Java too old for the program | reported |
| `-entry option is not supported with the strict syntax` | No `-entry` in the strict syntax | reported |
| `exceeded running time limit` | A task ran past its time directive | reported |
| `Script compilation error`, `Module compilation error` | A syntax error, described after the message | reported |
| `Cannot read write-only property: from` | Old (DSL1) `from` syntax | reported |
| `Invalid method invocation call with arguments`, `declares N input channels but M were specified` | A process called with the wrong inputs | reported |
| `Unknown process directive` | An input or output outside its section | reported |
| `Unknown method invocation`, `No signature of method` | A method the value does not have | reported |
| `has been already used` | A process called twice in one workflow | reported |
| `Access to undefined parameter` | A parameter nothing sets | reported |
| `Function not implemented` | The filesystem lacks an operation | reported |

Any other error is quoted without a fix.

## Refused submissions

| `sbatch` says | Cause named | Tested |
|---|---|---|
| `Invalid account` | Account not accepted | reproduced |
| `mutually exclusive` | Two memory options | unit test, text from a real `sbatch` |
| `Invalid qos`, `invalid partition`, `Invalid feature`, `Invalid generic resource` | That setting does not fit the cluster | unit test, text from a real `sbatch` |
| `node configuration is not available` | No node is large enough | unit test, text from a real `sbatch` |
| `Account specification required`, `ClusterName needs to be specified` | Account missing; client not configured | reported |
| `violates accounting/QOS policy` | Over a limit | reproduced |

## Task failures

| Slurm state or evidence | Cause named | What to do | Tested |
|---|---|---|---|
| `OUT_OF_MEMORY` | Memory limit reached | Raise `memory` | reproduced |
| `TIMEOUT` | Time limit reached | Raise `time` | reproduced |
| `FAILED 12:0` | Nextflow's pre-timeout `SIGUSR2` | Raise `time` | reproduced |
| `NODE_FAIL` | The node failed | Retry; tell the admins | reproduced |
| `CANCELLED` | Cancelled by someone or by Nextflow | Look for an earlier failure | reproduced |
| `BOOT_FAIL` | The node did not boot | Retry; tell the admins | unit test |
| `PREEMPTED` | Preempted | Retry, or change partition or QOS | reproduced |
| `DEADLINE` | Missed the job deadline | Change the deadline or request | reproduced |
| `No space left on device` | A filesystem filled up | Check work directory and `TMPDIR` | reproduced |
| `Disk quota exceeded` | Quota reached | Free space | unit test |
| exit 127 | Command not found | Check the container or environment | reproduced |
| exit 126 | Command not executable | Check permissions and the shebang | reproduced |
| signal, no `.exitcode` | Killed before the wrapper finished | Check node and admin logs | reproduced |
| no `.exitcode` | The job died early | Check node and admin logs | unit test |
| work directory absent | Removed, or not mounted here | Run where it is mounted | unit test |
| any other exit code | The tool itself failed | Read its output | reproduced |

A task that exited with an error, other than 126 or 127, is also searched for these in
the last 40 lines it wrote. The last line that matches names the cause.

| In the task's output | Cause named | Tested |
|---|---|---|
| `Permission denied` | Refused access to a file | reproduced |
| `ln: failed to create symbolic link` | No symbolic links there, or two files of one name | reported |
| `cannot be used multiple times`, `duplicate parameter` | A tool got an option twice | reported |
| `UnicodeDecodeError` on byte `0x8b` | A gzip file read as text | reported |
| `ModuleNotFoundError` | A Python module is missing | reported |
| `Cannot allocate memory` | A program could not get memory | reported |
| `Too many open files` | The limit on open files was reached | reproduced |
| `CUDA error: ... busy or unavailable`, `no CUDA-capable device` | The GPU is taken or missing | reported |
| `Stale file handle` | A network filesystem dropped a file | reported |
| `gzip: ... unexpected end of file`, `EOF marker is absent`, `Read data length does not match` | An input file is cut short | reported |
| `Genome version ... is INCOMPATIBLE with running STAR version` | The STAR index is from another STAR | reported |
| ``version `GLIBC_x' not found`` | A program needs a newer C library | reported |
| `incompatible contigs`, `not found in the sequence dictionary` | Reads, reference and intervals disagree | reported |
| `No space left on device`, `Disk quota exceeded` | Filesystem or quota full | unit test |
| `failed to connect to the docker API`, `Cannot connect to the Docker daemon` | Docker not available on the node | reproduced with Docker 29.1.3 (the first); the second reported |
| `container creation failed`, `While making image from oci registry` | Container could not be set up | reported |
| `java.lang.OutOfMemoryError` | Java heap exhausted | reproduced |
| `Illegal instruction` | The node's CPU lacks an instruction | reported |
| `Read-only file system` | Wrote to a read-only location | reproduced |

A command that could not be run, exit 126 or 127 included, is searched for these:

| In the task's output | Cause named | Tested |
|---|---|---|
| `cannot execute: required file not found` | The `#!` line names no program, as with Windows line endings | reproduced |
| `$'\r': command not found` and similar | Windows line endings | reported |
| `error while loading shared libraries` | A library is missing | reported |
| `cannot execute binary file` | Wrong CPU architecture, or an image entrypoint | reported |
| `Argument list too long` | Too many files on a command line | reproduced |
| `command not found` | A program is not on the task's `PATH` | reproduced |

## Jobs not started

For pending jobs `explain` asks `squeue` for the reason and puts the common ones in words.
These never start while the request or the limit stays as it is, so they count as
failures:

| Reason | Tested |
|---|---|
| `PartitionTimeLimit` | reproduced |
| `PartitionNodeLimit`, any `...PerJob...` limit, such as `QOSMaxCpuPerJobLimit` or `QOSMaxMemoryPerJob` | unit test |
| `InvalidAccount`, `InvalidQOS`, `AccountNotAllowed`, `QOSNotAllowed`, `BadConstraints` | unit test |

Others, such as `Priority`, `Resources`, `JobHeldUser` (reproduced) or
`QOSMaxJobsPerUserLimit`, mean the job is waiting; `explain` says why.

## Notes

**A 1-minute limit can fail within seconds.** Nextflow asks Slurm to send `SIGUSR2` shortly
before the limit, and Slurm may deliver such signals early. On the test cluster a task with
`time '1 min'` ended after a few seconds as `FAILED 12:0`.
