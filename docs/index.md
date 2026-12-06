---
title: nf-doctor
---

# nf-doctor

For people who run Nextflow pipelines on Slurm.

- **`nf-doctor preflight`** checks, before a run, the things that depend on your site:
  whether Slurm accepts what each process will ask for, retries included, shared
  directories, and container images.
- **`nf-doctor explain`** reads `.nextflow.log` after a run and names why it failed: the
  task that stopped it, apart from the tasks cancelled as a result, with the memory and
  time used and the configuration to change. For a run that is waiting, it says why each
  job is pending, and which will never start. It uses Slurm accounting and the task work
  directories, and can write a redacted bundle for the cluster admins.
- **`nf-doctor usage`** compares what successful runs asked Slurm for with what they used,
  per process, and suggests smaller requests: from your logs if you run pipelines, or,
  for admins, from every user's jobs in Slurm's accounting.

It is one static binary. Its rules are fixed and it sends nothing anywhere.

```console
$ nf-doctor explain

OOM (job 2)
  Ran out of memory: Slurm's cgroup limit was reached (requested 50M). Raise the process memory.
  slurm: OUT_OF_MEMORY 0:125 on nfd-node1
  .exitcode: 137
  work dir: /shared/alice/f/work/c9/1de95ed0ace56ec1dc94042e7bb0df
```

**Status:** early prototype. It has been tested against Nextflow 25.10.0, Slurm 23.11 and
Apptainer 1.6.0 on a two-node cluster running in containers, not yet on a production site.
See [limitations](limitations.md).

Start with [installation](install.md).
