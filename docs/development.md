---
title: Development
---

# Development

```sh
make check       # go fix modernizers, vet, golangci-lint, tests, build
make apidoc      # regenerate docs/api.md
```

Commits follow [Conventional Commits](https://www.conventionalcommits.org/);
release-please derives versions and the changelog from them. Squash-merge feature pull
requests so each change is listed once.

## End-to-end tests

```sh
dev/up.sh        # two privileged containers running Slurm
dev/extras.sh    # slurmdbd, Java, Nextflow, Apptainer
dev/e2e.sh       # every failure mode, about 15 minutes
dev/down.sh
```

`dev/up.sh` reuses the `munge` and `slurm` Ansible roles and a node Dockerfile from
[mlops-demo](https://github.com/muratcanozdemir/mlops-demo/tree/main/infra/slurm). Point
`SLURM_INFRA` at its `infra/slurm` directory.

| Variable | Default | Meaning |
|---|---|---|
| `NFD_NODE_CPUS` | `2` | CPUs per node container (`docker run --cpus`) |
| `NFD_NODE_MEMORY` | `1500m` | Memory per node container (`docker run --memory`) |
| `UBUNTU_MIRROR` | the node image's | Ubuntu mirror for the node image |

Slurm sizes nodes from the host, not the container limits, so the tests that need a size
take it from `sinfo`.

### In CI

The `e2e` workflow runs the suite on a standard GitHub-hosted runner (4 vCPUs, 16 GB),
with nodes of 1.5 CPUs and 3 GB, in about 30 minutes. It runs on the release PR, on any
PR labelled `e2e`, and from the release workflow, where GoReleaser waits for it before
publishing binaries. It checks out mlops-demo at a fixed commit; update that commit in
`.github/workflows/e2e.yml` when the roles change.

The `ci` workflow also builds Python wheels from the snapshot binaries with
`packaging/wheel/build.py` (standard library only), installs one with pip and runs it; the
release workflow attaches wheels to each release. It also builds the Bioconda recipe in `packaging/bioconda` from the
checked-out source, with conda-build in the `condaforge/miniforge3` image.

The containers print `cgroup.procs ... Device or resource busy` from slurmstepd in job
output. This looks like an artifact of running Slurm in a container.
