# ADR 001: Miranda delegates auth to miranda-auth behind four interfaces

> **Status:** accepted and executed. Plan B merged at `9d8fa5d`; Plan C cutover and Part 2 cleanup merged and deployed at `770c0d1` (2026-12-12). **Pending:** owner sign-off on the retention cleanup (Plan C, Task 18 Step 7).
> **Sources:** [Plan B](../plans/archive/2026-12-11-miranda-auth-interfaces-plan.md), [Plan C](../plans/archive/2026-12-11-miranda-auth-remote-client-plan.md) (execution records and the cutover/rollback runbook are authoritative), [extraction plan](../../miranda-auth/docs/plans/archive/2026-12-09-miranda-auth-extraction-plan.md) §3–§5.

## Context

Passwords, passkeys, login sessions and the keyring moved out of Miranda into miranda-auth (see miranda-auth ADR 001–003). Miranda needed the delegation to be a pure refactor first (observable behaviour unchanged), then a cutover with a tested rollback, without keeping a local fallback forever.

## Decision

- **Four interfaces in `internal/auth`** — `Authenticator`, `SessionValidator`, `PasskeyService`, `KeyProvider` — importing nothing from Miranda. Callers (`webui`, `httpapi.authorize`, `agent_loop` key injection) depend only on them.
- **One `*authclient.Client` implements all four**: one HTTP client and one introspection cache. Positive introspections cached `min(60 s, expires_at)`, keyed by the token's SHA-256, stored without the token; a generation counter keeps a racing introspection from re-caching after logout; `INVALID_SESSION` on any token-bearing call evicts the token. **No key cache** — `GET /v1/keys` on every tool call.
- **Explicit TLS trust**: only the PEM in `auth.ca_cert` (never system roots, never `InsecureSkipVerify`), optional `auth.cert_sha256` leaf pin, `https` only, no proxy.
- **Outage semantics (owner decision B):** a session check failing with anything but `ErrInvalidSession` answers **502, never 401 or a login redirect**, and keeps the cookie; a login during an outage shows "Сервис авторизации недоступен", never "wrong password"; an encrypted MCP tool call whose key lookup fails (anything but key-locked) fails explicitly and is never dispatched.
- **`users.Registry` keeps non-auth lookups** (HA, Telegram, display names); password auth is gone. Startup lists miranda-auth users and `Warn`s about mismatches — never fatal, so Miranda starts while auth is down.
- **Cutover and point of no return:** scripted re-copy of `keyring.db`/`webauthn.db` with a tested rollback (Plan C Task 12 runbook). After Part 2, `auth.mode` accepts only `remote`; `internal/{authlocal,session,keyring,webauthn}` and `cmd/hashpw` are deleted; rollback means redeploying the release tagged at cutover. `internal/oauth2` keeps copied `keyring.Wrap/Unwrap` helpers with its own server-held key.

## Consequences

- Characterization suites now run against the remote implementation; `make check` runs `test-integration`, building the real miranda-auth from `../miranda-auth` (fails, never skips, when the sibling is missing; override `MIRANDA_AUTH_SRC`).
- Key access for voice/Telegram/HA/scheduled jobs after cutover is preserved by miranda-auth's production `keys.lock_on_expiry: false` (owner decision A; miranda-auth ADR 002).
- No local fallback: an auth outage degrades login and encrypted tools, not the whole orchestrator.