# phone-status

[![ci](https://github.com/rodvieirasilva/phone-status/actions/workflows/ci.yml/badge.svg)](https://github.com/rodvieirasilva/phone-status/actions/workflows/ci.yml)

One small Go binary that reports the health of an Android phone turned home
server (or any Linux box): battery, CPU, load, memory, disk, Wi-Fi, TCP
services and pending app updates - as human-readable text or stable JSON.

It started life as `scripts/phone/phone-stats.go` in
[setup-motg8power](https://github.com/rodvieirasilva/setup-motg8power) and is now
a standalone, configurable CLI with its own release cycle and self-update.

## Install

From a release (Linux/macOS/Windows, amd64/arm64):

```bash
# pick the asset for your platform from
# https://github.com/rodvieirasilva/phone-status/releases
curl -fsSL https://github.com/rodvieirasilva/phone-status/releases/latest/download/phone-status_<version>_linux_arm64.tar.gz | tar xz
install -m 755 phone-status ~/.local/bin/
```

Or with Go:

```bash
go install github.com/rodvieirasilva/phone-status/cmd/phone-status@latest
```

On the Moto G8 Power it runs from `/data/adb/glance` and is deployed by
`setup-motg8power` (`mise run glance-build` / `glance-install`).

## Usage

```bash
phone-status                 # snapshot (same as: phone-status stats)
phone-status stats --json    # stable machine-readable output
phone-status stats --watch 2s
phone-status services        # TCP probe of configured ports
phone-status updates         # app + self release checks
phone-status update --check  # is a newer phone-status available?
phone-status update          # self-update (SHA-256 verified)
phone-status serve           # HTTP server, Glance-compatible /stats
phone-status config --init   # write the default config file
phone-status version --json
phone-status completion bash
```

Exit codes: `0` success, `1` runtime error, `2` invalid usage.

### JSON contract

`stats --json` keeps the field names used by the Glance dashboard
(`battery.percent`, `cpu.temp`, `load.percent`, ...). They are a stable
contract - see `internal/stats/types.go`.

## Configuration

The config file is TOML, loaded from
`$XDG_CONFIG_HOME/phone-status/config.toml` (or `--config`, or
`$PHONE_STATUS_CONFIG`). Precedence: **flags > environment > config file >
defaults**.

```toml
[server]
addr = "127.0.0.1:8089"
# update_command = ["su", "u0_a278", "/data/data/com.termux/files/home/bin/update-all.sh"]

[stats]
battery_path = "/sys/class/power_supply/battery"
disk_path = "/data"
wifi_interface = "wlan0"

[health]
cpu_warn = 70.0
cpu_hot = 80.0
memory_warn = 85
memory_hot = 95

[[services]]
name = "SSH"
host = "127.0.0.1"
port = 22

[[checks]]
name = "Glance"
source = "github"              # where the latest version comes from
repo = "glanceapp/glance"
version_file = "/data/adb/glance/VERSION"

[update]
enabled = true
source = "github"
repo = "rodvieirasilva/phone-status"
check_interval = "24h"  # how often releases are re-checked

[waxum]                 # WhatsApp watcher: /status and the waxum connection
url = "http://127.0.0.1:3451"
session = "home"
group = "1203630...@g.us"
command = "/status"
command_match = "exact"     # exact | contains | regex
prefix = "@phone-status"    # sender tag on every message we send

[alerts]                # battery monitor
enabled = true
interval = "10m"
battery_low = 20
quiet_start = "23:00"   # silent at night
quiet_end = "07:00"
cooldown = "6h"

[[alerts.channels]]    # where alerts go: type + details, repeatable
type = "waxum"         # reuses [waxum] url/session/token/group

# [[alerts.channels]]
# type = "http"
# [alerts.channels.http]
# url = "https://example.com/hook"
# body = '{"text":"{message}"}'
```

`source` selects how the latest version is found. Only `"github"` exists today -
it reads the latest GitHub release of `repo` - but it is validated per check
and per self update, so other sources (HTTP/JSON, git tags, ...) can be added
without changing the config shape.

`phone-status config --init` writes every option with its default, and
`phone-status config` prints the resolved configuration.

[uback]                 # UBack backup app: live progress + history
enabled = true
refresh_interval = "15s"

Environment variables: `PHONE_STATUS_CONFIG`, `PHONE_STATUS_NAME`, `PHONE_STATUS_ADDR`,
`PHONE_STATUS_FORMAT`, `PHONE_STATUS_COLOR`, `PHONE_STATUS_UPDATE_REPO`,
`PHONE_STATUS_NO_UPDATE_CHECK`, `PHONE_STATUS_WAXUM_URL`,
`PHONE_STATUS_WAXUM_TOKEN`, `PHONE_STATUS_WAXUM_SESSION`,
`PHONE_STATUS_WAXUM_GROUP`, `PHONE_STATUS_ALERTS`, `GITHUB_TOKEN` (higher API
rate limit) and `NO_COLOR`.

## HTTP server

`phone-status serve` exposes:

| Route | What |
| --- | --- |
| `/stats` | full snapshot (stats + services + cached updates) |
| `/health` | health summary |
| `/update` | POST: runs `server.update_command` (optional), redirects to `/update/live` |
| `/update/live` | full-screen page that follows the update log live |
| `/update/log` | JSON log chunk after `?offset=` (used by `/update/live`) |
| `/update/status` | text status + tail of the update log |
| `/webhook/waxum` | POST: waxum events; answers `/status` in the configured group |

`/stats` never waits on GitHub: release checks run in the background and the
last result is served (the first response after startup says `checking`).
`update.check_interval` (default daily) decides how often they are repeated;
`mail.update_check_interval` does the same for the mbsync source check.

`/webhook/waxum` sends a WhatsApp reply, so it is a mutating route. It is
protected by waxum's HMAC signature when `waxum.webhook_secret` is set
(`X-Webhook-Timestamp` + `X-Webhook-Signature`); without a secret it trusts
anything that can reach the listen address - keep it on localhost/LAN.
`serve` can register the webhook itself with `waxum.register_webhook = true`.

The reply is a snapshot: health, battery, CPU/load, RAM, disk, services up and
down, the pending updates by name, the mail backup (last sync, next run,
mbsync update), UBack (running progress or last success) and uptime.

`serve` also runs the battery monitor when `alerts.enabled = true`: it samples
the battery every `alerts.interval` and, when it drops to `alerts.battery_low`,
delivers the message to every `[[alerts.channels]]` - at most once per
`alerts.cooldown`, never inside `alerts.quiet_start`-`alerts.quiet_end`.
`alerts.notify_update` (`never`/`failure`/`always`) reports the end of a
`/update` run through the same channels.
Several services can share one waxum session, so every message phone-status
sends starts with `[waxum] prefix` (`@phone-status` by default; a waxum
channel can override it with its own `prefix`).

A channel is `type = "waxum"` (details in `[alerts.channels.waxum]`:
`url`, `session`, `chat`, optional `token`/`prefix`/`timeout` - all inherited
from `[waxum]` when omitted) or `type = "http"` with `[alerts.channels.http]`
details (`url`, `method`, `body` template with `{message}`, `content_type`,
`headers`, `timeout`).

`[waxum]` itself is the inbound watcher: it holds the connection used to
answer `/status` and to receive waxum's webhook. `command_match` decides how
a message invokes it: `exact` (default - the whole message), `contains` (the
command appears anywhere) or `regex` (`command` is the pattern, e.g.
`(?i)/status\b`).

The `/stats` payload is a drop-in replacement for the old `phone-stats`
endpoint consumed by Glance.

## Development

Requires [mise](https://mise.jdx.dev/).

```bash
mise run build       # optimized binary in dist/
mise run format      # gofmt
mise run lint        # gofmt check + go vet
mise run test        # unit + integration tests
mise run cover       # enforce >= 80% coverage
mise run test:e2e    # black-box tests of the compiled CLI
mise run dupes       # jscpd
mise run secrets     # gitleaks
mise run check       # everything
mise run media       # record docs/demo.gif with vhs (needs vhs)
```

See [AGENTS.md](AGENTS.md) for the conventions and [RELEASE.md](RELEASE.md) for
the release process.

## License

MIT - see [LICENSE](LICENSE).
