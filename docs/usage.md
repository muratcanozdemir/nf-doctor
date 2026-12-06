---
title: usage
---

# usage

```sh
nf-doctor usage .nextflow.log .nextflow.log.1 .nextflow.log.2
nf-doctor usage -json run*/.nextflow.log
```

For site admins and pipeline maintainers: what the successful tasks of one or more runs
asked Slurm for, against what they used, per process. Processes with the most reserved
and unused resources come first.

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

| Exit status | Meaning |
|---|---|
| 0 | Summary written |
| 2 | A log could not be read, or `sacct` failed |
