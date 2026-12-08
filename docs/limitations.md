---
title: Limitations
---

# Limitations

- Tested only on a two-node Slurm 23.11 cluster in containers, with Nextflow 25.10.0 and
  Apptainer 1.6.0. Production sites will differ.
- Only the Slurm executor. Other workflow engines are not supported.
- Process requests come from a dry run with stubs. Processes without a stub, and
  everything that needs their files, are not reached; `preflight` lists them. A request
  that depends on input size (`task.attempt` works, `reads.size()` does not) is computed
  from the stubs' empty files.
- Requests are checked with `sbatch --test-only`, which judges a single job. Limits on how
  many jobs you may run or queue are checked against `executor.queueSize`: those of your
  association and the accounts above it, and of the QOS you name or your default one.
  and of each partition's QOS. Jobs in use of a QOS are counted from `squeue`, which
  shows only your own where `PrivateData` hides others.
- `explain` suggests memory from Slurm's samples, taken every 30 seconds by default, so a
  short spike may go unmeasured; it then doubles the request.
- One compute node per partition is probed. Other nodes may differ.
- `-pipeline` has been run against two nf-core pipelines with their `test` profiles:
  nf-core/demo 1.0.2, and nf-core/rnaseq 3.26.0 on a two-node test cluster.
  - rnaseq: `preflight` pulls every image `nextflow inspect` lists, including those of
    processes the run will not use (Sentieon, Parabricks). The whole check took 85
    minutes, nearly all of it pulling. `-images reached` pulls only those of processes
    the dry run reached; it has not been timed on rnaseq.
  - The dry run checks the requests of 14 of rnaseq's processes. Stub outputs are empty
    files, so the pipeline drops every sample after trimming, and the other 53 processes
    are reported as not reached. `preflight` names that place: before
    `FQ_LINT_AFTER_TRIMMING`, after a `filter` or `join`.
- A container set in configuration is taken from the dry run, where container engines
  are off. A configuration that chooses the image by `workflow.containerEngine` would be
  resolved for no engine.
- Singularity (as opposed to Apptainer) follows the same code path but has not been run.
- Image pulls from private registries have not been tested.
- A retry is matched to the attempt it replaced through Nextflow's log, which names the
  retried attempt and then the new one. When two tasks with the same name are retried at
  the same moment, they are paired in the order the log gives, which could be wrong. Logs
  without these lines (older Nextflow) fall back to the task name.
- `explain` reads what the log and accounting still hold. If `sacct` has purged a job, it
  says so.
- `explain` output is not redacted. A `-bundle` is, by pattern, which cannot find every
  secret.
- The dry run downloads the remote input files it reaches, as Nextflow stages them on the
  launch host before a task runs. With large remote inputs, give `preflight` a
  `-params-file` with a small sample of them.
- The input check reads files from one node per partition; it does not read their
  content, and stops listing at 20,000 files.
- `usage` sizes requests from the runs you give it. Inputs larger than any measured need
  more. Slurm's memory peak is sampled, and its CPU time includes only what the job's
  processes reported.
- The Bioconda recipe, Spack package and EasyBuild easyconfig are built in CI but not yet
  submitted to Bioconda, Spack or EasyBuild.
