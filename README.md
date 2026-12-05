# Tekno LLM Router

One API endpoint for all your applications, plus a single admin screen in the browser. It routes each request by task type and quality tier using explicit rules, pins the model for the session, and enforces per-provider and per-person request/token limits before the request leaves the machine.

The UI never shows money budgets or cost calculations; only usage and remaining limits.

**Türkçe doküman: [README.tr.md](README.tr.md)**

## Screenshots

Real screenshots from a clean demo instance (no personal data).

### Overview — connection info, one-click API key, usage cards
![Overview](docs/screenshots/genel-bakis.png)

### Providers — model check, refresh schedule, compact provider cards
![Providers](docs/screenshots/saglayicilar.png)

### What clients see in `/v1/models`

The list is ordered for easy picking:

1. **Your route groups first** (`code`, `chat`, `auto`, `fast`, `best`, …) — `owned_by: tekno-route`.
2. Classic aliases (`auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`).
3. **Every enabled model of every provider**, as `provider/model` (e.g. `anthropic/claude-sonnet-5-5`), with the provider name in `owned_by`.

Gemini clients get the same order from `GET /v1beta/models` (`name: models/...`, display name prefixed with the provider).

## Routing — your own route groups, provider tree with capability and price labels
![Routing](docs/screenshots/yonlendirme.png)

### Limits — per-provider request/token limits
![Limits](docs/screenshots/limitler.png)

### Settings — features and full configuration export/import
![Settings](docs/screenshots/ayarlar.png)

### Mobile layout
<img src="docs/screenshots/mobil.png" width="320" alt="Mobile layout">

## Status

| Stage | Scope | Status |
|---|---|---|
| 1a | A–G [1] items, H2/H3/H9 | Done and tested |
| 1b | Remaining H [1] items | Done and tested (invites, person keys, Host/Origin, temporary ban, cut sharing) |
| 2a | A–G [2] items | Mostly done; see gaps below |
| 2b | H15–H18, I1–I9 | Connect app, pairing, signed requests, pinning and status work; Tailscale/Cloudflare setup is yours |
| 2c | J1–J9 | Scan, trust classification, approved add, quota tracking work; J10 re-verification is missing |
| 3 | Remaining [3] items | Partial; listed explicitly below |

Gaps are never presented as done: see [Gaps and limits](#gaps-and-limits).

## Install

Requires Go 1.27 or newer. The SQLite driver does not need cgo.

```bash
go mod verify
go build -trimpath -o llm-router ./cmd/llm-router
go build -trimpath -o llm-router-connect ./cmd/llm-router-connect
go build -trimpath -o claude-bridge ./cmd/claude-bridge
```

Cross-compile and package for Windows, Linux and macOS:

```bash
make cross        # raw binaries under dist/
./scripts/package.sh 0.2.3
# dist/tekno-llm-router-0.2.3-windows-amd64.zip
# dist/tekno-llm-router-0.2.3-linux-amd64.tar.gz
# dist/tekno-llm-router-0.2.3-darwin-arm64.tar.gz
# dist/tekno-llm-router-0.2.3-all-platforms.zip + SHA256SUMS.txt
```

The version lives in `VERSION`; `./scripts/bump-version.sh` raises the patch number.

### Portable packages (no installer)

- **Windows:** unzip, run `TeknoLLMRouter\Tekno LLM Router.bat`. `Durdur.bat` stops it.
- **Linux:** extract, run `./install.sh` (desktop icon + `~/.local/bin`) or `Tekno LLM Router.sh`; `./install.sh --service` for a systemd user unit.
- **macOS:** extract and run `./install.sh`; if Gatekeeper blocks it, `xattr -d com.apple.quarantine`.

Binaries are unsigned; SmartScreen and Gatekeeper may warn.

## First run

```bash
./llm-router
```

The admin password is printed **once**; store it. Then open <http://127.0.0.1:8788>.

- API: `http://127.0.0.1:8787/v1`
- Admin: `http://127.0.0.1:8788`
- Reset password: `llm-router --reset-admin`

Configuration: `~/.config/llm-router/config.json`
Data: `~/.local/share/llm-router/`

## Providers

Admin → **Providers**:

1. Put the key's environment variable in **Env var** (recommended), or paste the key into **API key** and press **Save key**.
2. The key is kept in the OS keyring (`secret-tool` / macOS `security`) when available, otherwise in a local vault encrypted with `master.key`.
3. Verify with **Test connection**. A custom provider address can only be enabled after a successful test.
4. Keys are never returned by any endpoint; the screen shows only the last four characters or the env var name.

Built-in cards: Anthropic, OpenAI, Google Gemini, Alibaba DashScope (International), OpenRouter, LM Studio (local), and a Claude Code bridge (local use with a subscription; see `docs/CLAUDE-CODE.md`). Any OpenAI- or Anthropic-compatible custom address can be added.

### Checking models and costs

- **Check models** refreshes each provider's `/models` list, tests every model with a tiny request, disables the ones that fail, and removes them from all routes. It can also run on a schedule (minutes).
- **Research costs** pulls real per-token prices from official sources (Command Code pricing page, OpenRouter `/api/v1/models`) and writes input/output/cache prices plus a verification date.
- Model rows carry two labels: **capability** (highest / balanced / basic + fast/slow) and **price class** (free / subscription / best price / cheap / normal / expensive).

## Client connection

Create a key first: **Genel bakış → API anahtarı üret** (one click, also opens the router to your local network) or **Sharing → Add person / app**. The key is shown once.

### OpenAI-compatible clients (OpenCode, Cline, Continue, your scripts)

- Base URL: `http://127.0.0.1:8787/v1`
- API key: the person/app key you created
- Model: `auto`, `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`, any custom route name you created (e.g. `code`, `chat`), or a concrete catalog model id

OpenCode example (`opencode.json`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "llmrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "options": { "baseURL": "http://127.0.0.1:8787/v1", "apiKey": "llmr_..." },
      "models": { "auto": { "name": "Tekno LLM Router auto" } }
    }
  },
  "model": "llmrouter/auto"
}
```

Cline/Continue: pick "OpenAI Compatible", enter the base URL and key, put `auto` in the model field.

### Claude Code (Anthropic Messages)

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8787
export ANTHROPIC_API_KEY=llmr_...
export ANTHROPIC_MODEL=auto
claude
```

If Claude Code insists on validating the model name, pass a catalog id such as `claude-sonnet-5-5` instead of `auto`. The router treats that as a manual choice and **does not switch models**; it only translates the format when the provider is not Anthropic.

### Your own app / curl

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Authorization: Bearer llmr_...' \
  -H 'Content-Type: application/json' \
  -H 'X-LLM-Session-Id: my-session' \
  -H 'X-LLM-Task: deep' \
  -H 'X-LLM-Tier: dengeli' \
  -d '{"model":"auto","messages":[{"role":"user","content":"Hello"}]}'
```

Response headers: `X-LLM-Request-Id`, `X-LLM-Provider`, `X-LLM-Model`, `X-LLM-Model-ID`, `X-LLM-Task`, `X-LLM-Tier`, `X-LLM-Effort`, `X-LLM-Rule`, `X-LLM-Reason`, `X-LLM-Attempts`, `X-LLM-Cache`, `X-LLM-Warning-B64`.

## Routing

Admin → **Routing**. Create your own named routes (`auto`, `code`, `chat`, `fast`, `best`, …):

- Pick a route, then press **+** next to a model in the provider tree to add it.
- The list is ordered: #1 is primary, the rest are fallbacks.
- Each route has a behaviour combo: **try next on failure**, **next in turn per request** (round-robin), or **random**.
- **Auto-create** builds the standard groups; **Research costs** fills real prices.
- **Only models you added are used.** If all of them fail, the request fails — nothing outside the list is tried.
- The legacy 5×3 task/tier table is kept under **Advanced** for compatibility with `auto/ekonomik`, `auto/dengeli`, `auto/en-iyi`.

## Limits

Admin → **Limits**. Set per-provider and per-person limits for requests and tokens (daily, monthly), rate per minute and concurrency. Enforcement is atomic and returns `429` with `Retry-After`; when a limit is reached the next allowed fallback is used. Limits travel with the request, never after the fact.

## Sharing

**Genel bakış → API anahtarı üret** creates a named key and opens the API to your local network (same Wi-Fi/LAN). Keys stay valid until you delete them; each key has a name, a prefix, last-use time and a **Delete** button. Deleting the last key closes LAN access automatically.

For internet exposure use **Sharing** with a tunnel (Tailscale/Cloudflare) plus TLS and identity headers.

## Connect app (`llm-router-connect`)

Pairs a second machine with an invite, stores the key with `0600`, signs requests with Ed25519, rejects replayed nonces, pins the SPKI and reports status.

```bash
llm-router-connect pair --server http://192.168.1.10:8787 --invite <invite> --name laptop
llm-router-connect run
```

## Free resources

Admin → **Free resources**: one button scans the internet (Hacker News, GitHub, official directories) for permanent and temporary free providers/models, classifies trust, and lets you add the safe ones with a key. Community results are shown for reference only.

## Security summary

- API and admin default to loopback only; sharing must be enabled explicitly.
- Admin on its own port with CSRF, session cookie, argon2id password, Host/Origin validation.
- Provider keys encrypted at rest (`master.key`, `0600`) or kept in the OS keyring; never returned by the API.
- Content logging is opt-in and metadata-only by default; retention is configurable.
- No telemetry, no self-update, no outbound calls except to the providers you configured.

## Backup

Admin → **Settings → Backup**: export the whole configuration (providers, models, routes, limits, person keys) as one JSON file; import it back in *merge* or *replace* mode. Provider secrets are included encrypted; person keys only as SHA-256 hashes.

## Tests

```bash
go test ./...
```

Fake providers drive end-to-end tests; there are suites for concurrency limits, security and pairing.

## Gaps and limits

These are deliberately not done or only partial:

- **B14/B15**: no small classifier and no tier suggestion from history.
- **C5/C6/C7/C9/C10/C11/C12/C13**: no cache-busting warning, no TTL choice, no tool-output trimming, no short-reply style, no discounted tier, no batch queue, no history summarisation, no local-first escalation.
- **A8/A9**: no periodic health probing or model discovery/import beyond the manual/check button; health uses error counters.
- **D4**: no provider-level rate limiting (per-person RPM/concurrency exists).
- **E4**: cache hit rate is global; no per-session/route breakdown or drop alarm.
- **E6**: content logging is global opt-in, not per session.
- **F2/F4**: no side-by-side comparison and no rule replay from history.
- **G8**: OpenAI Responses and Gemini formats work non-streaming; SSE translation is not implemented (returns 501).
- **H15/H16**: tunnel listener and identity header exist; Tailscale/Cloudflare setup is yours, no Cloudflare named-tunnel automation.
- **H18**: no guest self-service page; `/v1/usage/me` JSON exists.
- **H19/H20**: no embedded network or mDNS.
- **I10**: no signed installers or signed updates (paid certificate required).
- **J10**: no timed re-verification and diffing of free resources.
- **Person reset interval**: stored and shown; the limit window is currently UTC day/month.
- **Effort**: decisions and downshift are recorded; injecting `reasoning_effort`/thinking budget upstream is limited to the caller's own parameters.
- **Price research** covers Command Code and OpenRouter only; other providers need a manual price entry because their pricing pages cannot be parsed reliably.
- **Capability labels** are derived from model naming (opus/max/ultra > sonnet/pro > flash/lite/mini), not from benchmark scores.

## License and liability

Use at your own risk. No warranty. Provider terms and prices are your responsibility.
