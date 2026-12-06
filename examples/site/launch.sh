#!/usr/bin/env bash
# Launch a pipeline only if the site checks pass, and explain it if it fails.
# Usage: launch.sh /shared/me/work main.nf [nextflow run options]
set -euo pipefail
work=$1 pipeline=$2
shift 2

# Any status but 0 stops here: 1 is a problem, 2 means something went unchecked.
nf-doctor preflight -work "$work" -pipeline "$pipeline"

if ! nextflow run "$pipeline" -work-dir "$work" "$@"; then
    nf-doctor explain || true
    exit 1
fi
