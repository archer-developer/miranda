# Miranda

![Miranda poster](docs/poster.png)

**A full personal assistant for your home and family — not just a Home Assistant voice add-on.**

Miranda controls your smart home (Home Assistant, noolite), keeps a
personal diary, notes, and reminders, tracks nutrition (YAZIO), tackles
open-ended tasks — including real data analysis — and just talks, about
anything, not only the house. One static Go binary, no Docker, no cgo.

```
   Talk to Miranda          Miranda          Pluggable via MCP

  HA voice (STT) ----> +--------------------+ <---- Home Assistant
Desktop / Web UI ----> |     agent loop     | <---- Code sandbox
     Phone (PWA) ----> |  memory + history  | <---- Personal diary
        Telegram ----> |     scheduler      | <---- YAZIO nutrition
                       |   voice via TTS    |
                       +--------------------+
                                   |
                                   v
                  miranda-tts (Gemini speech) ----> HA speakers
```

> 📖 This README is for people setting up and running Miranda. If you're an
> AI coding agent (or a human) working on Miranda's internals, read
> `CLAUDE.md` instead.

## Features at a glance

|                       |                                                                                                                        |
|-----------------------|------------------------------------------------------------------------------------------------------------------------|
| 🧠 **Any LLM**        | Claude, Gemini, or anything OpenAI-compatible (Ollama, vLLM, OpenRouter, ...) — with automatic fallback and escalation |
| 🏠 **Home Assistant** | Talks over HA's Voice Assist pipeline, and controls HA entities as a tool                                              |
| 🔊 **Voice replies**  | Speaks replies out loud — through HA's pipeline, or on a satellite / Yandex Station, with Gemini voices via miranda-tts |
| 💬 **Telegram**       | Household members can chat with it from their phone                                                                    |
| 🔔 **Notifications**  | Native in-app feed + optional browser push — the default channel for reminders and proactive pings                    |
| 🌐 **Web dashboard**  | Live logs, dialog history, passwordless login                                                                          |
| 🔍 **Web search**     | Looks things up online when it doesn't know                                                                            |
| ⏰ **Scheduler**      | One-off reminders and recurring routines, in plain language                                                            |
| 🧩 **MCP tools**      | Anything exposed over MCP — Home Assistant and beyond                                                                  |
| 🧾 **Memory**         | Remembers facts across conversations, and can resume a specific past conversation on request                          |
| 📅 **Calendar**       | Checks free/busy time, lists events, creates/updates/deletes them on Google Calendar                                   |
| 🕶️ **Redaction**      | Pin codes, passwords and API keys are masked before anything is written to disk                                        |

## Contents

- [Getting started](#getting-started)
- [Configuration](#configuration)
  - [LLM routing, escalation, and key rotation](#llm-routing-escalation-and-key-rotation)
  - [MCP servers](#mcp-servers)
- [Web tools](#web-tools)
- [TTS](#tts)
- [Memory & conversation history](#memory--conversation-history)
- [Google Calendar](#google-calendar)
- [Redaction](#redaction)
- [Logging](#logging)
- [Web UI](#web-ui)
  - [Login](#login)
  - [Baby terminal](#baby-terminal-miranda-baby-terminal)
  - [Passkey (WebAuthn) login](#passkey-webauthn-login)
  - [Data encryption](#data-encryption)
  - [Language](#language)
- [Home Assistant integration](#home-assistant-integration)
  - [Home Assistant as an MCP server](#home-assistant-as-an-mcp-server)
  - [Miranda as a Home Assistant conversation agent](#miranda-as-a-home-assistant-conversation-agent)
  - [Testing the full loop](#testing-the-full-loop)
  - [Troubleshooting](#troubleshooting)
- [Telegram bot](#telegram-bot)
- [Notifications](#notifications)
- [Scheduled tasks](#scheduled-tasks)
- [Database backups](#database-backups)
- [License](#license)

---

## Getting started

Requires Go 1.25+ (fetched automatically via `GOTOOLCHAIN=auto` if yours is older).

```bash
go build -o miranda ./cmd/miranda   # or: make build
cp config/config.yaml.dist config/config.yaml   # every field documented inline
cp .env.example .env                             # fill in API keys/tokens
./miranda
```

The binary is fully static (`CGO_ENABLED=0`, pure-Go SQLite), so
cross-compiling is a one-liner: `GOOS=linux GOARCH=arm64 go build -o miranda-linux-arm64 ./cmd/miranda`.

Config is assembled from **every `*.yaml` file** in `./config/`, merged
together — not one single file. Split it into `llm.yaml`, `telegram.yaml`,
`mcp.yaml`, etc. if that's tidier, or keep it as one `config.yaml`; both
work identically. Point at a different directory with `MIRANDA_CONFIG_DIR`
to run a second, isolated instance against scratch config without touching
a real deployment:

```bash
MIRANDA_CONFIG_DIR=./config-dev ./miranda
```

> ⚠️ If that scratch config shares a real Telegram bot token/URL with a live
> deployment, also set `telegram.register_webhook: false` in it — otherwise
> its startup hijacks the bot's webhook from whichever instance is actually
> deployed.

### Testing

```bash
make test    # unit tests + a black-box agent-loop integration test
make test-integration  # the whole suite plus the tests against a real
                       # miranda-auth built from ../miranda-auth
                       # (MIRANDA_AUTH_SRC=... to point elsewhere)
make check   # fmt + lint + vulncheck + test-integration — run before
             # committing; fails if miranda-auth isn't found
```

### Deploying

```bash
./scripts/deploy.sh
```

Cross-compiles for `linux/amd64`, ships the binary over SSH, and restarts
the `systemd --user` service that runs it. Never touches `config.yaml`,
`data/`, `logs/`, or `.env` on the server.

## Configuration

`config/config.yaml.dist` is the single source of truth for every
setting — every field documented inline, including defaults and the
non-obvious gotchas. Copy it and edit what differs:

```bash
cp config/config.yaml.dist config/config.yaml
```

Secrets (API keys, tokens) never go in the YAML directly — each entry
names an environment variable to read instead (`api_key_envs`,
`token_env`). For local development, put those in `.env` instead of
exporting them by hand every session (a real environment variable always
wins, so this has no effect in production):

```bash
cp .env.example .env
```

### LLM routing, escalation, and key rotation

`llm.providers` is a fallback chain — `type: openai_compat` for any OpenAI
Chat Completions compatible backend, `type: anthropic` for Claude, or
`type: gemini` for native Gemini. `llm.default_provider`, if set, jumps to
the front of that chain regardless of list order. If a provider's own key
rotation (below) can't produce a reply — every key hard-failed, or every
key is currently banned — the router falls through to the next provider in
this list.

Each provider entry also configures its own key rotation, via a
`rotation:` block — tunes `anthropic`/`openai_compat`/`gemini` entries
identically, regardless of this provider's own `type`. Rotating across
`api_key_envs` is what lets you list several keys —
notably a free-tier key before a paid one — and have Miranda fail over
between them automatically instead of failing the turn:

```mermaid
flowchart TD
    Start(["Chat/Structured call"]) --> CheckAny{"Any key in\napi_key_envs NOT\ncurrently banned?"}

    CheckAny -->|"no — every key banned"| FailBanned["Fail immediately\n(no cooldown wait)"]
    FailBanned --> NextProvider(["Router falls back to\nnext provider in llm.providers"])

    CheckAny -->|"yes"| TryKey["Call the API with the\nnext non-banned key"]
    TryKey --> Result{"Response"}

    Result -->|"success"| Done(["Reply streamed back"])
    Done --> SlowCheck{"Whole call took longer than\noverload_timeout_seconds\nend-to-end?"}
    SlowCheck -->|"yes"| BanOverloadPostHoc["Ban this key for\noverload_ban_minutes —\nfor the NEXT call only,\nthis reply already went out"]
    SlowCheck -->|"no"| Idle(["Nothing else to do"])

    Result -->|"max_call_seconds exceeded\nmid-stream, even after a\nfirst chunk was already\nforwarded to the caller"| AbortRotate["Abort the in-flight call,\nban this key for\noverload_ban_minutes,\nrotate to the next key\n(accepted risk: the next key's\nfull answer may duplicate an\nalready-forwarded fragment)"]
    AbortRotate --> MoreKeys

    Result -->|"HTTP 429, or\nstatus = RESOURCE_EXHAUSTED\n(quota)"| BanQuota["Ban this key for\nquota_ban_minutes\n(default: 30)"]

    Result -->|"overloaded:\nGemini HTTP 503 + status=UNAVAILABLE\nAnthropic error.type=overloaded_error (HTTP 529)\nopenai_compat HTTP 503\n— or no first token within\noverload_timeout_seconds (default: 10)"| BanOverload["Ban this key for\noverload_ban_minutes\n(default: 30)"]

    Result -->|"HTTP 401 / 403\n(auth failure)"| NoBan["NOT banned —\nsame key tried again\nnext call until fixed"]

    Result -->|"HTTP 400, or any other\nunrecognized 5xx"| Stop["Stop this whole call here —\nno more keys, no more cycles"]
    Stop --> NextProvider

    BanQuota --> MoreKeys{"Another non-banned\nkey left this pass?"}
    BanOverload --> MoreKeys
    NoBan --> MoreKeys
    MoreKeys -->|"yes"| TryKey
    MoreKeys -->|"no"| CycleLeft{"max_retry_cycles\nleft? (default: 1,\ni.e. no retry)"}
    CycleLeft -->|"yes"| Cooldown["Sleep cooldown_seconds\n(default: 0),\nstart next pass"]
    Cooldown --> CheckAny
    CycleLeft -->|"no"| NextProvider
```

A quota or overload ban is written to a key-rotation state shared by every
future call this provider makes, not just retried within the current
one — so once `gemini-lite`'s free key gets banned, the very next turn
skips straight to whatever's configured after it, instead of
re-discovering the same 429/503 from scratch. A `401`/`403` auth failure
still rotates to the next key on the same call, but is deliberately never
banned (a revoked key doesn't fix itself after a timer, unlike quota or
load), so it's retried — and fails — again on every subsequent call until
someone fixes or removes it from `api_key_envs`; Miranda logs that case as
a distinct WARN (`key auth failure ... needs manual attention`) rather than
the routine rotation message. [miranda-tts](#tts) (a separate service)
uses the same rotation mechanism for its own Gemini speech keys.

`overload_timeout_seconds` does double duty (observed live 2026-09-27: a
`gemini-lite` free key answered its first chunk promptly, well inside the
default 10s, but then took 16s and separately 56s to finish streaming —
neither call errored, so neither got banned under the old logic). It still
bounds the wait for the very first chunk before treating a silent key as
overloaded, but now **also** gates a post-hoc check once a call completes
successfully: if the whole call took longer than that same budget
end-to-end, the key is banned anyway — the reply the user already got is
untouched, this only affects which key handles the *next* call.

`max_call_seconds` (default: 30, config field `rotation.max_call_seconds`)
is a harder version of the same idea, for the case a post-hoc ban can't fix
by itself: a key that's still stalled *while streaming* would otherwise
leave a user waiting as long as the backend takes to eventually answer or
error — observed in practice as free-tier Gemini taking close to two
minutes under load. Once `max_call_seconds` elapses, Miranda aborts that
attempt outright and rotates to the next key immediately, banning the slow
one — deliberately even if that key had already started forwarding content
(text already streamed to the web UI). The accepted
trade-off: on that specific interleaving, the next key's full answer can
duplicate a fragment the user already saw, which beats making them wait out
the stall. This is `keyrotation`'s `errMaxCallTimeout` in
[`miranda-llm`](https://github.com/archer-developer/miranda-llm) — see that
module's `gemini`/`anthropic`/`openaicompat` packages for the exact
retry-safety reasoning (`BanIfSlow` vs. `errMaxCallTimeout`).

Separately, each provider can carry its own `escalation` block — the model
itself hands a hard turn off mid-conversation, one hop at a time, seeing
only its own escalation tool at each step:

```mermaid
flowchart LR
    A["Cheap default model"] -->|"model escalates"| B["Stronger model"]
    B -->|"can escalate again"| C["Even stronger model"]
```

See `config/llm.yaml` for a worked 3-tier example, including per-hop
`description` overrides that name a specific missing capability (e.g. "you
can't run code, escalate for that") instead of a generic "too complex" default.

### MCP servers

`mcp.servers` is how any [MCP](https://modelcontextprotocol.io) server
becomes a set of tools the model can call — Home Assistant (see below) is
one example among many. A few purpose-built ones pair well with Miranda:

| Server                                                                                               | Adds                                                                                                                        |
|------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------|
| [miranda-code-execution-sandbox](https://github.com/archer-developer/miranda-code-execution-sandbox) | Sandboxed Python/bash execution, plus the file upload/download the web UI uses                                              |
| [miranda-diary](https://github.com/archer-developer/miranda-diary)                                   | Personal journal entries, story anything with biomecric encryption                                                          |
| [miranda-yazio](https://github.com/archer-developer/miranda-yazio)                                   | Nutrition/calorie tracking via YAZIO                                                                                        |
| [miranda-medical-card](https://github.com/archer-developer/miranda-medical-card)                     | Scan and collect all your medical data in one place and ask AI about it. Plan you meds, vactination and other medical needs |

```yaml
mcp:
  servers:
    - name: code_exec_sandbox
      url: "http://127.0.0.1:8788/mcp"
      token_env: "SANDBOX_MCP_TOKEN"
      enabled: true
```

A server that's down at startup never blocks it — Miranda retries in the
background until it comes up, no restart needed.

A server entry can also opt into receiving a user's data-encryption key
(`encryption_key_allowed: true`, requires `https://` — see [Data
encryption](#data-encryption) below).

## Web tools

`web_search`/`web_fetch` give every model live web access via
[Tavily](https://tavily.com), identically no matter which provider handles
the turn — this is what a cheap/free-tier model reaches for instead of a
provider-native search tool with its own separate quota.

```yaml
tavily:
  api_key_env: "TAVILY_API_KEY" # from https://app.tavily.com
  web_search:
    enabled: true
    max_results: 5
  web_fetch:
    enabled: true
```

`web_search` returns titles, URLs, and snippets; `web_fetch` pulls a
specific URL's readable text (typically one from a search result, or one
the user gave directly). Both names are shared with `anthropic_tools`'/
`gemini_tools`' own native equivalents on purpose — don't enable a
provider's native web tool *and* these on the same provider, since a
duplicate tool name is a hard conflict, not just redundancy.

## TTS

Miranda does not synthesize speech itself. Voice is the job of
[`miranda-tts`](https://github.com/archer-developer/miranda-tts), a separate
Gemini-backed service, used in two ways:

| Request source | Who speaks | How |
|---|---|---|
| Home Assistant Assist pipeline (`ha_assist`) | HA's pipeline TTS engine | `miranda-tts` appears in HA as a Wyoming TTS entity; the pipeline streams the reply through it. Miranda only returns the text — **it never speaks these turns itself**, so a reply is voiced exactly once. See [Home Assistant as a Wyoming TTS server](#home-assistant-as-a-wyoming-tts-server). |
| Anything else (Telegram, web UI, CLI, reminders) | Nobody, unless asked | The model calls `speak_reply`; Miranda resolves the speaker's friendly name to an `entity_id` and asks `miranda-tts` to play it — on a Home Assistant Voice satellite (`assist_satellite.announce`) or a media player such as a Yandex Station. |

`speak_reply` is fire-and-forget (the turn never waits for playback), and
`stop_speech` interrupts it. Neither is offered on `ha_assist` turns, and
both are hidden unless the `miranda-tts` MCP server is connected.

```yaml
tts:
  default_device: "Станция Мини 3 Про" # friendly name of a media_player or assist_satellite
  speak_reply_tool: true
  stop_speech_tool: true

mcp:
  servers:
    - name: miranda-tts
      url: "http://192.168.1.94:8794/mcp"
      token_env: "MIRANDA_TTS_MCP_TOKEN"
      enabled: true
```

Resolving a friendly name needs `HA_BASE_URL` / `HA_TOKEN` (see below).
Gemini keys, model and voice are configured in `miranda-tts`, not here.

## Memory & conversation history

Two things persist across conversations, and both are per-person:

- **Durable facts** — either saved immediately when the model calls
  `remember_this` mid-conversation, or folded in by an end-of-session
  summarization pass (`memory.auto_summarize`) as a safety net. Both write
  to one markdown file per person (`data/memory/<user_id>.md`), read back
  into the system prompt on every turn.
- **Past conversations** — every conversation is kept in the history
  database after it ends. The model can search them with `search_history`
  when you reference something from before ("помнишь мы говорили о..."),
  and resume a specific one as the *active* conversation with
  `restore_conversation` ("давай вернёмся к тому разговору", or just
  "к последнему диалогу" for whichever ended most recently).

```yaml
memory:
  auto_summarize: true
  explicit_tool: true # remember_this
  search_history_tool: true # search_history + restore_conversation
  session_idle_timeout_minutes: 60 # how long before an idle chat is closed and summarized
```

A conversation only closes (and becomes searchable/restorable) after it's
been idle for `session_idle_timeout_minutes`, or the model calls
`end_conversation` — asking "let's start fresh" doesn't lose it, it just
ends it. `forget_conversation` is the other case: deletes the current
conversation outright, no summary kept.

## Google Calendar

Lets Miranda check free/busy time, list events, and create, update, or
delete events on a household member's own Google Calendar — connected
per-person via OAuth, not a single shared account.

```yaml
oauth:
  enabled: true
  public_base_url: "https://miranda.example.com" # needs HTTPS, so a reverse proxy in front
  master_key_env: "OAUTH_MASTER_KEY" # openssl rand -base64 32
  providers:
    - name: google_calendar
      client_id_env: "GOOGLE_OAUTH_CLIENT_ID"
      client_secret_env: "GOOGLE_OAUTH_CLIENT_SECRET"
```

1. Create an OAuth 2.0 Client ID (type "Web application") in the [Google
   Cloud Console](https://console.cloud.google.com/apis/credentials), with
   a redirect URI of `<public_base_url>/oauth/callback/google_calendar`.
2. Set `GOOGLE_OAUTH_CLIENT_ID`/`GOOGLE_OAUTH_CLIENT_SECRET` and
   `OAUTH_MASTER_KEY`, and enable `oauth` as above.
3. Ask Miranda to connect your calendar — it calls `oauth_authorize` and
   sends you a one-time link to sign in with Google. Once connected,
   `calendar_list_calendars`, `calendar_list_events`, `calendar_freebusy`,
   `calendar_create_event`, `calendar_update_event`, and
   `calendar_delete_event` are available to every conversation of yours.

This talks to the plain Calendar API v3 REST endpoints directly
(`internal/calendar`) — not Google's hosted Calendar MCP server, which
requires enrollment in the Google Workspace Developer Preview Program.

## Redaction

Miranda masks sensitive values out of text **before writing it to disk**:

```
you say:     пин-код от телефона Ани 665533
gets stored: пин-код от телефона Ани ******
```

This covers the dialog database (and its search index), the memory files,
scheduled-task prompts, `logs/llm.log` and `logs/anomalies/`. It's on by
default — turn it off with `redact.enabled: false`.

**The boundary is the disk, not the network.** The request Miranda sends to
the model still contains what you actually typed, so the assistant can act on
a pin code you just gave it. But the next turn replays the conversation from
the database, so from then on it sees the mask. Masking is one-way: there is
no vault, no "reveal" button, and no un-masking command.

Detection is deterministic — no second model call, and the same input always
gives the same output. Two kinds of rules:

- **Trigger + nearby value** — a word like `пин-код`, `пароль`, `password`,
  `cvv` followed by something value-shaped within ~40 characters. This is what
  catches a bare six-digit number, which no pattern could flag on its own
  without also flagging "мне 45 лет". Russian case endings are handled, and
  "промокод" is correctly *not* a match for "код".
- **Self-identifying formats** — no trigger needed: card numbers (verified by
  Luhn checksum, so ordinary long numbers are safe), JWTs, `sk-`/`ghp_`/`AIza`
  API keys, `Bearer` credentials, PEM private key blocks, SNILS, IBAN.

Tune the trigger lexicon, the exclusion list and the window in the `redact:`
section of `config.yaml.dist`. To add one deployment-specific pattern without
replacing the built-in lexicon, use `extra_patterns`:

```yaml
redact:
  extra_patterns:
    - 'ACME-(\d{6})'   # with a capture group, only group 1 is masked
```

If a rule masks too much, the trigger lexicon is the first thing to narrow —
and `log_level: debug` reports how many values each turn masked, and under
which rules, without ever logging the values themselves.

**What it won't catch.** A bare value with no trigger word near it and no
recognisable format is left alone — a lone `665533` in the middle of nothing
is indistinguishable from "мне 45 лет", and the alternative is masking every
number you ever say. In normal use the words around a secret supply the
trigger, which is what the rules are built on.

## Logging

| File               | Contents                                                                                                 |
|--------------------|----------------------------------------------------------------------------------------------------------|
| `logs/miranda.log` | Everything printed to the terminal, mirrored, size-rotated                                               |
| `logs/llm.log`     | Every LLM request/response — system prompt, messages, tools, reply or error — tagged `conversation=<id>` |

`llm.log` is the tool for "why didn't the model do what I expected" —
grep one dialog's turns out by its conversation id, across every provider
hop including escalation.

Both files are redacted (see [Redaction](#redaction)), so a run of `*` in a
trace is a masked secret rather than a bug.

## Web UI

A monitoring dashboard at `server.http_addr` (`http://localhost:8787` by
default) — live log tail, dialog history, and a debug text box hitting the
same input path Home Assistant uses.

Set `server.tls.enabled: true` to also serve HTTPS on `server.tls.addr`
(`:8443` by default) — plain HTTP on `http_addr` keeps working either way.
With no certificate/key pair at `server.tls.cert_file`/`key_file`, Miranda
generates a self-signed one itself at startup, valid for `localhost`,
`127.0.0.1`, and any `server.tls.hosts` you list. Browsers will show a
one-time trust warning for a self-signed cert; for a certificate they trust
automatically (or for WebAuthn/Telegram, which need one), front Miranda
with a reverse proxy instead and point those features at *its* hostname.

### Login

Signing in is mandatory — no anonymous access, no opt-out. With no `users`
configured, the dashboard is simply unreachable (fail-closed by design).
Passwords and passkeys are checked by
[miranda-auth](https://github.com/archer-developer/miranda-auth) (see
below), which must list every user named here:

```yaml
users:
  - username: alex
    full_name: "Alex"
    ha_user_id: "" # links this account to HA's speaker recognition — see below
    telegram_name: "" # see Telegram bot
    language: "ru" # ru | be | en
```

**Username is the canonical identity** — the same memory file and history
rows are used whether someone talks to Miranda by logging into the web UI
or by speaking through HA. `ha_user_id` bridges the two: HA sends its own
speaker-recognition id with every voice turn, and if it matches, Miranda
maps it to that user automatically (an unmatched id is logged so you can
find the right value).

### Auth service (miranda-auth)

Passwords, passkeys, login sessions and the encryption keyring live in
[miranda-auth](https://github.com/archer-developer/miranda-auth) — extracted
from Miranda into its own service
([ADR 001](docs/adr/001-delegate-auth-to-miranda-auth.md)) so the whole
family can share one login: Miranda's web UI and the
[baby terminal](#baby-terminal-miranda-baby-terminal) are both clients of
it, on the same host. Miranda keeps its login page and cookie and relays
every login, session check, passkey call and key lookup to it over HTTPS:

```yaml
auth:
  url: "https://127.0.0.1:8795"
  token_env: MIRANDA_AUTH_CLIENT_TOKEN   # Miranda's client token, in .env
  ca_cert: "./data/tls/miranda-auth-cert.pem"  # miranda-auth's data/tls/cert.pem
  cert_sha256: ""                        # optional extra pin
storage:
  # miranda-auth's databases: Miranda never opens them, its backup
  # snapshots them.
  keyring_sqlite_path: "/path/to/miranda-auth/data/keyring.db"
  webauthn_sqlite_path: "/path/to/miranda-auth/data/webauthn.db"
```

Every user in `users` must also exist in miranda-auth: start-up logs a
warning for any that doesn't. While miranda-auth is unreachable, nobody can
log in, pages answer `502` without logging anyone out (a session Miranda
checked in the last 60 seconds keeps working until that check expires), and
encrypted tool calls fail instead of running without the key. A
miranda-auth restart locks every user's key until they log in to the web UI
again. Five wrong passwords for one user within 15 minutes refuse that
user's password login through Miranda until the oldest of them is 15
minutes old, and `login_rate_limit.per_client_global_max` failed password
logins through Miranda (10 in this deployment; miranda-auth ships 50), for
any usernames, refuse every password login the same way (miranda-auth's
rate limits; a miranda-auth restart clears them). Passkey login is not
limited.

### Baby terminal (miranda-baby-terminal)

[miranda-baby-terminal](https://github.com/archer-developer/miranda-baby-terminal)
is the family's phone app for the baby journal: an installable PWA with a
Go backend that logs feedings, diapers and sleep with one tap — at night,
without voice — and shows the child's day as a 24-hour chart plus
weight/height growth curves. It is a second client of the same
miranda-auth (verify-only: it checks logins and sessions but never receives
encryption keys), and an MCP client of
[miranda-medical-card](https://github.com/archer-developer/miranda-medical-card)
with its own token limited to the journal and read-only card tools. The
browser never sees either token, and the terminal stores nothing — every
entry lands in the child's medical card, which is also where Miranda reads
them from when answering "how did the baby sleep last night?" by voice.
Miranda itself is not in the terminal's loop: no LLM, every screen
deterministic. Setup and deployment live in its own README.

### Passkey (WebAuthn) login

Passwordless sign-in — Face ID, Touch ID, a phone's screen lock, a USB key —
alongside the password form. Configured in miranda-auth (`webauthn.enabled`,
`rp_id`, `rp_origins`); Miranda shows the passkey button whenever
miranda-auth reports passkeys on. Needs a secure context — HTTPS, or
`http://localhost` for local dev. **Changing `rp_id` later orphans every
registered passkey.**

Register from the web UI's profile screen; the login page then leads with
whichever method (password or passkey) last worked on that browser,
tucking the other one behind a single click.

### Data encryption

Always-on per-user encryption for data handed to external MCP tools —
today the [miranda-diary](https://github.com/archer-developer/miranda-diary)
tool, but not tied to it specifically. Builds on passkey login above: a
random master key is generated once per user and unlocked in miranda-auth's
memory at login, via a registered passkey's WebAuthn PRF output and/or your password
as a fallback — never via the same hash your password is checked against.
There's nothing to turn on for the keyring itself; what you do configure is
which MCP servers are allowed to receive the key:

```yaml
mcp:
  servers:
    - name: diary
      url: "https://diary.example.com/mcp" # must be https://
      encryption_key_allowed: true
```

Only a server explicitly marked `encryption_key_allowed: true` *and*
reachable over `https://` ever receives the key, injected invisibly into
that server's own tool calls. See **[`docs/adr/002-encryption.md`](docs/adr/002-encryption.md)**
for the full design, threat model, and known limitations (there's no
recovery key — losing every passkey and never having logged in with a
password permanently loses access to anything encrypted this way).

### Language

Belarusian (default), Russian and English — switch with the header's
RU/BE/EN links, or set a per-user default via `language`. UI chrome only;
what language you can *talk to Miranda in* is unconstrained.

---

## Home Assistant integration

Two **independent** integration points — separate tokens, separate HA
integrations:

```mermaid
flowchart LR
    HA1["Home Assistant<br/>entities & services"] -->|"MCP server"| M1(["Miranda"])
    M2(["Miranda"]) -->|"Conversation agent"| HA2["HA Assist pipeline"]
```

### Home Assistant as an MCP server

Gives Miranda's agent loop the ability to call HA services and read entity
state.

1. **Settings → Devices & Services → Add Integration** → **"Model Context
   Protocol Server"**. Exposes an MCP endpoint at
   `http://<ha-host>:8123/api/mcp`.
2. **Settings → Voice Assistants → Expose** — toggle on whatever you want
   Miranda to see. Anything not exposed there is invisible to it.
3. **Create a Long-Lived Access Token**: profile → Security → Long-lived
   access tokens. Consider a dedicated, limited HA user rather than an
   admin's token.
4. Wire it in:
   ```bash
   export HA_MCP_TOKEN="<the long-lived access token>"
   ```
   ```yaml
   mcp:
     servers:
       - name: ha
         url: "http://<ha-host>:8123/api/mcp"
         token_env: "HA_MCP_TOKEN"
         enabled: true
   ```
5. *(Optional)* `speak_reply` and spoken reminders look up a speaker's
   friendly name (`tts.default_device`, the tool's `device` argument) via
   HA's REST API, which needs its own `HA_BASE_URL`/`HA_TOKEN` — reuse the
   token above, or mint a separate one.

### Miranda as a Home Assistant conversation agent

A thin custom_component (`ha-integration/miranda`) that forwards Assist
pipeline text to Miranda and speaks its reply back — no LLM logic lives in
HA itself.

**Requires**: Home Assistant 2024.6+, and a Miranda instance reachable from
your HA host.

1. Copy `ha-integration/miranda` into HA's `custom_components/` directory
   and restart HA.
2. **Settings → Devices & Services → Add Integration** → **"Miranda"**.
   Fill in the base URL and the bearer token (the value of whichever env var
   `server.auth_token_env` names — `MIRANDA_AUTH_TOKEN` by default).
   Validated live against Miranda's `/healthz` before saving.
3. **Settings → Voice Assistants**, set **Conversation agent** to
   **Miranda**. The reply is spoken by the pipeline's own TTS engine — set
   it up as described in [Home Assistant as a Wyoming TTS
   server](#home-assistant-as-a-wyoming-tts-server) — exactly once. Every
   other channel (web UI, Telegram) stays silent unless the model
   explicitly calls `speak_reply`.
4. Ships with English, Russian, and Belarusian config-flow translations,
   matched to your HA profile's language automatically.

### Home Assistant as a Wyoming TTS server

Voice replies for the Assist pipeline come from `miranda-tts`, which speaks
the Wyoming protocol — Home Assistant's built-in **Wyoming Protocol**
integration turns it into a streaming `tts.*` entity (audio starts playing
while Gemini is still synthesizing). No custom component is involved.

1. Deploy and start [`miranda-tts`](https://github.com/archer-developer/miranda-tts)
   (Wyoming listener on port `10400` by default).
2. **Settings → Devices & Services → Add Integration** → **"Wyoming
   Protocol"**, host = the `miranda-tts` host, port `10400`. (This sits next
   to the existing Wyoming entry for speech-to-text, if you use one.)
3. **Settings → Voice Assistants** → your pipeline → **Text-to-speech**: pick
   the new entity (replacing any placeholder such as a null TTS).
4. Make sure Miranda itself is not also configured to speak `ha_assist`
   turns — it isn't, by design; there is nothing to disable on Miranda's
   side.

### Testing the full loop

- **No hardware needed**: Voice Assistants → your pipeline → **"Try"**.
- **Bypass HA entirely**:
  ```bash
  curl -X POST http://<miranda-host>:8787/api/v1/input \
    -H "Content-Type: application/json" \
    -d '{"source":"cli","user_id":"debug","text":"привет"}'
  ```
- Watch the web UI's live log tail while testing either path.

### Troubleshooting

| Symptom                                        | Likely cause                                                                                                                                         |
|------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------|
| Config flow shows "cannot_connect"             | Wrong base URL, Miranda not running, or a network path issue. Test `curl http://<host>:8787/healthz` from the HA host.                               |
| Assist can't reach Miranda                     | Same as above, or a non-200 reply — a 401 means the integration's bearer token doesn't match the value of the env var `server.auth_token_env` names. |
| An entity is missing from Miranda's tools      | Not toggled on under Voice Assistants → Expose.                                                                                                      |
| Logs show "mcp: failed to connect, will retry" | Check the MCP Server integration, the URL/port, and that `HA_MCP_TOKEN` is valid. Retries automatically — no restart needed once fixed.              |

---

## Telegram bot

Household members can talk to Miranda from Telegram — same agent loop,
same memory, keyed by the same username. Needs HTTPS, so only usable
behind a reverse proxy.

```mermaid
flowchart LR
    U["Household member"] --> TG["Telegram"]
    TG -->|"webhook"| M(["Miranda"])
    M -->|"same agent loop<br/>as every channel"| TG
    TG --> U
```

1. **Create the bot**: message [@BotFather](https://t.me/BotFather),
   `/newbot`, follow the prompts.
2. **Set the token**:
   ```bash
   export TELEGRAM_BOT_TOKEN="<the token from BotFather>"
   ```
3. **Configure**:
   ```yaml
   telegram:
     enabled: true
     public_base_url: "https://miranda.example.com" # your reverse proxy
     send_message_tool: true
   ```
4. **Map household members** — one Telegram `@username` per account:
   ```yaml
   users:
     - username: alex
       telegram_name: "@alex_tg"
   ```
   An unmapped account is dropped before it ever reaches the model.
5. **Restart.** The webhook (and its auth secret) is registered with
   Telegram automatically on every startup — nothing to rotate by hand,
   *for the one instance that should own it*. Running a second,
   non-production instance against the same token? Set
   `telegram.register_webhook: false` on it, or its startup steals the
   webhook from the real deployment.
6. **Say something to the bot** — the first message is what teaches
   Miranda that person's chat id, which also unlocks proactive sends.

With `send_message_tool: true`, the model can push a message to Telegram
on its own — but only when asked for Telegram by name (*"отправь мне в
Телеграм список покупок"*), to a named household member or the current
user. A generic "send to my phone" ask routes to
[`send_notification`](#notifications) instead — see that section for why.

---

## Notifications

The default proactive channel — a persisted per-user feed (the bell icon
in the web UI header) with an optional Web Push leg on top, so a
notification can reach a household member's phone as a real OS
notification even with no Miranda tab open. Reminders
(`create_reminder`/[Scheduled tasks](#scheduled-tasks) below) land here by
default now; Telegram is no longer auto-CC'd on every firing — it only
fires when a reminder's origin literally was Telegram, or someone
explicitly asks for Telegram by name. See
[`docs/adr/011-native-notifications.md`](docs/adr/011-native-notifications.md)
for the full design.

```mermaid
flowchart LR
    R["Reminder fires /<br/>send_notification tool"] --> N(["internal/notify"])
    N --> F["Feed (bell icon)"]
    N -.->|if web_push enabled| P["Browser push<br/>(even tab closed)"]
```

The feed itself needs no setup — it's on by default (`notify.enabled:
true`). Browser push is opt-in and needs a VAPID keypair plus HTTPS (the
Push API refuses to work over plain HTTP, other than `localhost`):

1. **Generate a keypair**:
   ```bash
   go run ./cmd/miranda vapid-keys
   ```
2. **Set the private key**:
   ```bash
   export WEBPUSH_VAPID_PRIVATE_KEY="<the private key printed above>"
   ```
3. **Configure**:
   ```yaml
   notify:
     web_push:
       enabled: true
       vapid_public_key: "<the public key printed above>"
       subject: "mailto:you@example.com" # or an https: URL
   ```
4. **Restart**, then open the web UI over HTTPS, go to Profile, and click
   "Enable push notifications" — the browser will ask for notification
   permission once.

On iOS, Safari only supports Web Push once the PWA has actually been added
to the home screen (iOS 16.4+) — a plain open Safari tab can't subscribe,
regardless of this config. That's a platform limitation, not something
`web_push.enabled` can work around.

With `send_notification_tool: true` (on by default alongside `notify.enabled`),
the model can push a notification on its own — *"отправь Ане нотификацию,
что ужин готов"*. `send_telegram` still exists for when someone explicitly
asks for Telegram by name.

---

## Scheduled tasks

On by default (`schedule.enabled: true`). Four tools —
`create_reminder`, `create_scheduled_task`, `list_scheduled_tasks`,
`delete_scheduled_task` — let the model set its own reminders and
routines in plain language. `schedule`/`run_at` are mutually exclusive —
exactly one per task — and cron is the standard 5-field format, evaluated
in the server's local time zone.

- **`create_reminder`** — a passive notification: *"сегодня в 22:00
  напомни мне выпить тёмного пива"* → delivered directly at fire time via
  [Notifications](#notifications) (plus voice if it was created over
  `ha_assist`, or Telegram if it was created from a Telegram
  conversation) — **never** replayed through the model, so it can't
  reinterpret its own reminder text as a fresh request and reschedule
  itself. See
  [`docs/adr/010-reminders-vs-scheduled-tasks.md`](docs/adr/010-reminders-vs-scheduled-tasks.md)
  for why this is a separate tool from the one below.
- **`create_scheduled_task`** — a genuinely agentic prompt, replayed
  through the full agent loop when due, exactly as if the user had just
  said it: *"каждое утро в 9:01 голосом пожелай доброго утра, получи курс
  моих монет и зачитай голосом"* → a cron `schedule` (`1 9 * * *`),
  decomposed by the model at fire time into `speak_reply` + a web-search
  tool call. A fired task is silent by default — it has to explicitly
  call `speak_reply`/`send_notification`/`send_telegram`/etc. if it wants
  output somewhere.

---

## Database backups

Off by default (`backup.enabled: false` — see `config/config.yaml.dist`).
When enabled, a background ticker (`internal/backup`) runs every
`backup.interval_minutes` and produces one new
`backup.dir/miranda-<UTC timestamp>.tar.gz` archive containing:

- Every `storage.*_sqlite_path` file that currently exists, via one
  `VACUUM INTO` per store rather than a raw file copy — a plain `cp` of a
  live SQLite file can catch a torn page mid-write, `VACUUM INTO` can't —
  each snapshot is also run through `PRAGMA integrity_check` before it's
  trusted.
- This deployment's `config/*.yaml` files (a restored backup can't even
  start without them), copied into a `config/` subdirectory.
- The `.env` file Miranda was started with, if one exists — included
  deliberately despite holding API keys/`OAUTH_MASTER_KEY`: `oauth.db` is
  encrypted under a key that lives only there, so a backup without it can
  never be decrypted. File permissions (e.g. a `.env`
  restricted to the owner) are preserved on copy.
- A `manifest.json` listing what's inside (generation time, each database's
  size and SHA-256).

Everything above is staged and verified on local disk first
(`backup.temp_dir`, defaulting to the OS temp directory) and only ever
reaches `backup.dir` as one finished archive, copied in via a `.tar.gz.part`
+ atomic rename. This matters because `backup.dir` is routinely a network
mount (CIFS/SMB to a NAS) in production, and SQLite's `VACUUM INTO` cannot
take the lock it needs on a *destination* file that lives on such a
filesystem — it fails outright with `database is locked (5) (SQLITE_BUSY)`,
even though the identical `VACUUM INTO` against a local path succeeds. A
plain file copy has no such locking requirement, so routing everything
SQLite-shaped through local disk first, and only ever copying a finished
file toward the network mount, works regardless of what `backup.dir` is
backed by.

Old archives beyond `backup.retention_count` are deleted after each
successful run, along with any leftover `.tar.gz.part` file older than 24h
(a sign of a run that crashed mid-upload). Any input that doesn't exist yet
(an unused optional store, a missing `.env`) is silently skipped rather than
failing the run.

`backup.dir` can be a relative path for local/dev use, but is meant to be
pointed at a separately mounted disk in production (an absolute path like
`/mnt/backup/miranda`) — a backup that lives on the same disk as the data
it backs up doesn't protect against losing that disk. `backup.temp_dir`, by
contrast, must be ordinary local disk — that's the whole point. Markdown
memory (`storage.memory_dir`) isn't covered — only the SQLite stores and
config, since `VACUUM INTO` is a SQLite-specific mechanism and memory wasn't
in scope for this pass.

### Restoring from a backup

```bash
mkdir -m 700 /tmp/restore
tar xzf miranda-20261009-120000.tar.gz -C /tmp/restore
cat /tmp/restore/manifest.json          # sanity-check what's inside
sqlite3 /tmp/restore/miranda.db 'PRAGMA integrity_check'  # should print "ok"

systemctl --user stop miranda           # on the server: stop the running process first
cp /tmp/restore/miranda.db ~/miranda/data/miranda.db     # repeat per Miranda store in the archive
cp /tmp/restore/.env ~/miranda/.env
cp -r /tmp/restore/config/. ~/miranda/config/
systemctl --user start miranda
```

`keyring.db` and `webauthn.db` in the archive are **miranda-auth's**
databases (`storage.keyring_sqlite_path` and `storage.webauthn_sqlite_path`
point at its files; Miranda never opens them). Restore them into
miranda-auth's data directory with miranda-auth stopped, removing any
journal left next to the old files first:

```bash
systemctl --user stop miranda-auth
rm -f ~/miranda-auth/data/keyring.db-journal ~/miranda-auth/data/webauthn.db-journal
install -m 600 /tmp/restore/keyring.db  ~/miranda-auth/data/keyring.db
install -m 600 /tmp/restore/webauthn.db ~/miranda-auth/data/webauthn.db
chmod 700 ~/miranda-auth/data
systemctl --user start miranda-auth     # locks every key: everyone logs in once
```

The archive does not hold miranda-auth's own `config/config.yaml` (the
users' password hashes, the clients, miranda-auth's `webauthn.rp_id`) or
its `.env` (the client tokens): keep a copy of both outside the server
(mode 600, in encrypted storage) and restore them from there. Without them
the restored databases can't be used.

Nor does it hold miranda-auth's certificate (`data/tls/cert.pem` and
`key.pem`) or Miranda's copy of it (`auth.ca_cert`). On a new host
miranda-auth generates a new certificate, and Miranda's `auth.ca_cert` and
`auth.cert_sha256` stop matching it: keep the certificate with the
off-server copy of miranda-auth's config and `.env`, or copy the new
`cert.pem` to Miranda's `auth.ca_cert` path and update `auth.cert_sha256`.

### Manual backups

`miranda backup` runs one backup cycle and exits, without starting the full
service (no HTTP server, no MCP connections) — useful for a one-off backup
before a risky change, or to confirm `backup.dir` (especially an external
disk mount) is actually writable before turning `backup.enabled` on. It
uses `backup.dir`/`backup.retention_count` from `config.yaml` regardless of
`backup.enabled`, since that flag only gates the automatic ticker, not this
explicit invocation. On the production server:

```bash
ssh archer@miranda '~/miranda/miranda backup'
```

Run it locally the same way, from the repo root after `go build`:

```bash
./miranda backup
```

## License

Miranda is licensed under the **[PolyForm Noncommercial License 1.0.0](LICENSE)**.

**Free for noncommercial use.** Run it at home, for your family, study it,
modify it, share your changes — no permission needed, no strings. The same
goes for charities, schools, universities, public research bodies, and
government institutions, however they are funded.

**Commercial use needs a separate license.** Building a paid product or
service on this code, bundling it into something you sell, or running it as
part of a commercial offering is not covered by these terms.

Commercial licenses are available — open an issue or email
<archer.developer@gmail.com>. Asking is welcome; the answer is not
automatically no.

Note that this makes Miranda *source-available*, not open source in the OSI
sense — the noncommercial restriction is exactly what the OSI definition
disallows. Dependencies keep their own permissive licenses (Apache-2.0, MIT,
ISC) and are unaffected.
