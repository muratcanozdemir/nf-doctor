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
  many jobs you may run or queue (`MaxJobs`, `MaxSubmitJobs`) are not checked.
- `explain` suggests memory from Slurm's samples, taken every 30 seconds by default, so a
  short spike may go unmeasured; it then doubles the request.
- One compute node per partition is probed. Other nodes may differ.
- `-pipeline` relies on `nextflow inspect` and a stub run. Neither has been tested with an
  nf-core pipeline yet.
- Singularity (as opposed to Apptainer) follows the same code path but has not been run.
- Image pulls from private registries have not been tested.
- A retry is recognised by task name. Two tasks with the same name could be confused.
- `explain` reads what the log and accounting still hold. If `sacct` has purged a job, it
  says so.
- Output is not redacted.
