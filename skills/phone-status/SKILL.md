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
| `phone-status serve` | HTTP `/stats` for Glance, plus waxum alerts and `/status` when configured |
| `phone-status config --json` | resolved configuration |
| `phone-status version --json` | version, commit, build date, platform, release URL |

## Contract

- `--json` output goes to stdout and is stable; diagnostics go to stderr.
- Exit codes: `0` success, `1` runtime error, `2` invalid usage.
- Config precedence: flags > `PHONE_STATUS_*` env vars > TOML file > defaults.
- No secrets are needed. `GITHUB_TOKEN` only raises the GitHub API rate limit.
- `update` verifies SHA-256 and replaces the binary atomically; use
  `--dry-run` when you only want to inspect.

## WhatsApp alerts

`serve` talks to a [waxum](https://github.com/imtaqin/waxum) WhatsApp gateway
when `[waxum]` is configured (`url`, `session`, `group`; token from
`PHONE_STATUS_WAXUM_TOKEN`):

- `[alerts] enabled = true` notifies every `[[alerts.channels]]` when the
  battery drops to `battery_low`, respecting `quiet_start`/`quiet_end` and
  `cooldown`. Channels are `type = "waxum"` (details in
  `[alerts.channels.waxum]`, inherited from `[waxum]` when omitted) or
  `type = "http"` (details in `[alerts.channels.http]`: url, method, body
  template with `{message}`). `alerts.notify_update` reports `/update`
  completion (`never`, `failure`, `always`), and `/stats` exposes the run as
  `updater.running` / `updater.state` for the dashboard.
- `/webhook/waxum` (waxum webhook) answers `waxum.command` (default
  `/status`) in the group with a snapshot reply (health, battery, CPU, RAM,
  disk, services, pending updates by name, mail, UBack, uptime) - `[waxum]`
  is the watcher for that command. `waxum.command_match` is `exact`
  (default), `contains` or `regex` (command as the pattern). Messages are
  signed with `waxum.prefix` (`@phone-status` by default) since the session
  is shared.

## Example

```bash
phone-status stats --json | jq '.health.text, .battery.percent'
phone-status services --json | jq '.[] | select(.up | not)'
phone-status updates --json | jq '.apps[] | select(.state == "new")'
phone-status update --check --json
```
