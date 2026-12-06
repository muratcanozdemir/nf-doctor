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
| `-partition a,b` | Partitions to check. Default: all. |
| `-cpus N` `-mem 32G` `-time 12:00:00` | The largest request of any task, in `sbatch` syntax. |
| `-account A` `-qos Q` | What the pipeline submits under, so the right limits apply. |
| `-pipeline main.nf` | Also check configuration and container images. |
| `-profile NAME` | Nextflow profile used with `-pipeline`. |
| `-cache DIR` | Image cache. Default: configuration, then `NXF_APPTAINER_CACHEDIR` (or the Singularity one), then `work/singularity`. |
| `-wait 2m` | How long to wait for each probe job. |
| `-pull-timeout 10m` | How long to wait for each image pull. |

## What it checks

**Scheduler.** `sbatch --test-only` with your largest request, so partition, QOS and account
limits are judged by Slurm itself. The partition's time limit is also compared, because
`--test-only` does not apply it when `EnforcePartLimits` is off.

**Compute node.** A short job per partition checks that the work directory and `TMPDIR`
are writable, the image cache is readable and Apptainer or Singularity is present. It runs
on a node other than the submit host when the partition has one, since a local disk would
otherwise look shared.

**Pipeline** (with `-pipeline`):

- Known Nextflow bugs that your configuration would trigger.
- Every container from `nextflow inspect` is found in the cache or pulled on this host,
  which is where Nextflow pulls them. Test pulls are discarded.
- On a compute node, each image must run `/bin/bash`, which Nextflow uses to start tasks.
  Configured `runOptions` apply.

## Reading the result

| Line | Meaning |
|---|---|
| `OK` | Checked and fine |
| `FAIL` | The run is likely to fail |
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

This applies to every container in the run and replaces the bash of images that have one.
