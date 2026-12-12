#!/usr/bin/env bash
# Enforce the minimum statement coverage for the internal packages.
set -euo pipefail
cd "$(dirname "$0")/.."

min="${MIN_COVERAGE:-80}"
go test -coverprofile=coverage.out -covermode=atomic ./internal/... >/dev/null
total="$(go tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"
awk -v total="$total" -v min="$min" 'BEGIN {
	if (total + 0 < min + 0) {
		printf "coverage %.1f%% is below the %.0f%% minimum\n", total, min
		exit 1
	}
	printf "coverage %.1f%% meets the %.0f%% minimum\n", total, min
}'
