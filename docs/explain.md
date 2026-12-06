---
title: explain
---

# explain

```sh
nf-doctor explain                    # reads .nextflow.log
nf-doctor explain .nextflow.log.1    # an earlier run
```

It takes the Slurm job IDs from the log, asks `sacct` about them, reads `.exitcode` and the
end of `.command.err` in each work directory, and applies [fixed rules](diagnoses.md).

- **What stopped the run comes first.** When Nextflow stops a run because a task failed,
  the tasks it cancelled as a result are listed apart, not as failures of their own.
- **A run whose Nextflow process died** (killed, out of memory, its terminal closed) leaves
  a log that just stops. If the log has no normal end and has not been written for 10
  minutes, `explain` says so and counts the jobs still running unattended.
- **Quantities.** For memory and time failures, and tasks near a limit, it shows what was
  requested and used: the peak memory from `sacct` (`MaxRSS`, or `.command.trace` when
  Nextflow's trace is on) and the run time against the limit.
- **Repeated failures** of a process for the same cause are shown once, with every job ID.
- **Suggested configuration** for memory and time failures, sized from what failed and
  from what successful tasks of the same process used:

  ```
  process {
      withName: 'NFCORE_RNASEQ:RNASEQ:STAR_ALIGN' { memory = '72 GB' }
  }
  ```

  It replaces the pipeline's setting, including any increase on retry. Check it with
  `preflight`, which will tell you if Slurm refuses it.
- **Job arrays** are expanded to their elements.
- **A failure that a retry recovered** is mentioned but does not change the exit status.
  Failures ignored by `errorStrategy 'ignore'` are still reported.
- **Jobs still pending or running** are counted; run it again when they finish.
- **Reused job IDs** are detected by comparing work directories, so an old log is not
  matched with another run's jobs.

| Exit status | Meaning |
|---|---|
| 0 | No failure |
| 1 | At least one failure explained |
| 2 | Could not tell: jobs unfinished or unknown to `sacct`, another executor, or an unreadable log |

The output quotes task error lines and file paths. Read it before pasting it into a public
issue: nf-doctor does not redact anything.
