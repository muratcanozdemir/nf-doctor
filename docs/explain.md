---
title: explain
---

# explain

```sh
nf-doctor explain                    # reads .nextflow.log
nf-doctor explain .nextflow.log.1    # an earlier run
nf-doctor explain -json              # the same report, for scripts
nf-doctor explain -bundle run.tar.gz # also write a bundle for the cluster admins
```

It takes the Slurm job IDs from the log, asks `sacct` about them, reads `.exitcode` and the
end of `.command.err` in each work directory, and applies [fixed rules](diagnoses.md).

- **Errors that are not a failed job** are quoted from the log: a run that stopped before
  submitting anything, a task whose job succeeded but which Nextflow failed (a missing
  output, publishing), or an error in the workflow's code. These are failures.
- **A fix** follows each error that is [recognised](diagnoses.md).
- **What stopped the run comes first.** When Nextflow stops a run because a task failed,
  the tasks it cancelled as a result are listed apart, not as failures of their own.
- **A run whose Nextflow process died** (killed, out of memory, its terminal closed) leaves
  a log that just stops. If the log has no normal end and has not been written for 10
  minutes, `explain` says so and counts the jobs still running unattended.
- **Outputs not published.** With `publishDir`'s `failOnError` off, Nextflow only warns
  that it could not publish a file and reports success. `explain` reports it as a failure.
- **`--profile`, `--resume`, `--params-file`, `--work-dir`, `--stub-run`, `--ansi-log` or a
  `--with-...` option**, with two dashes, are pipeline parameters, which Nextflow
  ignores without saying so. `explain` adds a note; it does not change the result.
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
- **Jobs still pending** are listed with Slurm's reason, in words: waiting for nodes or
  for higher-priority jobs, held, or over a limit. A job held by a limit it exceeds, such
  as a QOS's per-job CPU limit or a partition's time limit, never starts, so the run would
  wait for ever. That is reported as a failure, with what to change:

  ```
  STUCK (job 31) will not start: Slurm holds it for PartitionTimeLimit, because it asks for more time than the partition allows.
    Change the process's request, or the account or QOS it runs under, and check with nf-doctor preflight.

  2 job(s) are still pending or running.
    HELD (job 32) is pending for JobHeldUser: held by its owner (scontrol release)
  ```

  **Running jobs that do nothing.** A job that has run 30 minutes or more and used under 5%
  of the CPU time of its CPUs is reported, with how to look at it:

  ```
  STALL (job 1086) has run 00:31:12 and used 0.0% of the CPU time of its 2 CPU(s).
    It may be waiting on a download, a lock or a network mount, or hung. Look at it with
    `srun --jobid 1086 --overlap top -bn1` and at the end of .command.log in its work directory.
  ```

  The CPU time comes from `sstat`, because `sacct` reports none for a job that has not
  ended. A site that does not answer `sstat` gets no verdict. A job that waits on I/O by
  design is also low on CPU, so this is a pointer, not a failure.

  Slurm accounting may have no record yet of a job that is held or over a limit, so
  `explain` asks `squeue` about the jobs `sacct` does not know. Otherwise run it again when
  the jobs have finished.
- **Reused job IDs** are detected by comparing work directories, so an old log is not
  matched with another run's jobs.

| Exit status | Meaning |
|---|---|
| 0 | No failure |
| 1 | At least one failure explained, or a job that will never start |
| 2 | Could not tell: jobs unfinished or unknown to `sacct`, another executor, or an unreadable log |

The output quotes task error lines and file paths. Read it before pasting it into a public
issue: the report itself is not redacted.

## JSON

`-json` writes the same report as one JSON object: `result` (`ok`, `failed` or
`incomplete`), `stopped_by`, `cancelled_by_nextflow`, `failures` grouped by process and
cause, `recovered_by_retry`, `waiting`, `suggestions`, `launch_problems` (each with a
`kind`, such as `nextflow_error`), `notes`, and counts. A recognised error has a `fix`. Each failure has its
Slurm state and exit code, node, work directory, `.exitcode`, the end of its error output,
and, when they bear on it, the memory (`requested_mb`, `peak_mb`) and time
(`limit_seconds`, `elapsed_seconds`). The exit status is as above. Field names will not
change without a note in the changelog.

## Support bundle

`-bundle FILE.tar.gz` also writes an archive to hand to whoever runs the cluster:

| File | Content |
|---|---|
| `report.txt`, `report.json` | The report |
| `nextflow.log` | The log, its last 20 MB at most |
| `nextflow.config` | From the log's directory, usually the launch directory |
| `sacct.txt` | Slurm accounting for the run's jobs: partition, account, QOS, state, reason, requests and use, nodes |
| `cluster.txt` | `sinfo --summarize`, `scontrol show partition` and your queued jobs, as now |
| `tasks/JOB/` | For each failed task (the first of each group, at most 20): `.command.sh`, `.command.run`, `.exitcode`, `.command.trace`, and the last 200 lines of `.command.err`, `.command.log` and `.command.out` |
| `MANIFEST.txt` | What each file is, and how many values were redacted in it |

Values that look like secrets are replaced with `<redacted>`: private keys, AWS key IDs,
GitHub tokens, `Authorization` headers, passwords in URLs, and settings whose name contains
password, secret, token or key. Pattern matching cannot find every secret, so read the
bundle before you share it. User names, host names and paths are kept, because they are
what an admin needs. The file is created readable only by you, and an existing file is
not overwritten.

## Running it when a run fails

[`examples/site/on-error.config`](https://github.com/muratcanozdemir/nf-doctor/blob/main/examples/site/on-error.config)
runs `explain` from Nextflow's `workflow.onError` handler and writes the report to
`nf-doctor.txt` in the launch directory:

```groovy
includeConfig 'on-error.config'    // in nextflow.config, or pass it with -c
```

The handler runs while Nextflow is still finishing, after it has logged the failed task.
It reads `.nextflow.log`, so it does not follow a log moved with `nextflow -log`; for that,
or from a batch script, run it after Nextflow instead:

```sh
nextflow run main.nf -profile cluster || nf-doctor explain > nf-doctor.txt
```
