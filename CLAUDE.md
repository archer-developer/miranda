# Miranda — project notes for Claude Code

Miranda is a standalone Go Agent Service — a full personal assistant for
home and family (smart home control, diary/notes/reminders, nutrition
tracking, open-ended tasks, general conversation), not just a Home
Assistant voice add-on — see `README.md` for architecture, build/test
commands, and the HA integration.

## Environment facts

- **Sibling repos checked out locally**: `../miranda-llm` (the `llmtrace`
  package referenced throughout this doc — router/tracer logic lives there,
  not in this repo), `../miranda-medical-card` (referenced under Logging for
  its own `llm-trace` debugging workflow), `../miranda-diary`,
  `../miranda-code-execution-sandbox`, `../miranda-yazio` (the MCP servers
  listed in `README.md`). When a reference elsewhere in this file names one
  of these by path, it means "look in that sibling directory," not
  somewhere inside this repo.
- **Home Assistant version: 2026.7.2.** Always check API/integration
  documentation and behavior against this version specifically — HA's
  conversation entity platform, MCP Server integration, and other APIs
  referenced here evolve quickly between versions.
- **Yandex Station integration**: we use
  [AlexxIT/YandexStation](https://github.com/AlexxIT/YandexStation) as the
  HA custom_component that exposes Yandex Stations as `media_player`
  entities. Miranda no longer talks to them for speech: playback is owned by
  the separate `miranda-tts` service, which plays a Gemini-rendered clip via
  `media_player.play_media` with `media_content_type: music` and a URL
  (never `dialog` — that reopens the station's own mic) — **not yet verified
  on real hardware**. Miranda only resolves a speaker's friendly name to an
  `entity_id` (`internal/ha`, media_player or assist_satellite) and hands it
  to `miranda-tts`. When touching that code, check against this specific
  integration, not HA's generic `media_player` or other Yandex integrations.

## Conventions

- Write explanatory comments (doc-comments on exported symbols, comments on
  non-obvious logic) — this project intentionally diverges from a
  terse/no-comments default; see repo history for why.
- No Docker, no cgo. Single static Go binary (`CGO_ENABLED=0`), pure-Go
  SQLite (`modernc.org/sqlite`). Keep new dependencies cgo-free **and
  permissively licensed** — today every one is Apache-2.0/MIT/ISC. Miranda
  itself ships under the PolyForm Noncommercial License 1.0.0 (see
  `LICENSE`), which is a restriction Miranda's own copyright holder is free
  to impose; pulling in a copyleft dependency (GPL/AGPL/LGPL/MPL) would
  impose terms *on* Miranda instead, so check a new module's license before
  adding it.
- Config: every field has a Go-level default in `internal/config.Default()`;
  `config.yaml` only needs to override what differs.

## Architecture: agent loop, sessions, and memory

Two independent stores back everything conversation- and memory-related:

| Aspect | `internal/history` (SQLite) | `internal/memory` (markdown) |
|---|---|---|
| Holds | Raw dialog log: every message, tool call, per-conversation recap/system-prompt snapshot | Distilled, durable facts about a user that persist across every conversation |
| Granularity | Per conversation | One file per user (`data/memory/<user_id>.md`) |
| Written by | `AppendMessage`/`AppendToolCall` every turn; `EndConversationWithSummary` on session close | `remember_this` tool (append); summarization pass (replace `## Preferences`); web UI editor (full overwrite) |
| Read by | `search_history` tool (past, ended conversations only); web UI dialog browser (own conversations only) | Every turn, injected into the system prompt |

Both are written through `internal/redact` — see **Redaction** below. Neither
holds a raw pin code or password, even though the model saw one.

### Session ownership

Session continuity is **server-owned, keyed only on user identity** —
`InputRequest.ConversationID` is accepted for backward-compatible request
shape but never read. The same user on any channel (HA, web UI, Telegram,
future mobile) always continues the same open conversation, because
`resolveConversation` looks it up via `history.OpenConversation(userID)`.
Only the idle timeout (`Memory.SessionIdleTimeoutMinutes`, default 60) and
the explicit `end_conversation`/`forget_conversation` tools ever close a
session.

```mermaid
sequenceDiagram
    participant Caller as HA / Web UI / future channel
    participant O as Orchestrator.Handle
    participant H as history.Store (SQLite)
    participant M as memory.Store (markdown)
    participant R as llm.Router
    participant T as MCP / local tools

    Caller->>O: POST /api/v1/input {user_id, text}
    O->>H: OpenConversation(userID)
    alt an open conversation exists
        H-->>O: Conversation{ID, ...}
        O->>H: ConversationMessages(ID)
    else none open
        O->>H: StartConversation(userID, source)
    end
    O->>M: Read(userID)
    M-->>O: memory markdown
    O->>H: AppendMessage(user, text)
    O->>H: SetSystemPrompt(convID, basePrompt + memory)
    loop until final text (max 15 tool iterations — `maxToolIterations`, internal/agent_loop/orchestrator.go)
        O->>R: Chat(messages, tools)
        R-->>O: text delta / tool call
        O-->>Caller: assistant text chunks published to the hub (chat/log view; never spoken from here)
        opt model requested a tool
            O->>T: executeTool(name, args, turnControl)
            T-->>O: result
            O->>H: AppendMessage(tool) + AppendToolCall
        end
    end
    O->>H: AppendMessage(assistant, finalText)
    alt forget_conversation was called
        O->>H: DeleteConversation(convID)
    else end_conversation was called
        O->>O: summarizeConversation(convID, userID)
    end
    O-->>Caller: {conversation_id, reply}
```

Destructive actions (`DeleteConversation`, ending+summarizing) only run
*after* the assistant's reply is recorded — a tool call mid-loop just sets
a flag on `turnControl`, so a request never loses the reply it already
generated.

### Orchestrators (`agent.orchestrator`)

The diagram's tool loop is one of two swappable **turn engines**
(`turnEngine`, `internal/agent_loop/engine.go`); everything else in
`Handle` — conversation resolution, memory, attachments, recording the
user/assistant messages, end/forget/restore, anomaly reporting — is shared.

- `miranda` (default): `mirandaEngine` → `runAgentLoop` over `llm.Router`.
- `claude_code`: `claudeCodeEngine` (`claude_code_engine.go`) — one
  long-lived headless Claude Code process per user (`miranda-llm/claudecode`'s
  `Process`, shared with miranda-medical-card,
  stream-json, no session persistence, model `sonnet` by default, only the
  WebSearch/WebFetch built-in tools on), calling
  Miranda's tools back through a loopback "Miranda MCP" server whose tool
  list mirrors `availableTools` per turn and whose handlers go through
  `executeTool`/`recordToolCall`. Lazy tool groups are expanded up front
  (`turnControl.loadAllGroups`) — the CLI only applies tools/list_changed
  to its next message, never mid-turn; schema size is handled by the CLI's
  own deferral via `ToolSearch`, which `claude_code_engine.go`'s `builtinTools` always enables
  (without it every schema is inlined into every request). Restarted on a new conversation or a
  changed stable system prompt, replaying history into the fresh process.

Never add tool logic to either engine — add it to `availableTools`/
`executeTool` and both get it. See `docs/adr/013-claude-code-orchestrator.md`.

### Response routing

Miranda itself never speaks a turn's streamed text. An `ha_assist` reply is
voiced exactly once by Home Assistant's Assist pipeline: `conversation.py`
passes the returned reply text to the pipeline's TTS engine, which is the
`miranda-tts` service exposed as a Wyoming TTS entity (see README, "Home
Assistant as a Wyoming TTS server"). Every other source (web UI, Telegram,
scheduled tasks) is silent unless the model explicitly calls `speak_reply`,
`send_notification`, or `send_telegram`. `speak_reply` resolves the device's
friendly name to an `entity_id` (`internal/ha.ResolveSpeaker`; falls back to
`tts.default_device`) and asks the `miranda-tts` MCP server (`speak` tool) to
play it — asynchronously, in a goroutine under a context detached from the
turn, with failures published to the hub (`internal/agent_loop/speak.go`).
`stop_speech` calls its `stop` tool for every entity a speak is still
running on plus the default device. Both tools are withheld from `ha_assist`
turns (the pipeline already voices them — offering them would reopen the
double-voicing this design removed) and whenever `miranda-tts` isn't
connected; the server's own prefixed `miranda-tts_speak`/`_stop` tools are
always hidden from the model (`skip["miranda-tts"]` in `availableTools`).
There is no in-process TTS queue, so no barge-in or "wait for the station to
be idle" logic remains here. See `internal/telegram/CLAUDE.md` for the
Telegram channel details and `internal/notify/CLAUDE.md` for the native
notification channel.

### Session lifecycle

```mermaid
stateDiagram-v2
    [*] --> Open: StartConversation\n(no open conversation for this user)
    Open --> Open: turn arrives, no lifecycle tool called
    Open --> Ended: idle sweep past SessionIdleTimeoutMinutes\nOR end_conversation tool
    Open --> Deleted: forget_conversation tool
    Ended --> [*]: EndConversationWithSummary —\nexcluded from future OpenConversation lookups;\nrecap stored on the row, Preferences memory updated
    Deleted --> [*]: DeleteConversation —\nmessages/tool_calls/FTS entries all removed, no memory write
```

- **Idle timeout**: `sweepIdleSessions` (1-min ticker) →
  `Orchestrator.SummarizeIdleSessions` → `history.IdleConversations`.
- **Explicit end** (`end_conversation` tool): closes immediately via the
  same `summarizeConversation` helper the idle sweep uses.
- **Explicit forget** (`forget_conversation` tool): deletes entirely;
  no summarization, no memory write.

### Memory model

```mermaid
flowchart LR
    subgraph HIST["internal/history (SQLite)"]
        conv["conversations\nid, user_id, summary,\nsystem_prompt, ended_at"]
        msg["messages + tool_calls"]
        fts["messages_fts (FTS5)"]
    end
    subgraph MEM["internal/memory (data/memory/&lt;user&gt;.md)"]
        remembered["## Remembered\n(append-only)"]
        preferences["## Preferences\n(replaced wholesale)"]
    end

    remember_this["remember_this tool"] -->|append fact| redact
    summarize["idle sweep / end_conversation\n(summarizeConversation)"] -->|durable facts| redact
    summarize -->|1-3 sentence recap| redact
    editor["Web UI: GET/PUT /api/memory\n(own user only)"] -->|full overwrite| redact
    turn["every turn"] -->|Read| MEM
    turn -->|Append/SetSystemPrompt| redact
    turn -.->|AppendMessage| redact

    redact{{"internal/redact\nmasks on the way to disk"}} --> remembered
    redact --> preferences
    redact --> conv
    redact -.-> msg

    search["search_history tool"] -->|FTS lookup, ended conversations only| conv
    restore["restore_conversation tool"] -->|close current, then copy\nplain text turns into a new conv| conv
    msg -.->|kept in sync via triggers| fts
```

Every arrow into a store passes through `internal/redact` first — see
**Redaction** below. `fts` is masked for free: it is populated by triggers on
`messages`, so it only ever sees text that was already stored.

The diagram above is per-user memory (`data/memory/<user>.md`). Household-wide
memory (`data/memory/shared.md`) is deliberately narrower: the **only** write
path into it is an explicit, live `remember_this(scope="shared")` tool call
(`memory.RememberShared`) — `summarizeConversation`'s idle-sweep/
end_conversation distillation reads `shared.md` for context (so it can avoid
restating a fact the household already has) but never writes to it. An
earlier version also asked the model, in that same distillation call, for a
"## Shared" section and wrote each line straight to `RememberShared` — this
was removed after it let `shared.md` grow unbounded, since the model
routinely judged something that was really one person's own information
(medical events, meal logs) as "worth telling the whole household" simply
because it affects them too. See `internal/agent_loop/summarize.go`'s
`summarizeSystemPrompt` doc comment for the full history.

### Tools available to the model

Config flags live on `config.MemoryConfig` unless noted.

| Tool | Config flag | What it does |
|---|---|---|
| `remember_this` | `ExplicitTool` | Append one durable fact to memory immediately, mid-conversation. |
| `search_history` | `SearchHistoryTool` | FTS the user's *ended* conversations; returns each match's stored `Summary` plus its `conversation_id`. |
| `restore_conversation` | `SearchHistoryTool` | Resume a past (ended) conversation as the active session: closes the current one exactly like `end_conversation`, starts a fresh conversation, and replays the target conversation's plain user/assistant text turns into it (no tool calls/results) via `history.AppendMessage` — see `internal/agent_loop/restore.go`. Takes an optional `conversation_id` (from a prior `search_history` call); omitted, it resolves to `history.LastEndedConversation` for "давай вернёмся к последнему диалогу". Ownership (`UserID`) and `EndedAt != nil` are re-checked server-side, never trusted from the model's argument. |
| `end_conversation` | `EndConversationTool` | Close the current session immediately — same `summarizeConversation` path as an idle-timeout close: recap + durable facts are written, conversation stays in history (just excluded from future `OpenConversation` lookups). Use for "let's start a new conversation" — the old one is worth remembering. |
| `forget_conversation` | `ForgetConversationTool` | Delete the current conversation entirely — no summarization, no memory write, `DeleteConversation` removes messages/tool_calls/FTS rows outright. Use for "forget this"/"start over" — nothing from it should persist anywhere. |
| `speak_reply` | `config.TTSConfig.SpeakReplyTool` | Ask `miranda-tts` to speak the given `text` on a speaker (`device` friendly name, else `tts.default_device`) — non-`ha_assist` sources only; fire-and-forget. |
| `stop_speech` | `config.TTSConfig.StopSpeechTool` | Ask `miranda-tts` to interrupt speech started by `speak_reply` (and on the default device) — non-`ha_assist` sources only. |
| `send_notification` | `config.NotifyConfig.SendNotificationTool` | Push a notification to a household member's Miranda app (feed + optional browser push) — the **default** proactive channel. See `internal/notify/CLAUDE.md` and `docs/adr/011-native-notifications.md`. |
| `send_telegram` | `config.TelegramConfig.SendMessageTool` | Push a message to a household member's Telegram — only when the user explicitly names Telegram, per its own tool description (see `docs/adr/011-native-notifications.md`). See `internal/telegram/CLAUDE.md`. |
| `create_reminder` / `create_scheduled_task` / `list_scheduled_tasks` / `delete_scheduled_task` | `config.ScheduleConfig.Enabled` | Schedule a plain reminder (delivered directly at fire time, never replayed through the LLM) or an agentic prompt (replayed through the agent loop); list/cancel either. See `internal/schedule/CLAUDE.md` and `docs/adr/010-reminders-vs-scheduled-tasks.md`. |
| `web_search` | `config.TavilyConfig.WebSearch.Enabled` | Live web search via Tavily. See `internal/config/CLAUDE.md`. |
| `web_fetch` | `config.TavilyConfig.WebFetch.Enabled` | Fetch a URL's readable text via Tavily. See `internal/config/CLAUDE.md`. |
| `oauth_authorize` | `config.OAuthConfig.Enabled` | Start connecting a third-party account (Google Calendar) — sends the user an authorization link. See `docs/adr/008-oauth2-layer.md`. |
| `calendar_list_calendars` / `calendar_list_events` / `calendar_freebusy` / `calendar_create_event` / `calendar_update_event` / `calendar_delete_event` | `oauth.providers` includes `google_calendar` | Google Calendar via the plain Calendar API v3 REST endpoints (`internal/calendar`) — deliberately NOT Google's hosted Calendar MCP server, which requires Developer Preview Program enrollment. See `docs/adr/008-oauth2-layer.md`'s post-implementation update. |
| Escalation tool (name configurable per provider) | `config.LLMProvider.Escalation.Enabled` | Hand a hard turn to that provider's configured target. See `internal/config/CLAUDE.md`. |
| MCP tools (e.g. `ha_*`) | `config.MCPConfig.Servers[].Enabled` | HA and other MCP-exposed actions. See `internal/mcp/CLAUDE.md`. |

MCP server extensions (encryption-key injection, session-id injection,
file-download proxying) are bundled per server into `MCPServerExtension` —
see `internal/mcp/CLAUDE.md` and `docs/adr/`.

### Redaction

`internal/redact` masks sensitive values out of text **before it reaches
disk** — `"пин-код от телефона Ани 665533"` is stored as `"пин-код от
телефона Ани ******"`. On by default (`config.RedactConfig`), wired at every
write sink (SQLite stores, memory files, schedule prompts, `llm.log`,
`miranda.log`/journal) so no future write path can forget it. The boundary is
the disk, not the network — the in-flight request still carries the user's
real words to the model; masking only takes effect once a turn is replayed
back from a store. See **[`internal/redact/CLAUDE.md`](internal/redact/CLAUDE.md)**
for the detection rules (anchored vs. format), the full sink-wiring table, and
the deliberate gaps (e.g. Tavily debug logs, untriggered bare values).

### Logging

Two size-rotated files under `config.Logging.Dir` (`./logs` by default;
see `internal/config.LoggingConfig`):

- `miranda.log` — mirror of everything logged to stdout
  (`cmd/miranda.setupLogging`).
- `llm.log` — request/response trace (`Router.SetTracer`,
  `miranda-llm/llmtrace`). Every provider call (including every escalation
  hop) gets one block: exact system prompt, messages, tool names, and the
  model's response or error, tagged `conversation=<id>`. Use this to debug
  why a given prompt didn't produce the expected tool call or reply. Read it
  back with `go run ./cmd/miranda llm-trace [--conversation <id> | --latest |
  --untagged]` (mirrors miranda-medical-card's own `medical-dev llm-trace`) or
  via the web UI's Logs screen "LLM trace" tab — both the CLI and the web
  UI's backend (`internal/hub.Hub.LLMTraceWriter`) parse this format through
  the same shared `miranda-llm/llmtrace/analyze` package, so neither service
  maintains its own copy of that logic. Note the blocks are **redacted** —
  `redact.Tracer` masks each dump before `llmtrace` frames it, so a `*****`
  in a trace is a real secret that was masked, not a bug. Turn
  `redact.enabled` off temporarily if a trace is genuinely unreadable
  because of it.

### Reviewing `logs/anomalies/`

Every `Handle` turn is checked, as it ends, for a set of mechanical anomalies — a slow LLM call, the
model retrying a tool with identical arguments, a call to a tool that doesn't exist, malformed tool
arguments, a tool execution error, or hitting the iteration cap/a timeout
(`miranda-llm/llmtrace/anomaly.Detect`, wired in via `internal/agent_loop/anomaly.go`'s
`reportAnomalies`, `orchestrator.SetAnomalyConfig` in `cmd/miranda/main.go`). Unlike medical-card, this
is unconditional — Miranda's `llm.log` is always on, so there's always a real tracer for a turn's
Recorder to tee onto (see `llmtrace.ContextTracer`). A flagged turn gets its own file under
`logs/anomalies/` (the whole conversation so far, re-read from `logs/llm.log`, falling back to just that
turn's own blocks if the conversation isn't found there — e.g. rotated out of the current file) plus
exactly one `WARN` line in the normal app log/journal — never a full trace dump there, that's what the
file is for. Detection is mechanical/deterministic — it does not judge whether an anomaly is a real bug
or a benign edge case. **Review is manual and on-demand, not automated**: periodically, or when
investigating a report, open a session and ask it to look through `logs/anomalies/` — each file is
already in `llm.log`'s own block format, so `go run ./cmd/miranda llm-trace` and medical-card's own
debugging loop (see that repo's `CLAUDE.md`) apply directly; the file's leading `#`-prefixed header lines
out anomaly kind(s) even before opening the trace itself. The `anomaly-review` Claude Code skill wraps
this exact workflow (fetch + analyze flagged turns from `logs/anomalies/`, local or on the production
server) — invoke it instead of repeating the steps above by hand.

Unlike `miranda.log`/`llm.log`, files under `logs/anomalies/` aren't size-rotated by lumberjack — one is
written per anomalous turn. A background sweep (`sweepAnomalies` in `cmd/miranda/main.go`, hourly —
`anomalySweepInterval`) deletes files older than `config.LoggingConfig.AnomalyMaxAgeDays` (default 30
days; 0 disables cleanup) via `Orchestrator.CleanOldAnomalies`, so a long-lived process doesn't grow that
directory unbounded even though review of it stays manual.

### Web UI API surface

- `GET /api/dialogs`, `GET /api/dialogs/{id}` — read-only, always scoped
  to the logged-in user; `user_id` query param is ignored, another user's
  conversation id 404s.
- `GET /api/memory`, `PUT /api/memory` — view/edit the logged-in user's
  full memory file, scoped the same way. The one path that can overwrite
  memory wholesale rather than append/replace-a-section.
