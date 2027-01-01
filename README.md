# Tekno LLM Router

> One local API endpoint for every AI application on your machine, with a single
> admin screen, named route groups, real cost tracking and strict limit
> enforcement.

**Türkçe doküman: [README.tr.md](README.tr.md)** · **Sürüm / Version: `4.8.0`**

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go)](https://go.dev)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey)]()
[![License](https://img.shields.io/badge/license-see%20LICENSE-blue)]()

---

## Table of contents

- [What it is](#what-it-is)
- [Screenshots](#screenshots)
- [Why use it](#why-use-it)
- [Quick start](#quick-start)
- [Providers](#providers)
- [Route groups (your own model names)](#route-groups-your-own-model-names)
- [Model check and cost research](#model-check-and-cost-research)
- [What clients see in `/v1/models`](#what-clients-see-in-v1models)
- [Connecting clients](#connecting-clients)
- [Basic and Advanced modes](#basic-and-advanced-modes)
- [Command line and text interface](#command-line-and-text-interface)
- [Sharing to other machines](#sharing-to-other-machines)
- [Limits](#limits)
- [Backup: export and import](#backup-export-and-import)
- [Claude Code bridge](#claude-code-bridge)
- [Free resources](#free-resources)
- [Security model](#security-model)
- [Command reference](#command-reference)
- [Configuration](#configuration)
- [Building from source](#building-from-source)
- [Packages](#packages)
- [How it works](#how-it-works)
- [Gaps and limits](#gaps-and-limits)
- [FAQ](#faq)
- [License](#license)

---

## What it is

Tekno LLM Router is a **single self-contained binary** that runs on your own
machine and exposes one OpenAI-compatible API (`/v1`) plus one Anthropic-style
API and one Gemini-style API. Your applications talk to the router; the router
talks to whatever providers you configured.

```
┌──────────────┐   ┌────────────────┐   ┌───────────────────────┐
│ Claude Code  │   │  OpenWebUI     │   │  Cline / Continue     │
│ Cursor       │──▶│  Tekno Router  │──▶│  Anthropic / OpenAI   │
│ Hermes       │   │  127.0.0.1:8787│   │  Google / DashScope   │
│ your scripts │   └────────────────┘   │  OpenRouter / LM Studio│
└──────────────┘            │           │  Command Code          │
                            │           │  Claude Code (abonelik)│
                    ┌───────▼────────┐  └───────────────────────┘
                    │ Admin  :8788   │
                    │ SQLite + JSON  │
                    └────────────────┘
```

Key properties:

- **One binary, no dependencies.** No cgo, no Node, no Docker. SQLite is embedded.
- **No cloud account.** Keys, usage and configuration stay on your machine.
- **Three API shapes at once.** OpenAI Chat Completions, Anthropic Messages and
  Gemini `generateContent` are accepted on the same port.
- **Your own route names.** Create `auto`, `code`, `chat`, `fast`, `best`, or any
  name you like; list the models you want in the order you want.
- **Real cost data.** Official pricing pages are parsed into per-million-token
  prices, and capability/price labels are shown per model.
- **Strict limits.** Per-provider and per-person request/token limits are checked
  *before* the request leaves the machine, with `429` + `Retry-After`.
- **No telemetry, no self-update, no phone-home.**

---

## Screenshots

Real screenshots from a clean demo instance (no personal data).

**Browser interface** (Desktop and Desktop + CLI editions)

### Overview — connection info, one-click API key, usage cards
![Overview](docs/screenshots/en-overview.png)

### Providers — model check, refresh schedule, compact provider cards
![Providers](docs/screenshots/en-providers.png)

### Routing — named groups, provider tree with capability and price labels
![Routing](docs/screenshots/en-routing.png)

### Limits — per-provider request/token limits
![Limits](docs/screenshots/en-limits.png)

### Settings — feature flags and full configuration export/import
![Settings](docs/screenshots/en-settings.png)

### Mobile layout
<img src="docs/screenshots/en-mobile.png" width="320" alt="Mobile layout">

**Command line and text interface** — `llm-router tui` and `llm-router <command>` (CLI and Desktop + CLI editions). Captured from a demo instance filled with made-up data.

### Text interface — daily and monthly charts, number tiles, rankings, live requests
![Text interface: dashboard](docs/screenshots/en-tui-dashboard.png)

### Text interface — keys, providers, routing and requests tabs
<table>
<tr>
<td><img src="docs/screenshots/en-tui-keys.png" alt="Text interface: keys tab"></td>
<td><img src="docs/screenshots/en-tui-providers.png" alt="Text interface: providers tab"></td>
</tr>
<tr>
<td><img src="docs/screenshots/en-tui-routing.png" alt="Text interface: routing tab"></td>
<td><img src="docs/screenshots/en-tui-requests.png" alt="Text interface: requests tab"></td>
</tr>
</table>

### Command line — `status`, `keys list`, `requests`
![Command line](docs/screenshots/en-cli-commands.png)

---

## Why use it

| Problem | What the router does |
|---|---|
| Every app needs its own API key and base URL | One endpoint, one key, many providers |
| You do not know which model fits which job | Named route groups with ordered fallbacks |
| A provider goes down mid-task | Automatic fallback to the next model in the group |
| You cannot tell what a model actually costs | Official per-token prices + capability/price labels |
| Someone shares your key and burns your quota | Per-key request/token limits, rate limit, expiry, revoke |
| You want a local model for sensitive text | Mark providers local; sensitive requests never leave the machine |
| Each tool speaks a different API shape | OpenAI, Anthropic and Gemini inputs on one port |

---

## Quick start

### Pick an edition

Every release ships the same router in three editions. They differ only in which interfaces are included (same API, same data folder, same features):

| Edition | Contents | Pick it if |
|---|---|---|
| **Desktop + CLI** (`desktop-cli`) — recommended | server + browser admin screen + terminal interface (`llm-router tui` and the commands) | you want both, or you are not sure |
| **Desktop** (`desktop`) | server + browser admin screen; no command line | you only ever use the browser |
| **CLI** (`cli`) | server + terminal interface; **no browser interface** (the admin address answers with a plain-text notice) | headless machines, SSH sessions, minimal installs |

The edition is part of the package name: `tekno-llm-router-<v>-<edition>-<os>-<arch>.zip` (Windows) or `.tar.gz` (Linux, macOS), for example `tekno-llm-router-<v>-desktop-cli-linux-amd64.tar.gz`. The edition is shown at server start, in `llm-router status`, in the text interface (Settings → About) and in `llm-router help`; `llm-router --version` prints only the version.

### Installers (easiest)

| System | File | Edition choice |
|---|---|---|
| Windows 10/11 (x64 and ARM64) | `tekno-llm-router-<v>-windows-setup.exe` | on the installer's **Edition** page |
| macOS 13 or later (Intel and Apple Silicon) | `tekno-llm-router-<v>-macos.pkg` | on the installer's **Customize** step |
| Debian / Ubuntu | `tekno-llm-router-<edition>_<v>_<amd64\|arm64>.deb` | one package per edition |
| Fedora / RHEL / openSUSE | `tekno-llm-router-<edition>-<v>-1.<x86_64\|aarch64>.rpm` | one package per edition |

- **Windows:** installs for the current user only (no admin rights) into `%LOCALAPPDATA%\Programs\TeknoLLMRouter`, with Start Menu shortcuts and an uninstaller (Settings → Apps). The CLI editions add the folder to your user PATH. The installer has a **Start in the background when Windows starts** checkbox (on by default; it adds a `Run` entry that starts only the server, with no window or browser) and starts the router right after installing; silent install: `setup.exe /S /EDITION=desktop|cli|desktop-cli`, add `/AUTOSTART=0` to skip the startup entry. Run the installer again to switch editions. The installer is not code-signed: if SmartScreen shows "Windows protected your PC", click **More info → Run anyway**.
- **macOS:** installs `llm-router` into `/usr/local/bin` and the apps into `/Applications` (asks for your password). The package is not signed: if macOS blocks it, open **System Settings → Privacy & Security** and click **Open Anyway**. Uninstall: `sudo /usr/local/lib/tekno-llm-router/uninstall.sh`.
- **Linux:** `sudo apt install ./tekno-llm-router-desktop-cli_<v>_amd64.deb` or `sudo dnf install ./tekno-llm-router-desktop-cli-<v>-1.x86_64.rpm`. Installs into `/usr/bin` with menu entries and a systemd user unit that is not enabled (`systemctl --user enable --now llm-router`). Installing another edition replaces the current one (on Fedora use `dnf install --allowerasing`).
- Uninstalling never deletes your settings and data (`~/.config/llm-router`, `~/.local/share/llm-router`; on Windows under `%USERPROFILE%`).
- **Admin password:** you choose it on first run; no password is generated or printed. Opening `http://127.0.0.1:8788` for the first time shows a "Set the admin password" screen (CLI edition: `llm-router tui` or `llm-router password`). Change it later in **Settings → Change password**. If you forget it, use the **Reset admin password** shortcut (Start Menu, app menu, or the `Tekno LLM Router Reset Password` app on macOS) or run `llm-router --reset-admin` in a terminal; the terminal asks for the new password, and it works at once, even while the router runs. The CLI editions need no password on the same machine.

### Windows (portable, no installer)

1. Download `tekno-llm-router-<v>-<edition>-windows-amd64.zip` from
   [Releases](https://github.com/tekinaltun2025/Tekno-LLM-Router/releases).
2. Unzip anywhere.
3. **Desktop / Desktop + CLI:** double-click `TeknoLLMRouter\Tekno LLM Router.exe`. No window opens: the router starts in the background (log: `data\llm-router.log`) and your browser opens `http://127.0.0.1:8788`.
   **CLI:** double-click `TeknoLLMRouter\Tekno LLM Router.bat`; the text interface opens in the same window (no browser).
4. **You set the admin password in the browser on first run.** If you forget it, double-click `Yonetim parolasini sifirla.bat` (Desktop / Desktop + CLI); the window asks for the new password.
   (The CLI needs no password on the same machine; see [Command line](#command-line-and-text-interface).)

Desktop + CLI also contains `Tekno LLM Router Terminal.bat`, which opens the text interface (starting the server in the background first if needed).

Stop with `Durdur.bat`.

### Linux

```bash
tar xzf tekno-llm-router-<v>-<edition>-linux-amd64.tar.gz
cd tekno-llm-router-<v>-<edition>-linux-amd64
./install.sh              # installs to ~/.local/bin + desktop entry
./install.sh --service    # additionally installs a systemd user unit
llm-router                # start (or use the desktop icon)
llm-router tui            # CLI / Desktop + CLI: the text interface
```

In the CLI edition the desktop icon opens a terminal window with the text interface (and starts the server if it is not running).

### macOS

```bash
tar xzf tekno-llm-router-<v>-<edition>-darwin-arm64.tar.gz
cd tekno-llm-router-<v>-<edition>-darwin-arm64
./install.sh
xattr -dr com.apple.quarantine ~/.local/bin/llm-router   # if Gatekeeper blocks
llm-router
```

### First run output

```
Tekno LLM Router 4.8.0
  Edition: Desktop + CLI
  API    : http://127.0.0.1:8787/v1
  Admin  : http://127.0.0.1:8788
  Config : /home/you/.config/llm-router/config.json
  Data   : /home/you/.local/share/llm-router
  Sharing: off
  Yönetim parolası henüz belirlenmedi: http://127.0.0.1:8788 adresini açıp belirleyin (ya da: llm-router password).
```

You choose the password on first run (at least 6 characters). Forgot it? `llm-router --reset-admin` (asks for a new one in the terminal).

In the CLI edition the box points to `llm-router tui` instead of the browser address.

---

## Providers

Admin → **Providers**.

### Adding a key

1. Paste the key into **API key** and press **Save** (or keep it in an env var
   and put the variable name in **Env var** — recommended for CI).
2. Press **Test** to verify. A custom provider address can only be enabled after
   a successful test.
3. Tick **Etkin / Enabled**.

Keys are stored in the OS keyring (`secret-tool` on Linux, `security` on macOS)
when available, otherwise in a local vault encrypted with `master.key`
(`0600`). **No endpoint ever returns a key** — only the last four characters.

### Built-in provider cards

Anthropic · OpenAI · Google Gemini · Alibaba DashScope (International) ·
OpenRouter · LM Studio (local) · **Claude Code (subscription bridge)** ·
any OpenAI- or Anthropic-compatible custom address.

### Compact cards

The list shows **working providers first** (enabled + key present) and collapses
the rest under *Other providers*. Every card is one line; press **Edit** to open
its details. **Remove** resets a provider to its default state (custom providers
are deleted).

Untick **Add new models automatically** on a provider
(`llm-router providers auto-add <id> off`, `N` in the TUI) and model checks and
automatic discovery stop adding models to it. Discovering by hand still adds them.

---

## Route groups (your own model names)

Admin → **Routing**. This is the core feature.

```
┌ Route name ────────────────────────────────────────────────┐
│  auto   [Try next on failure ▾]                            │
│  code   [Try next on failure ▾]                            │
│  chat   [Next in turn per request ▾]                       │
└────────────────────────────────────────────────────────────┘
```

**Create a group** → type a name (`code`, `chat`, `auto`, `Kod Yazma`, …) → **Add**.

**Fill it** → pick the group, then press **+** next to any model in the provider
tree on the right.

**Order matters** → the left list is numbered:

| # | Model | Capability | Price | Actions |
|---|---|---|---|---|
| 1 | Claude Haiku 5.5 | basic · fast | cheap | ⤒ ↑ ↓ Remove |
| 2 | Qwen 3.7 Plus | balanced | cheap | ⤒ ↑ ↓ Remove |

- **1st = primary**, the rest are fallbacks in order.
- **⤒** moves a model straight to the top, **↑ ↓** move it one step.
- **Only models in the list are ever used.** If all fail, the request fails —
  nothing outside the group is tried.

### Group behaviour

| Mode | Meaning |
|---|---|
| **Try next on failure** | Use #1; on error/429/timeout go to #2, then #3… |
| **Next in turn per request** | Round-robin: each request starts at the next model |
| **Random** | Pick a random model in the group each request |

### Free only

Tick **Free only** on a group (`llm-router routes free-only <name> on`, `F` in the TUI)
and it uses only local and free models. Paid, subscription and credit models are
skipped, as are models that look free only because their price is unknown, and
providers on a local address whose billing type is `credit` or `subscription`. If
nothing is left the request fails; it never falls back to a paid model. The check
relies on how a model is classed: a provider whose billing type is `free`, or a
model you marked free yourself, still passes if it later starts charging.

### Auto-create

**Otomatik oluştur / Auto-create** builds the standard groups from your enabled
models:

| Group | Contents |
|---|---|
| `auto` | every usable model, best capability first |
| `code` | code-named models + highest capability ones |
| `chat` | balanced/economy non-code models |
| `fast` | models labelled fast |
| `best` | highest-capability models only |

Existing groups with the same name are updated; others are untouched.

### How a client selects a group

Put the **group name in the `model` field**:

```json
{ "model": "code", "messages": [{ "role": "user", "content": "refactor this" }] }
```

`model: "code"` → only the models in `code`. A concrete model id still works and
bypasses groups entirely.

---

## Model check and cost research

Both live on the **Providers** screen.

### Check models

**Modelleri check et / Check models**

1. Refreshes each enabled provider's `/models` list (new models are added).
2. Tests every model with a tiny real request.
3. Models that fail or disappeared are disabled.
4. They are removed from **every route group** and from the legacy fallback
   chains, so nothing points at a dead model.
5. New models are added to matching groups (`code` → code models, `fast` → fast
   models, …) and to groups that already contain a model from the same provider.

**Schedule:** *Every (minutes)* — `0` disables it, `60` runs hourly. Progress is
shown live (`Checking: 12/99`).

> Cost warning: this makes one tiny call per model and can consume quota.

### Research costs

**Maliyet araştır / Research costs** reads official sources and writes real
per-million-token prices:

| Source | Parsed from |
|---|---|
| Command Code | `commandcode.ai/docs/resources/pricing-limits` (embedded model table) |
| OpenRouter | `openrouter.ai/api/v1/models` |

Each updated model gets `input/output/cache` prices plus a verification date.
Other providers need manual entry — their pricing pages cannot be parsed
reliably, and writing a wrong price is worse than writing none.

### Labels

Every model row shows two independent labels:

| Label | Values | Meaning |
|---|---|---|
| **Capability** | highest / balanced / basic (+ fast / slow) | model class from its naming hierarchy (`opus`/`max`/`ultra` > `sonnet`/`pro` > `flash`/`lite`/`mini`) |
| **Price** | free / subscription / best price / cheap / normal / expensive | average of input+output price per 1M tokens |

---

## What clients see in `/v1/models`

The list is ordered for easy picking:

1. **Your route groups first** (`code`, `chat`, `auto`, …) — `owned_by: tekno-route`
2. Classic aliases: `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`
3. **Every enabled model of every enabled provider**, as `provider/model`
   (e.g. `anthropic/claude-sonnet-5-5`), with the provider name in `owned_by`

Models from **disabled providers are not listed** — no dead entries.

Gemini clients get the same order from `GET /v1beta/models`
(`name: models/…`, display name prefixed with the provider).

---

## Connecting clients

Create a key first: **Overview → API anahtarı üret** (one click, also opens the
router to your LAN), or **Sharing → Add person / app**. The key is shown once.

### OpenAI-compatible clients

- Base URL: `http://127.0.0.1:8787/v1`
- API key: your `llmr_...` key
- Model: a group name (`code`, `chat`, `auto`) or a concrete id

**OpenCode** (`opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "tekno": {
      "npm": "@ai-sdk/openai-compatible",
      "options": { "baseURL": "http://127.0.0.1:8787/v1", "apiKey": "llmr_..." },
      "models": { "auto": { "name": "Tekno auto" }, "code": { "name": "Tekno code" } }
    }
  },
  "model": "tekno/auto"
}
```

**Cline / Continue / OpenWebUI / Hermes**: choose *OpenAI Compatible*, enter the
base URL and the key, put `auto` in the model field.

### Anthropic-compatible clients

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8787
export ANTHROPIC_API_KEY=llmr_...
export ANTHROPIC_MODEL=auto
claude
```

### Gemini-compatible clients

Base URL `http://127.0.0.1:8787`, key `llmr_...`, model `auto`.

### curl

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Authorization: Bearer llmr_...' \
  -H 'Content-Type: application/json' \
  -H 'X-LLM-Session-Id: my-session' \
  -d '{"model":"auto","messages":[{"role":"user","content":"Hello"}]}'
```

### Streaming

Send `"stream": true` for Server-Sent Events on all three formats.

### Response headers

`X-LLM-Request-Id` · `X-LLM-Provider` · `X-LLM-Model` · `X-LLM-Model-ID` ·
`X-LLM-Task` · `X-LLM-Tier` · `X-LLM-Effort` · `X-LLM-Rule` · `X-LLM-Reason` ·
`X-LLM-Attempts` · `X-LLM-Cache` · `X-LLM-Warning-B64`

---

## Basic and Advanced modes

The admin screen has a **Basic | Advanced** switch in the top bar. The choice is saved on the server (`ui_mode`), so it follows you to every browser; a fresh install and any old backup without the setting open in **Basic**.

- **Basic** hides the sidebar and shows a single dashboard: status and API address, network sharing on/off, API keys (show, copy, pause, delete, create), usage for today and this month with a 14-day chart, quotas, providers (on/off and "Add key"), and a few basic settings (default quality tier for `auto` requests, theme, backup download, change password). Anything else is one click away through "Open in Advanced".
- **Advanced** is the full interface with all ten sections (providers, routing table, request stream, limits, sharing, ...).

The mode only changes what is shown; it never changes or resets your configuration.

API keys can be **paused** (reversible, the key stays in the list) or **deleted** (permanent). The master key can only be reset.

## Command line and text interface

*Included in the **CLI** and **Desktop + CLI** editions. In the **Desktop** edition `llm-router <command>` prints a one-line notice and exits with code 2 (the server itself, `--version` and `--reset-admin` work as usual).*

Running `llm-router` with a command (instead of no arguments) controls the **already running** router from a terminal. It only talks to the admin API (`/admin/api/*`), exactly like the browser does; it never opens `router.db` or writes `config.json`. So the browser, the CLI and the text interface always show and change the same router. See the [screenshots](#screenshots).

```bash
llm-router status                      # version, uptime, addresses, today / this month, health problems
llm-router usage --metric tokens       # daily and monthly bar charts, top models / providers / keys
llm-router keys add my-app             # also: list pause resume delete show reset master
llm-router providers set-key openai    # asks for the key (hidden); also: list test enable disable delete-key discover auto-add subscription billing session-header
llm-router models disable some-model   # also: list enable add hide unhide remove free unfree
llm-router routes show "Fast route"    # also: list mode free-only fallback background
llm-router routes mode "Fast route" balanced  # free first, then subscription, local, credit last
llm-router status parked               # models waiting for their quota to reset; also: status unpark <model|all>
llm-router quota --refresh             # remaining quota per provider; also: quota interval <minutes|0>
llm-router requests --errors           # also: requests show <id>
llm-router settings set language en    # also: get; default-tier, ui-mode
llm-router sharing off                 # also: status
llm-router backup export backup.json   # file mode 0600; contains keys in plain text
llm-router backup import backup.json   # merge; add --replace to overwrite everything
llm-router tui                         # full-screen text interface
llm-router help [command]
```

Global flags work before or after the command: `-config FILE`, `-data DIR`, `--url ADDRESS`, `--lang tr|en`, `--json` (machine-readable output), `--yes` (skip confirmations). Exit codes: 0 ok, 1 error, 2 usage, 3 router not reachable, 4 login failed.

**Login.** On the machine that runs the router no password is needed (CLI and Desktop + CLI editions; the Desktop edition never creates the token): at start the server writes a random token to `<data folder>/cli.token` (mode 0600, removed on exit) and the CLI signs in with it. Otherwise it falls back to the `LLM_ROUTER_ADMIN_PASSWORD` environment variable, then to a hidden password prompt in a terminal. `--url` (another admin address) never uses the token file. If no admin password exists yet, `llm-router password` sets the first one without any login (no current password is asked, even when the token file cannot be read); other commands then stop with a pointer to it instead of asking for a password. The session is cached in `<data folder>/cli-session.json` (0600) and renewed silently. **`providers set-key` never takes the key as an argument** (it would land in shell history and the process list): it prompts without echo, or reads standard input.

### Text interface (`llm-router tui`)

A full-screen interface with the same live data as the Basic dashboard, for terminals and SSH sessions (80×24 or larger; it shows a notice when the window is smaller). It follows the server's event stream: a key created in the browser or a model switched by another client appears without pressing anything.

| Tab | What it does |
| --- | --- |
| 1 Dashboard | attention line, daily chart (`m` switches requests / tokens / errors) beside the 12-month chart, eight number tiles, this month's top models / providers / keys, latest requests (`Enter` opens the detail), status strip |
| 2 Keys | create (`n`, the full key is shown once), pause / resume (`Space`), reveal (`g`), reset (`x`), delete (`d`), master key (`M`) |
| 3 Providers | on / off (`Space`), set key (`k`, hidden input), delete key (`K`), connection test (`t`), discover models (`f`), per-model switches (`Space`), add a model (`a`), count a model as free (`z`), hide (`-`) and the hidden list (`H`: `u`/`Enter` restore, `x` delete forever), paid-subscription flag (`p`), billing type (`b`), session header (`o`), add new models automatically (`N`), clear waiting (`c` selected, `C` all) |
| 4 Routing | default quality (`t`), custom routes (`n e d o`; `o` cycles the mode, Balanced included), free only (`F`), fallback for explicitly named models (`f`), small-jobs route (`b`), ordered models (`Shift+↑/↓`, `a` add, `d` remove, `x` hide the highlighted model everywhere). Edits stay in a draft: `s` saves, `u` discards, and leaving the tab or quitting asks first |
| 5 Requests | live table, errors only (`e`), filter (`/`), detail with the attempts and the provider's own error text |
| 6 Settings | language, default quality, turn sharing off, change admin password, export or import a backup, version / paths / how this session logged in |

Keys everywhere: `1`–`6` / `Tab` switch tabs, arrows or `j k` move, `Enter` opens, `Esc` goes back, `r` refreshes, `?` lists the keys of the current tab, `q` or `Ctrl+C` quits. The mouse works too (click a tab or a row, wheel scrolls). Colours are restrained and follow your terminal palette; `NO_COLOR` is respected. Limits and budgets, invites and pairings, the free-provider scan, the playground, the model check and the advanced rule table stay in the browser.

## Sharing to other machines

### Local network (one click)

**Overview → API anahtarı üret**

1. Finds your LAN interface and IP automatically (`192.168.x.x`).
2. Opens the API to the local network on that interface.
3. Creates a **named** API key.
4. Shows the URL, the key and a ready-to-run `curl` example.

Each key keeps a name, prefix, last-used time and a **Delete** button. Keys keep
working until deleted; deleting the last one closes LAN access automatically.

`http://<server-ip>:8787/v1` is then reachable from any machine on the same
Wi-Fi/LAN. The admin screen (`8788`) **stays loopback-only**.

### Internet

**Sharing** → mode *internet*, tunnel provider (Tailscale / Cloudflare /
custom), TLS certificate and identity header. This part is your setup; the
router provides the listener and header validation.

> LAN sharing without TLS is plain HTTP. Anyone on the same network can read
> traffic. Acceptable on a trusted home network — not on guest Wi-Fi.

---

## Limits

Admin → **Limits**. Per provider and per person:

- requests per minute / per day / per month
- tokens per day / per month
- concurrency
- per-key rate limit, expiry, allowed models

Enforcement is atomic and happens **before** the provider call. When a limit is
hit, the next allowed fallback is used; if none, `429` with `Retry-After`.

### Automatic quota tracking

The router polls remaining quota and free-model lists every 10 minutes (configurable, 0 = off) for OpenRouter, Command Code, Z.ai, TokenRouter, Kilo, Claude (needs a Claude Code login on the router machine) and Alibaba Token Plan (needs a `bl` console login). A model whose quota is used up is not disabled: it moves to the end of the order and comes back when quota returns. Free lists only reclassify models you already added. Other providers are detected as exhausted when they return an error. See the Overview page, `llm-router quota`, or TUI tab 7.

---

## Backup: export and import

Admin → **Settings → Backup**, the text interface (**Settings → Export / Import
backup**), or `llm-router backup export|import`.

The app ships with no personal settings. Keep your own providers, routes and keys
in a backup file outside the source tree and import it after installing.

- **Export**: one JSON file with providers, models, routes, limits, feature flags,
  provider API keys (**plain text — keep the file private, never commit it**) and
  person keys (SHA-256 hashes only).
- **Import**: two modes
  - **Merge (keep existing)** — overwrites matching providers (with their limits),
    keys, models and routes, adds new ones and keeps the rest. New people are added
    with their limits; existing people are left as they are. Budget, quota records,
    feature flags and general settings are **not** imported.
  - **Replace everything** — the configuration becomes exactly the file (asks for
    confirmation). Use this on a new install.

Invalid files are rejected before anything changes.

---

## Claude Code bridge

Use a **Claude subscription** through the router without copying any token.

```
Client → router :8787 → claude-bridge :8791 → claude CLI (your session)
```

- Runs the official, unmodified `claude` binary with `-p`.
- Uses *your* subscription session; no OAuth token is extracted or stored.
- `ANTHROPIC_API_KEY` is stripped from the child process so you are not billed
  per token.
- Tools are disabled (`--tools ""`) and the bridge binds to `127.0.0.1` only.

Requirements: `claude` installed and logged in.

```bash
claude --version
claude auth status     # loggedIn: true
systemctl --user status llm-router-claude-bridge
curl -s http://127.0.0.1:8791/health
```

Models appear as `claudecode/haiku|sonnet|opus`.

⚠️ **Read this first.** Anthropic's terms intend subscription OAuth for Claude
Code and native Anthropic apps, not for third-party routing. This bridge is for
**personal, single-user, local** use. Do not expose it, do not share it, and
expect the provider to be able to restrict it. Each request starts a new `claude`
process (~2–4 s) and carries Claude Code's system context (~80k prompt tokens),
so the subscription limit drains much faster than the API.

Details: [docs/CLAUDE-CODE.md](docs/CLAUDE-CODE.md)

---

## Free resources

Admin → **Free resources**: one button scans the internet (Hacker News, GitHub,
official directories) for permanent and temporary free providers/models,
classifies trust, and lets you add the safe ones with a key. Community results
are shown for reference only.

---

## Security model

| Control | Behaviour |
|---|---|
| Bind address | API and admin default to `127.0.0.1`; LAN sharing is explicit |
| Admin isolation | Separate port, own gate, loopback-only |
| Auth | argon2id password, session cookie, CSRF token on every write |
| Host / Origin | Validated; a spoofed `Host` returns `421` |
| Keys | OS keyring or `master.key`-encrypted vault, `0600`; never returned |
| Person keys | SHA-256 hash only, shown once at creation |
| Logging | Content logging opt-in, metadata-only by default |
| Network | No telemetry, no self-update, no outbound call except to your providers |

---

## Command reference

```bash
llm-router                     # start
llm-router --version           # print version
llm-router --reset-admin       # reset the admin password (asks for the new one in the terminal)
llm-router --config <path>     # alternate config file
llm-router --data <dir>        # alternate data directory
llm-router <command> ...       # control the running router (status, keys, tui, ...)
```

Commands and the text interface are described in [Command line and text interface](#command-line-and-text-interface).

Other binaries in the package:

| Binary | Purpose |
|---|---|
| `llm-router` | The router itself |
| `llm-router-connect` | Pair a second machine, signed requests, SPKI pinning |
| `claude-bridge` | Local Claude subscription bridge (`127.0.0.1:8791`) |

`llm-router-connect`:

```bash
llm-router-connect pair --server http://192.168.1.10:8787 --invite <invite> --name laptop
llm-router-connect run
llm-router-connect status
```

---

## Configuration

| Path | Contents |
|---|---|
| `~/.config/llm-router/config.json` | Providers, models, routes, limits, flags (`0600`) |
| `~/.local/share/llm-router/router.db` | Usage, sessions, person keys, sessions |
| `~/.local/share/llm-router/master.key` | 32-byte encryption key (`0600`, generated on first run) |
| `~/.config/llm-router/` | Windows: `%USERPROFILE%\.config\llm-router\` |

Copy `config.json` **and** `master.key` together — without the key, stored
provider secrets cannot be decrypted. The cleanest migration is
**Settings → Export / Import**.

Key configuration fields:

| Field | Meaning |
|---|---|
| `api_host` / `api_port` | API listener (default `127.0.0.1:8787`) |
| `admin_host` / `admin_port` | Admin listener (default `127.0.0.1:8788`) |
| `sharing.mode` | `off` · `network` · `internet` |
| `sharing.interface` / `allowed_cidrs` | Which interface/CIDRs may reach the API |
| `routing.routes[]` | Your named groups: `{name, models[], mode}` |
| `routing.rules[]` | Legacy 5×3 task/tier table |
| `features.model_check_minutes` | Automatic model check interval (`0` = off) |

---

## Building from source

Requires Go 1.27+ (no cgo).

```bash
git clone https://github.com/tekinaltun2025/Tekno-LLM-Router
cd Tekno-LLM-Router
go mod verify
make build        # llm-router, llm-router-connect, claude-bridge
make test         # full test suite
make cross        # cross-compile all platforms into dist/
./scripts/package.sh   # versioned packages: 3 editions x 6 platforms
./scripts/installers.sh  # installers from those packages: Windows setup.exe, .deb, .rpm, macOS .pkg
```

`installers.sh` needs `makensis` (NSIS 3), `dpkg-deb`, `rpmbuild`, `xar`, `mkbom` (bomutils), `cpio` and `llvm-lipo`; it looks for them in `PATH`, then in `$TEKNO_PKG_TOOLS`, then in `~/.local/opt/tekno-pkg-tools/bin`. `./scripts/installers.sh windows` (or `linux`, `macos`) builds one target.

Editions are Go build tags. The default build (no tags) is **Desktop + CLI**; `-tags nocli` builds **Desktop** (no command-line / text-interface code linked); `-tags noui` builds **CLI** (browser assets not embedded). Using both tags fails to compile on purpose.

```bash
go build ./cmd/llm-router                 # Desktop + CLI
go build -tags nocli ./cmd/llm-router     # Desktop
go build -tags noui ./cmd/llm-router      # CLI
```

Version lives in `VERSION`; `./scripts/bump-version.sh` raises the patch number.

---

## Packages

Every package exists in three editions (`<edition>` = `desktop-cli`, `desktop` or `cli`; see [Pick an edition](#pick-an-edition)): **Desktop + CLI** is recommended, **Desktop** is the browser only, **CLI** is the terminal only (no browser interface).

| File | Platform |
|---|---|
| `tekno-llm-router-<v>-<edition>-windows-amd64.zip` | Windows 10/11 x64 |
| `tekno-llm-router-<v>-<edition>-windows-arm64.zip` | Windows ARM64 |
| `tekno-llm-router-<v>-<edition>-linux-amd64.tar.gz` | Linux x64 |
| `tekno-llm-router-<v>-<edition>-linux-arm64.tar.gz` | Linux ARM64 |
| `tekno-llm-router-<v>-<edition>-darwin-amd64.tar.gz` | macOS Intel |
| `tekno-llm-router-<v>-<edition>-darwin-arm64.tar.gz` | macOS Apple Silicon |
| `tekno-llm-router-<v>-<edition>-all-platforms.zip` | That edition for all six platforms (+ README, CHANGELOG) |
| `tekno-llm-router-<v>-source.tar.gz` | Source |
| `tekno-llm-router-<v>-windows-setup.exe` | Windows installer (x64 + ARM64, edition chosen during setup) |
| `tekno-llm-router-<v>-macos.pkg` | macOS installer (Intel + Apple Silicon, edition chosen during setup) |
| `tekno-llm-router-<edition>_<v>_<arch>.deb` | Debian / Ubuntu package (amd64, arm64) |
| `tekno-llm-router-<edition>-<v>-1.<arch>.rpm` | Fedora / RHEL / openSUSE package (x86_64, aarch64) |
| `SHA256SUMS.txt` | Checksums of every archive and installer |

Binaries and installers are unsigned: Windows SmartScreen and macOS Gatekeeper may warn.

---

## How it works

```
request ──▶ parse (OpenAI | Anthropic | Gemini)
        ──▶ authenticate key → person/app
        ──▶ limit check (requests, tokens, rate, concurrency)
        ──▶ route decision
              ├─ explicit model id      → that model
              ├─ named group            → its ordered models
              └─ auto/*                 → legacy 5×3 table
        ──▶ capability filter (vision, tools, thinking, context)
        ──▶ translate body to the provider's format
        ──▶ call upstream, on failure try the next candidate
        ──▶ translate the response back to the caller's format
        ──▶ record usage, tokens, duration, decision reason
```

- Format translation preserves thinking blocks, tool call ids and cache markers.
- Parameters that cannot be carried produce a **visible warning**, never silent loss.
- The decision (provider, model, rule, reason, attempts) is recorded per request
  and visible in **Request stream**.

---

## Gaps and limits

Listed honestly; nothing here is presented as finished.

- **B14/B15** — no small classifier, no tier suggestion from history.
- **C5–C13** — no cache-busting warning, TTL choice, tool-output trimming, short
  reply style, discounted tier, batch queue, history summarisation, local-first
  escalation.
- **A8/A9** — health is error-counter based; no periodic probing outside the
  manual/scheduled model check.
- **D4** — no provider-level rate limiting (per-person RPM/concurrency exists).
- **E4** — cache hit rate is global; no per-session/route breakdown.
- **E6** — content logging is a global opt-in, not per session.
- **G8** — OpenAI Responses and Gemini work non-streaming; SSE translation for
  those two formats is not implemented (`501`).
- **I10** — no signed installers or signed updates.
- **J10** — no timed re-verification of free resources.
- **Cost research** covers Command Code and OpenRouter only.
- **Capability labels** come from model naming, not from benchmarks.
- **Route groups** have no per-group limits; limits are per provider/person.

---

## FAQ

**Does it need internet?** Only to reach the providers you configure. Nothing
else is contacted.

**Can several people use it?** Yes — create a key per person/app with its own
limits.

**Is my API key stored in the repo?** No. Keys live in `config.json`/`router.db`
on your machine, encrypted; the repository contains no personal data.

**Why does `auto` pick a different model each time?** It uses the legacy table
(or your group order). Use a named group for full control.

**Can I use the same key on two machines?** Yes, if both can reach the router
(`network` mode + key).

**Does it work offline with LM Studio?** Yes — LM Studio is a normal provider at
`127.0.0.1:1234`. No key is needed, but the LM Studio card has an optional key box
for servers that ask for one, such as Magnitude on another device (a saved key is
sent as a Bearer token).

**How do I move to a new machine?** Install the package, then **Settings →
Export** on the old machine and **Import** on the new one.

---

## ⭐ Support the project

If this project saved you time, a **star** helps other people find it. It takes one click, and it is the clearest signal I get that this is worth maintaining.

[![GitHub stars](https://img.shields.io/github/stars/tekinaltun2025/Tekno-LLM-Router?style=social)](https://github.com/tekinaltun2025/Tekno-LLM-Router/stargazers)

## License

See [LICENSE](LICENSE). Use at your own risk; no warranty. Provider terms and
prices are your responsibility.
