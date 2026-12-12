---
name: phone-status
description: Report Android/Linux phone stats, TCP service state and app update availability with the phone-status CLI, including Glance-compatible JSON and self updates.
---

# phone-status

Use `phone-status` to inspect a phone/home-lab server or to check/update its
own release.

## Core commands

| Command | Use |
| --- | --- |
| `phone-status stats --json` | full snapshot: battery, cpu, uptime, load, memory, disk, net, services, health |
| `phone-status services --json` | TCP up/down per configured service |
| `phone-status updates --json` | configured apps + self, compared with GitHub releases |
| `phone-status update --check --json` | is a newer phone-status available? |
| `phone-status update --dry-run` | resolve the asset without installing |
| `phone-status update --yes` | install the latest release (checksum + atomic replace) |
| `phone-status serve` | HTTP `/stats` for Glance |
| `phone-status config --json` | resolved configuration |
| `phone-status version --json` | version, commit, build date, platform, release URL |

## Contract

- `--json` output goes to stdout and is stable; diagnostics go to stderr.
- Exit codes: `0` success, `1` runtime error, `2` invalid usage.
- Config precedence: flags > `PHONE_STATUS_*` env vars > TOML file > defaults.
- No secrets are needed. `GITHUB_TOKEN` only raises the GitHub API rate limit.
- `update` verifies SHA-256 and replaces the binary atomically; use
  `--dry-run` when you only want to inspect.

## Example

```bash
phone-status stats --json | jq '.health.text, .battery.percent'
phone-status services --json | jq '.[] | select(.up | not)'
phone-status updates --json | jq '.apps[] | select(.state == "new")'
phone-status update --check --json
```
