---
title: Examples
---

# Examples

The pipelines and configuration are in the
[`examples/`](https://github.com/muratcanozdemir/nf-doctor/tree/main/examples) directory.
The output below is from the test cluster.

## Explaining failures

```sh
cd examples/failures
nextflow run main.nf --case command
nf-doctor explain
```

```
COMMAND (job 71)
  A program the script runs is not on the task's PATH.
  Fix: Check that the process's container or environment has it; a script of the pipeline's bin/ directory needs a #! line and the executable bit.
  slurm: FAILED 127:0 on nfd-node1
  .exitcode: 127
  work dir: /shared/alice/ex/failures/work/13/945c0a517a6f0fafbb2087b86c8676
    | .../.command.sh: line 2: this_tool_is_not_installed: command not found
```

With `--case retry` the task fails once and then succeeds, and the exit status is 0:

```
RETRY (job 73) failed, then succeeded on retry.
  The task script exited 1. This is an error from the tool itself; see its output.
No failed Slurm jobs among 1.
```

The other cases are `memory` and `time`.

## Checking a site before launch

Copy `examples/site/nextflow.config` next to your pipeline and adjust the paths.

```sh
nf-doctor preflight -work /shared/me/work -pipeline main.nf
```

```
nextflow
images (pulled on nfd-node1, as Nextflow does)
  OK    pulled ubuntu:24.04
partition main
  OK    scheduler accepts the request: ...
  INFO  probe ran on nfd-node2
  OK    work directory /shared/alice/ex/work is writable
  OK    TMPDIR /tmp is writable
  OK    image cache /shared/alice/ex/cache is readable
  OK    apptainer found
  OK    ubuntu-24.04.img runs here and has /bin/bash
```

## Gating a launch

[`examples/site/launch.sh`](https://github.com/muratcanozdemir/nf-doctor/blob/main/examples/site/launch.sh)
runs `preflight`, launches only if everything passed, and runs `explain` if the pipeline fails:

```sh
examples/site/launch.sh /shared/me/work main.nf -resume
```
