# nf-doctor

Checks a Slurm site before a Nextflow run, and explains failures after one.
Early prototype, tested only on the dev cluster below.

## Install

    go install github.com/muratcanozdemir/nf-doctor/cmd/nf-doctor@latest

Releases also carry static Linux binaries to copy to a login node.

## Use

    nf-doctor preflight -work /shared/me [-partition p] [-cpus 8] [-mem 32G] [-time 12:00:00]
                        [-cache DIR] [-pipeline main.nf [-profile p]]
    nf-doctor explain [-log .nextflow.log]

Exit status: 0 nothing wrong, 1 problems found, 2 could not check.

`preflight`:
- asks the scheduler about the largest request (`sbatch --test-only`) and submits a short
  probe job per partition. You supply the requests; they are not yet read from the
  pipeline. One node per partition is checked.
- with `-pipeline`, flags known Nextflow bugs the configuration would trigger, lists
  containers with `nextflow inspect`, pulls any that are not cached on the launch host
  (where Nextflow pulls them), and checks on a compute node that each runs `/bin/bash`
  (which Nextflow needs), using any configured `runOptions`. Test pulls are discarded.

`explain` matches jobs in `.nextflow.log` with `sacct` and `.exitcode` using fixed rules.
It needs Slurm accounting. Nothing is sent anywhere.

## Develop

    make check       # go fix modernizers, vet, golangci-lint, tests, build
    make snapshot    # local GoReleaser build

Commits follow [Conventional Commits](https://www.conventionalcommits.org/);
release-please derives versions and the changelog from them.

### Dev cluster

    dev/up.sh       # two privileged containers running Slurm
    dev/extras.sh   # slurmdbd, Java, Nextflow, Apptainer
    dev/down.sh

`dev/up.sh` reuses Ansible roles and a node Dockerfile from a Slurm playbook outside this
repository. Point `SLURM_INFRA` at it (default `~/mlops-demo/infra/slurm`).

The containers print `cgroup.procs ... Device or resource busy` from slurmstepd in job
output. This looks like an artifact of running Slurm in a container.
Logs under `internal/explain/testdata` come from real failed runs on this cluster.
