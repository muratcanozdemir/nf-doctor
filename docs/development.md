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

`dev/up.sh` reuses the `munge` and `slurm` Ansible roles and a node Dockerfile from a
playbook outside this repository. Point `SLURM_INFRA` at it. The e2e suite is therefore
not part of CI.

The containers print `cgroup.procs ... Device or resource busy` from slurmstepd in job
output. This looks like an artifact of running Slurm in a container.
