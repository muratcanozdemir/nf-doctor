---
title: Install
---

# Install

## Requirements

Run nf-doctor on a Slurm submit host, as the user who runs the pipeline.

| Needed by | Requirement |
|---|---|
| both | Slurm client tools |
| `explain` | Slurm accounting (`sacct`), and the work directory mounted on this host |
| `preflight` | a work directory shared with compute nodes |
| `preflight -pipeline` | `nextflow`, and `apptainer` or `singularity` for container checks |

## With Go

```sh
go install github.com/muratcanozdemir/nf-doctor/cmd/nf-doctor@latest
```

## From a release

Releases carry static Linux binaries for amd64 and arm64, so you can copy one file to a
login node. Download the archive and `checksums.txt` from the
[releases page](https://github.com/muratcanozdemir/nf-doctor/releases), then:

```sh
sha256sum --check --ignore-missing checksums.txt
tar -xzf nf-doctor_*_linux_amd64.tar.gz nf-doctor
./nf-doctor version
```
