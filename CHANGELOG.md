# Changelog

## [0.3.0](https://github.com/muratcanozdemir/nf-doctor/compare/v0.2.0...v0.3.0) (2026-12-06)


### Features

* **release:** sign build provenance for archives and wheels, and publish wheels to PyPI ([b8537b6](https://github.com/muratcanozdemir/nf-doctor/commit/b8537b6dda6de0ae0543542db2adb2570b57981e))
* **usage:** -site reads every user's Nextflow jobs from Slurm accounting, for admins ([b8537b6](https://github.com/muratcanozdemir/nf-doctor/commit/b8537b6dda6de0ae0543542db2adb2570b57981e))

## [0.2.0](https://github.com/muratcanozdemir/nf-doctor/compare/v0.1.0...v0.2.0) (2026-12-06)


### Features

All in [#5](https://github.com/muratcanozdemir/nf-doctor/issues/5) ([39b6caa](https://github.com/muratcanozdemir/nf-doctor/commit/39b6caad704817ec3b1cbd28ed60a53dc364bd49)):

* **explain:** for a run that is waiting, say why each job is pending (Slurm's reason, from `squeue`), and which will never start, such as a job over the partition's time limit
* **explain:** `-json` writes the report as JSON
* **explain:** `-bundle FILE.tar.gz` writes a support bundle for the cluster admins: the report, the end of the log, configuration, accounting, cluster state and the failed tasks' files, with secrets redacted
* **usage:** new command: what the successful tasks of one or more runs asked Slurm for against what they used, per process, with smaller requests where they are safe
* **preflight:** compare `process.resourceLimits` with the largest node and the longest time limit of the partitions in use
* **preflight:** warn when a test profile is active
* **preflight:** check that the dry run's local input files are readable from a compute node
* **preflight:** the dry run links inputs instead of copying them, whatever the pipeline's `stageInMode`
* **examples:** `examples/site/on-error.config` runs `explain` from `workflow.onError`
* **packaging:** Python wheels for Linux x86_64 and aarch64 on each release, for `pip` and `uv`
* **packaging:** a Bioconda recipe in `packaging/bioconda`, built in CI

## 0.1.0 (2026-12-06)


### Features

* add preflight and explain commands for Nextflow on Slurm ([b4ca43f](https://github.com/muratcanozdemir/nf-doctor/commit/b4ca43fe095b849a39bbb20f3654fc2aa9ccaf07))
* check each process's request and explain what stopped a run ([#4](https://github.com/muratcanozdemir/nf-doctor/issues/4)) ([2c622cd](https://github.com/muratcanozdemir/nf-doctor/commit/2c622cd976d94cee2dd1dda4f1cb7bf098700065))
* handle edge cases in preflight and explain, add docs site ([#3](https://github.com/muratcanozdemir/nf-doctor/issues/3)) ([192c044](https://github.com/muratcanozdemir/nf-doctor/commit/192c044e6fe137ffc4b808564232940048461217))
