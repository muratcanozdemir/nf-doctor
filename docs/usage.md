---
title: usage
---

# usage

What the successful tasks of Nextflow runs asked Slurm for, against what they used, per
process, and smaller requests where they are safe. Processes with the most reserved and
unused resources come first.

There are two ways in, for the two people who act on it:

| You are | Run | Reads | You get |
|---|---|---|---|
| Running or maintaining a pipeline | `nf-doctor usage LOG...` | your `.nextflow.log` files and the jobs they name | settings to put in your pipeline's configuration |
| A site admin | `nf-doctor usage -site` | every user's Nextflow jobs in Slurm's accounting; no logs needed | who reserves the most and does not use it, and settings to send each of them |

## For pipeline runners

```sh
nf-doctor usage .nextflow.log .nextflow.log.1 .nextflow.log.2
nf-doctor usage -json run*/.nextflow.log
```

```
process  tasks  cpus  cpus used  memory   peak    time      longest   idle cpu-h  idle GB-h
NF:SORT  3      8     1.0        32.0 GB  2.0 GB  08:00:00  00:30:00  10.5        45.0
NF:FIT   1      1     1.0        4.0 GB   3.0 GB  01:00:00  00:05:00  0.0         0.1

Reserved and not used: 10.5 CPU-hours and 45.1 GB-hours of memory.
```

| Column | From `sacct` |
|---|---|
| cpus, memory, time | The largest request (`AllocCPUS`, `ReqMem`, `Timelimit`) |
| cpus used | The busiest task's CPU time over its run time (`TotalCPU / Elapsed`) |
| peak | The largest `MaxRSS` of the job's steps, or the trace's `peak_rss` when higher |
| longest | The longest `Elapsed` |
| idle cpu-h, idle GB-h | Reserved minus used, times run time, summed over the tasks |

It then suggests smaller requests for processes with at least `-min-tasks` (default 3)
successful tasks:

```
process {
    withName: 'NF:SORT' { cpus = 2; memory = '3 GB'; time = '1h' }
}
```

- Memory is 1.5 times the largest peak and time twice the longest run, rounded up; each
  only when it is below three quarters of the request.
- CPUs only when the busiest task kept half the cores or fewer busy: 1.25 times what it
  used.
- Nothing is lowered for a resource that a task of the process ran out of in these runs.

The suggestions hold only for inputs like those measured, so give it runs with your
largest samples. They replace the pipeline's settings, including any increase on retry.
Failed, cancelled and unfinished jobs are not measured; jobs without a complete accounting
record are counted and left out.

## For site admins

```sh
nf-doctor usage -site                                  # the last 7 days
nf-doctor usage -site -since 2026-11-01 -until 2026-12-01
nf-doctor usage -site -user alice,bob -account lab
```

| Flag | Meaning |
|---|---|
| `-since T` `-until T` | The period, as `sacct -S` and `-E` take it. Default `now-7days` to `now`. |
| `-user a,b` | Only these users. Default: every user. |
| `-account a,b` | Only these Slurm accounts. |
| `-json` `-min-tasks N` | As above. |

The table gains a user column, and a total per user follows it:

```
user   process  tasks  cpus  cpus used  memory   peak    time      longest   idle cpu-h  idle GB-h
alice  NF_SORT  3      8     1.0        32.0 GB  2.0 GB  08:00:00  00:30:00  10.5        45.0
bob    FIT      1      1     1.0        4.0 GB   3.0 GB  01:00:00  00:05:00  0.0         0.1

By user:
  alice            3 tasks      10.5 idle CPU-hours      45.0 idle GB-hours
  bob              1 tasks       0.0 idle CPU-hours       0.1 idle GB-hours
```

Suggestions come as one block per user, ready to send them:

```
// for alice
process {
    withName: 'NF[_:]SORT' { cpus = 2; memory = '3 GB'; time = '1h' }
}
```

What differs from reading logs:

- **Which jobs.** Those Nextflow named: `nf-` and the task name. A pipeline that sets
  `executor.jobName` is not counted.
- **Process names.** In job names Nextflow replaces `:` (and spaces, `/` and a few other
  characters) with `_`, so `NF:SORT` shows as `NF_SORT`. The suggested selectors are
  patterns that match either, such as `NF[_:]SORT`; `withName` takes a regular
  expression.
- **Peak memory** is Slurm's `MaxRSS` only. The task traces are in the users' work
  directories and are not read.
- **Retries** are separate jobs, each counted.
- **Other users' jobs.** Slurm shows them only to operators and administrators when
  `PrivateData` in `slurm.conf` hides jobs. If every job found is your own, `usage` says
  so.
- **Size.** It reads the whole period from `sacct` in one call, for up to 10 minutes. On a
  busy site, use a shorter period.

## Exit status

| Exit status | Meaning |
|---|---|
| 0 | Summary written |
| 2 | A log could not be read, or `sacct` failed |
