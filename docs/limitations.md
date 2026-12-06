---
title: Limitations
---

# Limitations

- Tested only on a two-node Slurm 23.11 cluster in containers, with Nextflow 25.10.0 and
  Apptainer 1.6.0. Production sites will differ.
- Only the Slurm executor. Other workflow engines are not supported.
- `preflight` does not read resource requests from the pipeline; you pass the largest ones.
- One compute node per partition is probed. Other nodes may differ.
- `-pipeline` relies on `nextflow inspect`. Pipelines that need parameters before they can
  be inspected may fail there; this has not been tested with nf-core pipelines.
- Singularity (as opposed to Apptainer) follows the same code path but has not been run.
- Image pulls from private registries have not been tested.
- A retry is recognised by task name. Two tasks with the same name could be confused.
- `explain` reads what the log and accounting still hold. If `sacct` has purged a job, it
  says so.
- Output is not redacted.
