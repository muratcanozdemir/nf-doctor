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

A squash merge makes one commit, so by default a pull request is one line in the
changelog, its title. To list each change of a larger pull request, end its description
with an override section, one conventional commit per change; release-please reads it,
instead of the commit message, when it next runs, so it can be edited after the merge too
(until the release is made):

```
BEGIN_COMMIT_OVERRIDE
feat: usage -site reads every user's jobs from accounting, for admins
fix: explain counts a job pending under squeue that sacct does not know
END_COMMIT_OVERRIDE
```

## Dependencies

Dependabot (`.github/dependabot.yml`) opens weekly pull requests for the GitHub Actions
(all in one), Go modules, the image the Bioconda recipe is built in
(`packaging/bioconda/Dockerfile`), Ansible for the test cluster (`dev/requirements.txt`)
and EasyBuild for CI (`packaging/easybuild/requirements.txt`). Those that change the test
cluster are labelled `e2e`, which runs the suite.

Dependabot cannot update these; update them by hand:

| What | Where |
|---|---|
| Nextflow, Apptainer (with their checksums) | `dev/extras.sh` |
| The mlops-demo commit the cluster is built from | `.github/workflows/e2e.yml` |
| golangci-lint, GoReleaser | `Makefile`, `.github/workflows/ci.yml`, `.github/workflows/release.yml` |
| Spack | the `spack` job in `.github/workflows/ci.yml` |
| Versions and checksums of the packages offered elsewhere | `packaging/` |

## Releases

Merging the release pull request runs the `release` workflow:

1. release-please tags the release and writes its notes.
2. The end-to-end suite runs on the tagged commit.
3. GoReleaser builds and publishes the archives and `checksums.txt`; Python wheels of the
   same binaries are built with `packaging/wheel/build.py` and attached; and a build
   provenance attestation is signed for each file (`actions/attest`).
4. The wheels attached to the release are published to PyPI, when enabled (below).
5. On x86_64 and aarch64 runners, the published archive and wheel, and the PyPI package,
   are downloaded, verified with `gh attestation verify`, installed and run.
6. A pull request raises the Spack package and the EasyBuild easyconfig to the release,
   with the sha256 of the tag's source tarball (`packaging/bump.py`). GitHub starts no
   workflow for a pull request a workflow opened: close and reopen it to run CI, whose
   `spack` and `easybuild` jobs build the release.

### Enabling PyPI

Publishing uses PyPI's trusted publishing: PyPI accepts a token GitHub issues to this
workflow, and no password or API token is stored. Once:

1. On PyPI, at <https://pypi.org/manage/account/publishing/>, add a pending publisher: project
   `nf-doctor`, owner `muratcanozdemir`, repository `nf-doctor`, workflow `release.yml`,
   environment `pypi`.
2. On GitHub, create the environment `pypi` (*Settings → Environments*), and set the
   repository variable `PYPI_PUBLISH` to `true` (*Settings → Secrets and variables →
   Actions → Variables*).

Until the variable is set, the PyPI job is skipped and the rest of the release runs.

## End-to-end tests

```sh
dev/up.sh        # two privileged containers running Slurm
dev/extras.sh    # slurmdbd, Java, Nextflow, Apptainer
dev/e2e.sh       # every failure mode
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
with nodes of 1.5 CPUs and 3 GB. It runs on the release PR, on any
PR labelled `e2e`, and from the release workflow, where GoReleaser waits for it before
publishing binaries. It checks out mlops-demo at a fixed commit; update that commit in
`.github/workflows/e2e.yml` when the roles change.

The `ci` workflow also builds Python wheels from the snapshot binaries with
`packaging/wheel/build.py` (standard library only), installs one with pip and runs it; the
release workflow attaches wheels to each release. It also builds the Bioconda recipe in `packaging/bioconda` from the
checked-out source, with conda-build in the `condaforge/miniforge3` image, and installs
the Spack package (`packaging/spack`) and the EasyBuild easyconfig (`packaging/easybuild`),
which build the released source they name.

The containers print `cgroup.procs ... Device or resource busy` from slurmstepd in job
output. This looks like an artifact of running Slurm in a container.
