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
  many jobs you may run or queue (`MaxJobs`, `MaxSubmitJobs`) are not checked before a
  run; `explain` names them when they hold jobs back.
- `explain` suggests memory from Slurm's samples, taken every 30 seconds by default, so a
  short spike may go unmeasured; it then doubles the request.
- One compute node per partition is probed. Other nodes may differ.
- `-pipeline` has been run against one nf-core pipeline, nf-core/demo 1.0.2 with its `test`
  profile: three images pulled and run, three processes' requests checked, and one
  module (SEQTK_TRIM) found without a stub. Larger pipelines have not been tried.
- A container set in configuration is taken from the dry run, where container engines
  are off. A configuration that chooses the image by `workflow.containerEngine` would be
  resolved for no engine.
- Singularity (as opposed to Apptainer) follows the same code path but has not been run.
- Image pulls from private registries have not been tested.
- A retry is recognised by task name. Two tasks with the same name could be confused.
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
- The Bioconda recipe is built in CI but not yet submitted to Bioconda.
