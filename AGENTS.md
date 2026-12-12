# AGENTS.md

Guidelines for AI coding agents working in `phone-status`.

## Purpose

`phone-status` reports Android/Linux device stats, TCP service state and app
update availability as text or JSON, serves them over HTTP for Glance, and can
update itself from GitHub releases.

## Stack & Layout

- Go 1.25+, standard library first. The only dependency is
  `github.com/BurntSushi/toml` for config.
- `cmd/phone-status/` - thin `main`.
- `internal/cli/` - command routing, flags, HTTP server, rendering.
- `internal/config/` - TOML config, defaults, env overlay, validation.
- `internal/stats/` - `/proc` and `/sys` collectors behind the `FS` interface.
- `internal/services/` - TCP probes.
- `internal/updates/` - GitHub release checks and version comparison.
- `internal/selfupdate/` - download, checksum verification, atomic replace.
- `internal/output/` - JSON, tables, ANSI colors.
- `internal/build/` - version metadata injected with `-ldflags -X`.

## Essential Commands

```bash
mise run lint && mise run test && mise run cover && mise run test:e2e
```

Always run `mise run check` before considering work done.

## Contracts

- **JSON field names are stable.** Glance templates read `battery.percent`,
  `cpu.temp`, `load.percent`, `updates.available_text`, ... Do not rename or
  remove fields; add new ones instead.
- **Exit codes:** 0 success, 1 runtime error, 2 invalid usage.
- **stdout is for data, stderr for diagnostics.** `--json` output on stdout
  must stay parseable; warnings go to stderr.
- **Config precedence:** flags > environment > config file > defaults. Every
  new knob belongs in all four layers (flag, env when sensible, TOML field,
  default).
- New behavior needs tests. Coverage across `./internal/...` must stay >= 80%.

## Security Guardrails

- No secrets in the repo. Tokens come from `GITHUB_TOKEN` at runtime.
- Never pass secrets as CLI flags (they leak into `ps`); use env vars.
- Invoke subprocesses with argument arrays, never through a shell string.
- Self updates must verify the SHA-256 checksum before replacing the binary
  and must write atomically (temp file + rename).
- The HTTP update endpoint is unauthenticated by design on a LAN/tailnet box;
  document any new mutating route in the README.
