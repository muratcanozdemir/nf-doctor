---
title: Install
---

# Install

## Requirements

Run nf-doctor on a Slurm submit host, as the user who runs the pipeline.

| Needed by | Requirement |
|---|---|
| all | Slurm client tools |
| `explain`, `usage` | Slurm accounting (`sacct`), and the work directory mounted on this host |
| `usage -site` | for other users' jobs, Slurm operator or administrator rights where `PrivateData` hides jobs |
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

Releases are also published to [PyPI](https://pypi.org/project/nf-doctor/) once that is
enabled for the project; until the first one is there, use the wheel's link:

```sh
pip install nf-doctor
uv tool install nf-doctor
```

## With Bioconda

A recipe is in
[`packaging/bioconda`](https://github.com/muratcanozdemir/nf-doctor/tree/main/packaging/bioconda)
and is built in CI. It has not been submitted to Bioconda yet, so `conda install` does not
find nf-doctor.

## With Spack or EasyBuild

For sites that install software as environment modules: a Spack package in
[`packaging/spack`](https://github.com/muratcanozdemir/nf-doctor/tree/main/packaging/spack)
and an EasyBuild easyconfig in
[`packaging/easybuild`](https://github.com/muratcanozdemir/nf-doctor/tree/main/packaging/easybuild).
Both build from the released source, and CI installs both. Neither is in Spack's or
EasyBuild's own repositories yet, so use them from a checkout:

```sh
spack repo add nf-doctor/packaging/spack/spack_repo/nf_doctor
spack install nf-doctor

eb nf-doctor/packaging/easybuild/nf-doctor-0.3.0.eb --robot
```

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

## Checking where a file came from

`checksums.txt` comes from the same place as the archives, so it shows that a download is
complete, not who built it. From the release after 0.2.0, the release workflow also signs
a provenance statement for each archive, wheel and `checksums.txt`: that it was built by
this repository's release workflow, from which commit. With the GitHub CLI:

```sh
gh attestation verify nf-doctor_*_linux_amd64.tar.gz --repo muratcanozdemir/nf-doctor
gh attestation verify nf_doctor-*.whl --repo muratcanozdemir/nf-doctor
```

After each release is published, the workflow downloads the published archive and wheel
on x86_64 and aarch64, verifies them this way, installs them and checks the version they
report; and the same from PyPI when it publishes there.
