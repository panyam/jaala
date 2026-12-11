#!/usr/bin/env bash
# What local-ci's pre-push hook runs while CI runs on GitHub: the fast part of the test group,
# gofmt over every module and go vet at the root. `make ci` runs the rest.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
out=$(gofmt -l .)
if [ -n "$out" ]; then echo "gofmt needed:"; echo "$out"; exit 1; fi
go vet ./...
