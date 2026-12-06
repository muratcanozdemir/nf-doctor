---
title: explain
---

# explain

```sh
nf-doctor explain                    # reads .nextflow.log
nf-doctor explain -log .nextflow.log.1   # an earlier run
```

It takes the Slurm job IDs from the log, asks `sacct` about them, reads `.exitcode` and the
end of `.command.err` in each work directory, and applies [fixed rules](diagnoses.md).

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
