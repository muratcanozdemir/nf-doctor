---
title: Diagnoses
---

# Diagnoses

Rules are applied in order, per task. "Reproduced" means the end-to-end suite triggers the
case on a real cluster; "unit test" means it is only tested with a constructed record.

## Before any task ran

| Symptom | Cause named | Tested |
|---|---|---|
| `this.pullTimeout" is null` in the log | [Nextflow 25.10.0 bug](https://github.com/nextflow-io/nextflow/issues/6517) | reproduced |
| `Failed to pull singularity image` | The image could not be pulled, with Apptainer's reason | reproduced |
| `sbatch: error:` lines | Slurm rejected the submission | reproduced |

## Task failures

| Slurm state or evidence | Cause named | What to do | Tested |
|---|---|---|---|
| `OUT_OF_MEMORY` | Memory limit reached | Raise `memory` | reproduced |
| `TIMEOUT` | Time limit reached | Raise `time` | reproduced |
| `FAILED 12:0` | Nextflow's pre-timeout `SIGUSR2` | Raise `time` | reproduced |
| `NODE_FAIL` | The node failed | Retry; tell the admins | reproduced |
| `CANCELLED` | Cancelled by someone or by Nextflow | Look for an earlier failure | reproduced |
| `BOOT_FAIL` | The node did not boot | Retry; tell the admins | unit test |
| `PREEMPTED` | Preempted | Retry, or change partition or QOS | unit test |
| `DEADLINE` | Missed the job deadline | Change the deadline or request | unit test |
| `No space left on device` | A filesystem filled up | Check work directory and `TMPDIR` | reproduced |
| `Disk quota exceeded` | Quota reached | Free space | unit test |
| exit 127 | Command not found | Check the container or environment | reproduced |
| exit 126 | Command not executable | Check permissions and the shebang | reproduced |
| signal, no `.exitcode` | Killed before the wrapper finished | Check node and admin logs | reproduced |
| no `.exitcode` | The job died early | Check node and admin logs | unit test |
| work directory absent | Removed, or not mounted here | Run where it is mounted | unit test |
| any other exit code | The tool itself failed | Read its output | reproduced |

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
