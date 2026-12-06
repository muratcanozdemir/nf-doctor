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

## With pip or uv

From the release after 0.1.0, each release carries Python wheels of the same static
binaries, for Linux on x86_64 and aarch64 (glibc or musl). They hold no Python code: the
binary is installed into the environment's `bin`. Copy the link to the wheel for your
machine from the [releases page](https://github.com/muratcanozdemir/nf-doctor/releases), then:

```sh
pip install WHEEL_URL              # into the current environment
uv tool install WHEEL_URL          # or as a tool of its own, on PATH
```

They are not on PyPI.

## With Bioconda

A recipe is in
[`packaging/bioconda`](https://github.com/muratcanozdemir/nf-doctor/tree/main/packaging/bioconda)
and is built in CI. It has not been submitted to Bioconda yet, so `conda install` does not
find nf-doctor.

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
