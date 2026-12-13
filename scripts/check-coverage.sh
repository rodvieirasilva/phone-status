#!/usr/bin/env bash
# Enforce the minimum statement coverage for the internal packages.
set -euo pipefail
cd "$(dirname "$0")/.."

min="${MIN_COVERAGE:-80}"
# Own profile file: the test task also writes coverage.out and both tasks run
# in parallel under `mise run check`.
profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT
go test -coverprofile="$profile" -covermode=atomic ./internal/... >/dev/null
total="$(go tool cover -func="$profile" | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"
awk -v total="$total" -v min="$min" 'BEGIN {
	if (total + 0 < min + 0) {
		printf "coverage %.1f%% is below the %.0f%% minimum\n", total, min
		exit 1
	}
	printf "coverage %.1f%% meets the %.0f%% minimum\n", total, min
}'
