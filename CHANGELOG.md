# Changelog

## [0.4.0](https://github.com/muratcanozdemir/nf-doctor/compare/v0.3.0...v0.4.0) (2026-12-09)


### Features

* **explain:** name more Nextflow, task and command errors ([5df2435](https://github.com/muratcanozdemir/nf-doctor/commit/5df243583c17bd171373ba6c23f5c8a8f85f3a3f))
* **explain:** name more Nextflow, task and command errors ([1c87e81](https://github.com/muratcanozdemir/nf-doctor/commit/1c87e81abc7142e328f185f28b8901a95362ef6a))
* **explain:** name more Nextflow, task and command errors ([f0013ed](https://github.com/muratcanozdemir/nf-doctor/commit/f0013ed2bc31fc23417543d05f2c8c56cbcf1e45))
* **explain:** report running jobs that use almost no CPU time ([5df2435](https://github.com/muratcanozdemir/nf-doctor/commit/5df243583c17bd171373ba6c23f5c8a8f85f3a3f))
* **explain:** report running jobs that use almost no CPU time ([1c87e81](https://github.com/muratcanozdemir/nf-doctor/commit/1c87e81abc7142e328f185f28b8901a95362ef6a))
* **explain:** report running jobs that use almost no CPU time ([f0013ed](https://github.com/muratcanozdemir/nf-doctor/commit/f0013ed2bc31fc23417543d05f2c8c56cbcf1e45))
* **packaging:** Spack package and EasyBuild easyconfig ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **preflight:** -images reached pulls only the images the run will use ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight,explain:** detect overridden settings, failed publishes and more failure causes ([f554bbb](https://github.com/muratcanozdemir/nf-doctor/commit/f554bbb05ddd041f45486b4234f6c19a0db618db))
* **preflight:** a table of known Nextflow bugs, by version ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight:** compare container and clusterOptions, report unread config files ([5df2435](https://github.com/muratcanozdemir/nf-doctor/commit/5df243583c17bd171373ba6c23f5c8a8f85f3a3f))
* **preflight:** compare container and clusterOptions, report unread config files ([1c87e81](https://github.com/muratcanozdemir/nf-doctor/commit/1c87e81abc7142e328f185f28b8901a95362ef6a))
* **preflight:** compare container and clusterOptions, report unread config files ([f0013ed](https://github.com/muratcanozdemir/nf-doctor/commit/f0013ed2bc31fc23417543d05f2c8c56cbcf1e45))
* **preflight:** compare Slurm's job-count limits with executor.queueSize ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **preflight:** partition QOS limits in the job-limit check ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight:** say when an unreadable input is the pipeline's own file ([7db1675](https://github.com/muratcanozdemir/nf-doctor/commit/7db1675ed156fa0f85bcae67a914c7af6b6fa020))
* **preflight:** say where the dry run stopped reaching processes ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight:** warn about config selectors that match nothing ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **preflight:** warn about config selectors that match nothing ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **preflight:** warn about config selectors that match nothing ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **preflight:** warn about config selectors that match nothing ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **preflight:** warn about config selectors that match nothing ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* raise failure-KB coverage (overridden settings, failed publishes, more causes) ([4ff042e](https://github.com/muratcanozdemir/nf-doctor/commit/4ff042e06534880017d828166b6c88cf60c31285))
* recognise more failures and say how to fix them ([#14](https://github.com/muratcanozdemir/nf-doctor/issues/14)) ([0ce9523](https://github.com/muratcanozdemir/nf-doctor/commit/0ce9523d76e59c2f33858a30aafec248f00d21e7))
* **usage:** -site reads a day at a time and breaks down by work directory ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **usage:** -site totals by Slurm account, and -csv for spreadsheets ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))


### Bug Fixes

* **explain:** diagnose untrusted certificates, failed includes and Docker 29's missing daemon ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **explain:** diagnose untrusted certificates, failed includes and Docker 29's missing daemon ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **explain:** diagnose untrusted certificates, failed includes and Docker 29's missing daemon ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **explain:** diagnose untrusted certificates, failed includes and Docker 29's missing daemon ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **explain:** diagnose untrusted certificates, failed includes and Docker 29's missing daemon ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* **explain:** do not report a job that never started as "on None assigned" ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **explain:** do not report a job that never started as "on None assigned" ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **explain:** do not report a job that never started as "on None assigned" ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **explain:** do not report a job that never started as "on None assigned" ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **explain:** do not report a job that never started as "on None assigned" ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* **explain:** match each retry to the attempt it replaced, not by task name ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **explain:** widen the wording of rules that named a wrong cause ([5df2435](https://github.com/muratcanozdemir/nf-doctor/commit/5df243583c17bd171373ba6c23f5c8a8f85f3a3f))
* **explain:** widen the wording of rules that named a wrong cause ([1c87e81](https://github.com/muratcanozdemir/nf-doctor/commit/1c87e81abc7142e328f185f28b8901a95362ef6a))
* **explain:** widen the wording of rules that named a wrong cause ([f0013ed](https://github.com/muratcanozdemir/nf-doctor/commit/f0013ed2bc31fc23417543d05f2c8c56cbcf1e45))
* **preflight:** a missing tool in an eval() output no longer stops the dry run ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **preflight:** do not list a pulled image as skipped with -images reached ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **preflight:** do not list a pulled image as skipped with -images reached ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **preflight:** do not list a pulled image as skipped with -images reached ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **preflight:** do not list a pulled image as skipped with -images reached ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **preflight:** do not list a pulled image as skipped with -images reached ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* **preflight:** follow the enabled container engine's options, so Singularity runs are checked as they run ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **preflight:** follow the enabled container engine's options, so Singularity runs are checked as they run ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **preflight:** follow the enabled container engine's options, so Singularity runs are checked as they run ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **preflight:** follow the enabled container engine's options, so Singularity runs are checked as they run ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **preflight:** follow the enabled container engine's options, so Singularity runs are checked as they run ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* **preflight:** keep eval() outputs working in the dry run's failing and stub-less tasks ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **preflight:** name cached images exactly as Nextflow does ([8c8f4fa](https://github.com/muratcanozdemir/nf-doctor/commit/8c8f4fab2a25720cb46f120f0561834a24d0d45c))
* **preflight:** pull images from apptainer.registry, as Nextflow does ([1c91c67](https://github.com/muratcanozdemir/nf-doctor/commit/1c91c67266e3162e54d057af9ae70b9e66ba2c91))
* **preflight:** quote Nextflow's error for an includeConfig it cannot read ([aad9bd4](https://github.com/muratcanozdemir/nf-doctor/commit/aad9bd490a34f6e3790bec12a1a4620a70db9e8e))
* **preflight:** quote Nextflow's error for an includeConfig it cannot read ([520e324](https://github.com/muratcanozdemir/nf-doctor/commit/520e324f506afc9e96846e4543692e1739e48b3d))
* **preflight:** quote Nextflow's error for an includeConfig it cannot read ([599e786](https://github.com/muratcanozdemir/nf-doctor/commit/599e786291abc7eb39130515edc1433463e4c40c))
* **preflight:** quote Nextflow's error for an includeConfig it cannot read ([bc7e5df](https://github.com/muratcanozdemir/nf-doctor/commit/bc7e5dfd6eb899e15f7f40ad1711c7f262da3a1d))
* **preflight:** quote Nextflow's error for an includeConfig it cannot read ([2b3ea4a](https://github.com/muratcanozdemir/nf-doctor/commit/2b3ea4ad2bc2722883472a6cb654f2cc0acfa15a))
* **preflight:** read a negative job limit as no limit ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight:** read executor.queueSize = 0 as no limit, as Nextflow does from 23.10.0 ([f1e1aad](https://github.com/muratcanozdemir/nf-doctor/commit/f1e1aadb891babc624ccf9507774ed519ef06aa8))
* **preflight:** when no submit slot is left, say to wait, not to lower queueSize ([8c8f4fa](https://github.com/muratcanozdemir/nf-doctor/commit/8c8f4fab2a25720cb46f120f0561834a24d0d45c))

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
