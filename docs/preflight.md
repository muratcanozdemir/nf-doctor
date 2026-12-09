---
title: preflight
---

# preflight

```sh
nf-doctor preflight -work /shared/me/work [options]
```

Run it from the pipeline's launch directory, so that `nextflow.config` is picked up.

| Flag | Meaning |
|---|---|
| `-work DIR` | Nextflow work directory, on shared storage. Required. |
| `-partition a,b` | Partitions to probe. Default: those the pipeline's processes use, with `-pipeline`; otherwise all. |
| `-cpus N` `-mem 32G` `-time 12:00:00` | A request to check, in `sbatch` syntax. With `-pipeline` each process's own request is checked anyway. |
| `-account A` `-qos Q` | What the pipeline submits under, so the right limits apply. |
| `-pipeline main.nf` | Also check configuration and container images. |
| `-revision R` | Revision of a pipeline from a repository, as `nextflow run -r`. |
| `-profile NAME` | Nextflow profile used with `-pipeline`. |
| `-params-file FILE` | Pipeline parameters for the dry run, as for `nextflow run`. |
| `-c FILE` | Extra configuration file, as for `nextflow run`; may be repeated. Give those you launch with. |
| `-attempts N` | Attempts per task whose requests are checked. Default 2, since retries often ask for more. |
| `-dry-run-timeout 15m` | How long the dry run may take. |
| `-cache DIR` | Image cache. Default: configuration, then `NXF_APPTAINER_CACHEDIR` (or the Singularity one), then `work/singularity`. |
| `-wait 2m` | How long to wait for each probe job. |
| `-pull-timeout 10m` | How long to wait for each image pull. |
| `-images reached` | Pull only the images of processes the dry run reached. Default `all`. |

## What it checks

**Scheduler.** `sbatch --test-only` with your largest request, so partition, QOS and account
limits are judged by Slurm itself. The partition's time limit is also compared, because
`--test-only` does not apply it when `EnforcePartLimits` is off.

**Compute node.** A short job per partition checks that the work directory and `TMPDIR`
are writable, the image cache is readable and Apptainer or Singularity is present. It runs
on a node other than the submit host when the partition has one, since a local disk would
otherwise look shared.

`sbatch --test-only` can accept a job that a limit then keeps pending. For example, a QOS
allowing 2 CPUs per job and nodes that allocate whole cores of 2 threads hold back a job
asking for 3 CPUs. If the probe has not finished in `-wait`, `preflight` reads Slurm's
pending reason before cancelling it. A per-job limit or an invalid account or QOS is a
`FAIL`, since every task asking for as much would wait too. Anything else, such as a busy
partition, is a `SKIP` with the reason.

**Job limits.** Nextflow keeps up to `executor.queueSize` jobs queued at once (100 by
default). Slurm may take fewer from you: `MaxSubmitJobs` and `GrpSubmitJobs` of your
association and the accounts above it, and the per-user, per-account and group limits of
the QOS (`-qos`, or your default) and of each partition's QOS, which applies to every job
in the partition. Past such a limit `sbatch` refuses the job, and the run stops:

```
FAIL  Slurm takes 5 more queued jobs from you (MaxSubmitJobs of alice in account lab: 5,
      0 in use), but Nextflow queues up to 24 at once (Nextflow's default
      executor.queueSize of 100; the pipeline has 24 tasks in the dry run): sbatch refuses
      the rest and the run stops. Set executor.queueSize = 5, or less if you run other
      pipelines at the same time
```

With `-pipeline` this is a `FAIL` when the dry run has more tasks than Slurm takes, and
`OK` when it has fewer; without, a `WARN`. `executor.queueSize = 0` means no limit from
Nextflow 23.10.0 on: every ready task is queued at once. Limits on running jobs (`MaxJobs`, `GrpJobs`,
`MaxJobsPerUser`) only make jobs wait, and are reported as `INFO`. Only checked where
Slurm enforces limits (`AccountingStorageEnforce` includes `limits`).

**Pipeline** (with `-pipeline`):

- Nextflow can load it: an unknown profile or a configuration error is a `FAIL`. The
  scheduler and compute node are still checked.
- A `process` time or memory written as a bare number, which Nextflow reads as
  milliseconds or bytes. A `WARN`. Values set by a closure are not looked at.
- Known Nextflow bugs that your version and configuration would trigger: see
  [below](#known-nextflow-bugs).
- **Selectors that match nothing.** A misspelled `withName` or `withLabel` is not an error:
  the process keeps its old settings. A `WARN`, with the likely spelling. `withName` is
  what Nextflow warns about in the dry run. Nextflow says nothing about `withLabel`, so
  `preflight` compares it with the labels in the pipeline's scripts and configuration.
  Only selectors written in the launch directory's `nextflow.config` and the `-c` files
  are reported, not the pipeline's own or those of files these include: pipelines
  configure processes a run does not include. When a label is computed, or the sources
  cannot be found (a repository given by its short name), `withLabel` is not checked, and
  an `INFO` line says so.
- **Settings that lose.** A selector's setting gives way to one of higher priority without
  a message. For `cpus`, `memory`, `time`, `queue`, `clusterOptions` and `container` written as plain
  values in your selectors, `preflight` compares them with what the dry run gives each matching process,
  and warns when it differs: `withLabel: process_low sets memory = 600 MB, but ALIGN gets
  300 MB`. As above, only selectors in your own files are checked, closures are not, and
  one of your selectors winning over another is not reported.
- **Configuration files that nobody reads.** Nextflow reads `nextflow.config` of the launch
  directory and the files given with `-c`. A `custom.config` beside them is ignored without
  a message. `preflight` warns about each `*.config` file of the launch directory that is
  neither passed with `-c` nor included by a file that is read.
- A test profile left on: nf-core test profiles name themselves in
  `params.config_profile_name`, use test data and often cap resources. A `WARN`.
- **Each process's request.** See below.
- **`process.resourceLimits` against the cluster.** Nextflow caps every request at
  `resourceLimits`, which is what keeps a request that grows on retry from reaching one no
  node can satisfy. `preflight` reads the largest node and the longest time limit of the
  partitions in use (`sinfo`) and warns when the limits are not set or are above them,
  where a request between the two is refused instead of capped, and gives the line to set.
  Limits a quarter or less of the largest node are reported as `INFO`: tasks that need more
  fail instead of using it.
- **Input files from a compute node.** The dry run links each task's local input files
  into its work directory. `preflight` lists the files they point to, and each
  partition's probe checks that it can read them (up to 20,000). An input on a disk only
  the login node has fails there:

  ```
  FAIL  input /home/alice/reads/b.fq is not readable on this node
  ```

  The pipeline's own files are inputs too, such as an nf-core pipeline's MultiQC
  configuration. Nextflow keeps pulled pipelines in `~/.nextflow/assets`; where compute
  nodes do not share the home directory, `preflight` says to set `NXF_ASSETS` to a
  directory they do share.
- Every container is found in the cache or pulled on this host, which is where Nextflow
  pulls them. Test pulls are discarded. Containers come from `nextflow inspect`, which
  reads only the pipeline's scripts, and from the dry run for containers set only in
  configuration. A name without a registry gets `apptainer.registry` (or
  `singularity.registry`) in front, as Nextflow does: nf-core sets it to `quay.io`.
  `nextflow inspect` lists the images of every process the pipeline includes, used by
  this run or not. With `-images reached`, only those of processes the dry run reached
  are pulled, and the others are listed as `SKIP`; if it reached none, all are pulled.
- On a compute node, each image must run `/bin/bash`, which Nextflow uses to start tasks.
  Configured `runOptions` apply.

## Each process's request

Resource requests are settled only when a task is created: `withLabel` and `withName`
selectors, closures such as `{ 4.GB * task.attempt }`, `resourceLimits`, `queue` and
`clusterOptions` all play a part. So `preflight` runs the pipeline once with `-stub-run`
and records what each task would ask Slurm for. Every distinct request then goes to
`sbatch --test-only`, as Nextflow would submit it, and is compared with the partition's
time limit:

```
process requests (from a dry run with stubs; nothing is submitted)
  FAIL  Slurm refuses ALIGN on retry 1 (8 CPU, 64 GB, 0-04:00:00): Requested node configuration is not available
  OK    Slurm accepts every request of 23 of 24 processes
```

The dry run is kept apart from your run:

- Every task runs locally, as its stub. A process without a stub is not run: it succeeds
  without creating its files. Only what Nextflow adds to capture `env()` and `eval()`
  outputs runs.
- Inputs are linked, not copied, whatever the pipeline's `stageInMode`. Remote inputs,
  such as `https://` URLs, are still downloaded: Nextflow stages them on the launch host
  before any task runs.
- Containers, Conda, modules, publishing, reports and Seqera Platform are off; outputs go
  to a temporary directory inside `-work`, which is removed afterwards.
- Nextflow's history and cache go to that directory too, so `-resume` and `nextflow log`
  in the launch directory are not affected.
- The tools are not there, as containers are off. A command that is not found prints
  `0.0.0` instead of failing, so that `eval()` outputs, with which nf-core modules report
  tool versions, do not stop the run.
- Each task fails on purpose until its last attempt (`-attempts`), so the pipeline's
  own retry escalation is computed.
- It is sized for a shared login node: one stub runs at a time, and Nextflow's Java gets
  at most a 1 GB heap and two processors (`-Xms64m -Xmx1g -XX:ActiveProcessorCount=2`),
  where Java would otherwise take a quarter of the host's memory. A one-process pipeline
  peaked at 215 MB. Set `NXF_OPTS` to use your own settings instead; this applies to
  `nextflow config` and `nextflow inspect` too.

What it cannot reach, it says: a process without a stub creates no output files, so
processes that need them create no tasks, and are listed as `SKIP`. From the pipeline's
graph it then names where the run stopped: the processes not reached whose feeding
processes all ran. Stub outputs are empty files, so a pipeline that checks their content
drops them, and the operators on the way that can drop items are named. On
nf-core/rnaseq 3.26.0:

```
INFO  the dry run stopped before FQ_LINT_AFTER_TRIMMING: what feeds it ran (TRIMGALORE),
      but nothing came through filter or join. Stub outputs are empty files, and a
      pipeline that checks their content, such as a read count, drops them there
```

The processes after that one are not listed again: they only wait on it. If the pipeline
cannot start, for example because an input is missing, that is a `FAIL` with Nextflow's
message; give it the parameters you will use with `-params-file`.

## Known Nextflow bugs

`preflight` reads `nextflow -version` and reports these where your version and
configuration meet them. Each was checked against Nextflow's changelog and issue, and
those that touch `preflight` on the test cluster.

| Versions | Bug | When | Reported as |
|---|---|---|---|
| 25.10.0 | Apptainer image pulls crash ([#6517](https://github.com/nextflow-io/nextflow/issues/6517)). Fixed in 25.10.1. | Apptainer on and `apptainer.pullTimeout` not set | `FAIL` |
| 24.09.1-edge to 24.10.4 | A stub run stops at the first process without a stub ([#5456](https://github.com/nextflow-io/nextflow/issues/5456)), so the dry run gets less far. Fixed in 24.10.5. | Always | `WARN` |
| Before 23.10.0 | `executor.queueSize = 0` is ignored and 100 is used ([#4228](https://github.com/nextflow-io/nextflow/issues/4228)). | `queueSize` set to 0 | `INFO`, and the job-limit check uses 100 |

When the version cannot be read, that is a `WARN`, and no bug is checked.

## Reading the result

| Line | Meaning |
|---|---|
| `OK` | Checked and fine |
| `FAIL` | The run is likely to fail |
| `FIX` | What to do about the `FAIL` above it, where the error is [recognised](diagnoses.md) |
| `WARN` | Worth knowing; does not change the exit status |
| `SKIP` | Could not be checked |

| Exit status | Meaning |
|---|---|
| 0 | Nothing wrong |
| 1 | At least one `FAIL` |
| 2 | No failure, but something could not be checked, or nf-doctor could not run |

In a script, treat anything but 0 as "do not launch".

## Images without bash

If an image has `/bin/sh` but no `/bin/bash`, either use another image or bind a statically
linked bash into containers:

```groovy
apptainer.runOptions = '-B /shared/tools/bash-static:/bin/bash'
```

With Singularity the setting is `singularity.runOptions`; Nextflow ignores the other
engine's.

This applies to every container in the run and replaces the bash of images that have one.
