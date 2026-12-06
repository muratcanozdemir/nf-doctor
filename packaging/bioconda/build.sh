#!/usr/bin/env bash
set -euo pipefail
export CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -X main.version=${PKG_VERSION}" -o "${PREFIX}/bin/nf-doctor" ./cmd/nf-doctor
