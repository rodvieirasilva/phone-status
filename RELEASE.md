# Releasing phone-status

## Versioning

[SemVer](https://semver.org/) tags `vMAJOR.MINOR.PATCH` on `main`. The version
is injected into the binary at build time (no version file to bump):

```
v1.2.3  ->  build.Version = v1.2.3
```

`phone-status version` shows version, commit, UTC build timestamp, Go version,
platform and the release URL; `version --json` exposes the same fields.

## Pre-release checks

1. `mise run check` - lint, tests, coverage >= 80%, E2E, duplication, gitleaks.
2. Update `README.md` if flags, config keys or JSON fields changed.
3. Cross-compile sanity (GoReleaser does this in CI, but check locally):
   `GOOS=linux GOARCH=arm64 go build ./cmd/phone-status`.
4. Confirm the working tree is clean and CI is green on `main`.

## Tag and publish

```bash
git tag -a v0.2.0 -m "phone-status v0.2.0"
git push origin v0.2.0
```

Pushing a `v*` tag triggers `.github/workflows/release.yml`, which runs
GoReleaser: it builds linux/darwin/windows on amd64/arm64, writes archives
named `phone-status_<version>_<os>_<arch>.tar.gz` (zip on Windows), publishes
`phone-status_<version>_checksums.txt` and creates the GitHub release with the
changelog.

## Post-release verification

```bash
gh release view v0.2.0 --repo rodvieirasilva/phone-status
phone-status update --check      # from an installed older binary
phone-status update --dry-run
```

On the phone, `mise run glance-build` in `setup-motg8power` can point at the
new release.

## Rollback

GoReleaser releases are immutable from the CLI's point of view, but a broken
release can be:

1. Marked as a pre-release / deleted on GitHub (`gh release delete vX.Y.Z`).
2. Followed by a fixed patch release; self-update always compares numerically,
   so a higher tag wins.
3. Reinstalled manually from a known-good asset + checksum.
