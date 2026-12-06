# Examples

| Directory | What it shows |
|---|---|
| [`failures/`](failures) | A pipeline with four deliberate failures for trying `explain` |
| [`site/`](site) | A Slurm and Apptainer configuration, and a launch script that runs `preflight` first |

## failures

```sh
cd examples/failures
nextflow run main.nf --case memory
nf-doctor explain
```

Cases: `memory`, `command`, `time`, `retry`.

## site

Copy `site/nextflow.config` next to your pipeline, adjust the paths, then:

```sh
examples/site/launch.sh /shared/me/work main.nf
```
