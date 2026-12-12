> **ARCHIVED (2026-12-12).** Moved from `miranda-baby-terminal/docs/plans/`. Plan B executed (merged at `9d8fa5d`): Miranda behind the four auth interfaces. Decisions extracted to [ADR 001](../../adr/001-delegate-auth-to-miranda-auth.md). Execution records below remain authoritative; relative links in the body are historical.

# Miranda Behind Auth Interfaces Implementation Plan (Plan B)

> **Spec:** docs/plans/2026-12-09-miranda-auth-extraction-plan.md (§3 call sites, §4.2 contract, §4.4 client behaviour, §5 Phase 2, §5.2 relay shapes; this plan covers Phase 2)
> **PRD:** docs/prd/index.md
> **For agents:** Use team-dev (parallel) or sdd (sequential) to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking. Follow the `tdd` skill: red, green, refactor. Characterization tasks (1–4) are the exception: they pin today's behaviour, so they pass on first run; each has a mutation step that proves it can fail.

**Goal:** Put Miranda's login, session validation, passkey management and key lookup behind four interfaces shaped after the miranda-auth contract, with local implementations that keep today's observable behaviour exactly. A pure refactor that ships on its own; Plan C then adds the remote implementation.

**Architecture:**
- **`internal/auth`** (new, imports nothing from Miranda): `Authenticator`, `SessionValidator`, `PasskeyService`, `KeyProvider`; the contract's value types (`Session`, `User`, `Info`, `Ceremony`, `CredentialInfo`); one sentinel error per §4.2 error code plus `ErrUnavailable`; `auth.CookieName`.
- **`internal/authlocal`** (new): the local implementations over today's packages — `internal/session` (sessions), bcrypt hashes from `config.UserConfig` (passwords), `internal/keyring` (keys) and `internal/webauthn` (passkeys). It reproduces today's semantics, including where they differ from miranda-auth (edge table below).
- **Callers switched one at a time:** `internal/webui` (login, logout, session middleware, passkey endpoints, passkey UI and routes gated by `Info`, asked per request), `internal/httpapi.authorize`, `internal/agent_loop` key injection. `cmd/miranda/main.go` constructs the local implementations.
- **Outage behaviour is decided here** (owner decision B) and pinned with stubs: a session check that fails with anything but `ErrInvalidSession` answers `502` and never logs anyone out; a logout the backend couldn't complete keeps the cookie; a login during an outage says "Сервис авторизации недоступен", not "wrong password".
- **`users.Registry`** loses password auth: it keeps the HA, Telegram and display-name lookups; `password_hash` stays in `users.yaml` and is verified by `authlocal.Passwords`.
- **Characterization first:** Tasks 1–4 pin today's browser-observable behaviour over the real stack before anything moves. The switch tasks change only those tests' constructors, never an assertion.

**Tech Stack:** Go 1.25 (module `go 1.25.14`); existing dependencies only — `github.com/go-webauthn/webauthn` v0.17.4, `github.com/descope/virtualwebauthn` v1.0.5 (tests), `golang.org/x/crypto` (bcrypt), `modernc.org/sqlite`, `testify`. **No `go.mod`/`go.sum` change** in any task (`go mod tidy -diff` stays empty).

**Out of this plan:**
- `auth.mode`, any config change other than `web_ui.cookie_secure` (Task 15), the HTTPS client, the start-up `Users` check, the integration test against miranda-auth (Plan C, Phase 3).
- Removing `password_hash` from `users.yaml`, the cutover (Plan C, Phase 4).
- Deleting `internal/session`, `internal/keyring`, `internal/webauthn`, `internal/authlocal` or `session.CookieName` (Phase 5). No package moves out of Miranda.
- UI for codes that have no local counterpart (`RATE_LIMITED` text, `LAST_KEY_SLOT` message): Plan C, per §5.2.
- Key access for voice, Telegram, HA and scheduled jobs after cutover: decided outside this plan (decision A). Production miranda-auth runs with `keys.lock_on_expiry: false`, which keeps today's rule (edges E2, E3).

**Repository:** every path below is relative to `/Users/alexandersamusevich/localhost/home-assistant/miranda` (branch off `master`); every command runs from that root.

**Verified:** every task below was executed in a scratch clone of `master` at `9b9cef8` (2026-12-10), and the revised plan was replayed again on a fresh clone: each task's commit builds, `golangci-lint` v2.15 reports `0 issues.`, gofmt/goimports are clean and `go test ./... -race` passes. The code blocks are copied from those commits.

**Commit trailer:** every commit message ends with:
```
Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
```

---

## Contract (transposed from the extraction plan)

The extraction plan has no `[ ]` checklist, so this is the implicit contract (Phase 2 scope only):

- **B-1** [LOGIC] `internal/auth` defines `Authenticator` (password login, passkey login begin/finish, logout, `Info`, `Users`), `SessionValidator` (token → session), `PasskeyService` (register begin/finish, PRF probe begin/finish, list, delete) and `KeyProvider` (`Get(ctx, username) ([]byte, error)`). The package imports nothing from Miranda.
- **B-2** [LOGIC] The types follow §4.2: opaque session tokens and ceremony ids; `json.RawMessage` options and credentials; every session carries `User`, `ExpiresAt` and `KeyBearing`; `Info.WebAuthnEnabled`; `CredentialInfo` keeps the browser's JSON tags.
- **B-3** [LOGIC] Every §4.2 error code maps one-to-one to its own sentinel (`auth.FromCode`); `ErrUnavailable` covers transport failures; `RATE_LIMITED` carries a retry-after (`*auth.RateLimitedError`); `auth.Wrap` classifies an error without changing its message.
- **B-4** [LOGIC] `internal/authlocal` wraps `session.Store`, the configured bcrypt hashes, `keyring` and `webauthn` with today's semantics, including edges E1–E13 (E14 is the web UI's). It never returns an error that has no local counterpart (listed in its package doc).
- **B-5** [UI] Browser-observable behaviour is unchanged with the default config (`web_ui.cookie_secure: false`): cookie name and attributes, redirects, status codes, JSON shapes, error texts. Pinned by characterization tests written before the refactor that pass unchanged after it. The only deliberate differences are the outage answers (B-10, B-16), which the local implementation never triggers, and the body of a disabled passkey route (E14).
- **B-6** [LOGIC] Key lifecycle is unchanged: best-effort unlock on password and PRF login (a keyring failure never fails a login), logout of a live session locks the key, a logout without a cookie or with an unknown token locks nothing, the local `KeyProvider` returns a key iff it is unlocked.
- **B-7** [UI] `internal/webui` depends only on the auth interfaces: login handlers, session middleware, passkey endpoints. The passkey routes and UI follow `Info.WebAuthnEnabled`, asked per request: `webui.New` never calls the auth backend (an outage at start-up doesn't break the web UI), the eight `/api/webauthn/*` routes are always registered and answer `404 WEBAUTHN_DISABLED` while passkeys are off, and pages and routes that need `Info` answer `502` when it fails.
- **B-8** [API] `httpapi.authorize` (`/api/v1/input`, `/ws/logs`, `/ws/chat/{username}`, `/api/upload`, `/api/files/{file_id}`) validates cookies through `SessionValidator`; the bearer `auth_token` path is unchanged.
- **B-9** [LOGIC] `agent_loop` gets keys only through `KeyProvider`: a key is injected; `ErrKeyLocked` proceeds without a key as today; any other error fails the tool call with "error: сервис авторизации недоступен" and never dispatches it; only whitelisted servers ask for a key.
- **B-10** [API] A session check that fails with any error other than `ErrInvalidSession` (`ErrUnavailable`, `ErrInternal`, `ErrRateLimited`) answers `502`, never `401` or a login redirect, and never clears the cookie, in `webui` and `httpapi` (§4.4). In `httpapi` a cookie that couldn't be checked answers `502` on every guarded route (`/api/v1/input`, `/ws/logs`, `/ws/chat/{username}`, `/api/upload`, `/api/files/{file_id}`) even with a valid bearer token or an empty `auth_token`; requests without a cookie (HA, scripts) are unaffected. A logout the backend couldn't complete (any error but `ErrInvalidSession`) keeps the cookie and answers `502`. Unreachable with the local implementation; tested with stubs.
- **B-11** [LOGIC] A login for a user that Miranda's registry doesn't know is logged out again and refused (§5.2). Unreachable locally; tested with a stub.
- **B-12** [LOGIC] `users.Registry` has no password auth; `password_hash` stays in `users.yaml`, verified by `authlocal.Passwords`; `cmd/hashpw` uses `authlocal.HashPassword`.
- **B-13** [LOGIC] `cmd/miranda/main.go` constructs the local implementations; no `auth.mode` config, no remote client, no package moved out of Miranda.
- **B-14** [LOGIC] Passwords, session tokens and keys are never logged (`auth.Session.LogValue` redacts the token; tests check the captured log).
- **B-15** [LOGIC] `make check` is green after every task; no `go.mod`/`go.sum` change.
- **B-16** [UI] A login during an outage (`ErrUnavailable`) never shows the wrong-password message: the password form redirects to `/login?error=unavailable`, which the login template renders as "Сервис авторизации недоступен. Попробуйте позже." (ru; be and en translated); passkey `login/finish` answers `502` and `login.js` shows the same text for a `502`. Other login errors keep today's answers.
- **B-17** [LOGIC] `web_ui.cookie_secure` (default `false`, today's cookie byte for byte) adds `Secure` to the session cookie and to the cookie that clears it on logout. Production behind TLS sets it `true`.
- **B-18** [LOGIC] `Authenticator.Users` lists the users the backend knows; the local implementation returns the registry's users. Plan C uses it for §3's start-up `Warn`.
- **B-19** [LOGIC] The remote `Authenticator` and `SessionValidator` must be built from one client sharing one introspection cache, and `Logout` evicts the token from it. Plan B documents this requirement in `internal/auth`'s package doc and in `main.go`; Plan C implements it.

---

## Behaviour edges: today's local semantics vs miranda-auth

The local implementation keeps today's behaviour on every row; each row is pinned by the named test. After cutover (Plan C, Phase 4) the right-hand column applies.

| # | Today (kept by `authlocal`) | miranda-auth (§4.2/§4.3) | Pinned by |
|---|---|---|---|
| E1 | **Any** logout locks the user's key, even while another session of the same user is live. | Only the end of the user's **last** key-bearing session locks. | `TestChar_Logout_OfOneSessionLocksKeyForAll`, `TestLogout_LocksKeyEvenWithAnotherSessionLive` |
| E2 | Expiry never locks a key; logging out an already-expired session doesn't either. | With `keys.lock_on_expiry: true` (code default) a reaper locks on expiry. Production sets `false` (decision A): expiry never locks, as today. In both modes, logout locks only when it ends the user's last live key-bearing session (E1), the one remaining difference from today. | `TestChar_Logout_AfterExpiryLeavesKeyUnlocked`, `TestLogout_ExpiredSessionLeavesKeyUnlocked` |
| E3 | `KeyProvider.Get` returns the key whenever it is unlocked, with or without a live session. | With `keys.lock_on_expiry: true`, `GET /v1/keys` also requires a live key-bearing session. Production sets `false` (decision A): only an unlocked key is needed, as today. | `TestKeyProvider_ReturnsUnlockedKeyOrErrKeyLocked` |
| E4 | `Session.KeyBearing` = "the user's key is unlocked now". | Per-session flag fixed at login. | `TestValidate_LiveSession` |
| E5 | Passkey delete removes the credential first and its key slot best-effort after; never refuses. | Slot first; `409 LAST_KEY_SLOT` for the last slot. | `TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot`, `TestDeleteCredential_*` |
| E6 | An unknown, expired or reused login ceremony is `ErrInvalidAssertion` (all were `401` before). | `INVALID_CEREMONY` vs `INVALID_ASSERTION`. | `TestChar_PasskeyLogin_Failures`, `TestFinishPasskeyLogin_CeremonyFailureKeepsMessage` |
| E7 | An unknown credential in probe-begin is a plain error → `500`. | `404 UNKNOWN_CREDENTIAL`. | `TestChar_PasskeyProbe`, `TestBeginProbe` |
| E8 | No rate limit, no per-client origin list, no transport: never `ErrRateLimited`, `ErrOriginNotAllowed`, `ErrBadCredential`, `ErrUnavailable`. `Info` never fails. | All exist. | `authlocal` package doc |
| E9 | A live session for a user missing from the registry is accepted by `httpapi` (even with a registry configured) and rejected by `webui`. | Sessions only exist for configured users; §5.2 logs such logins out. | `TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted` (production-shaped validator, registry without the user), `TestChar_Session_Validation`, `TestValidate_UserMissingFromRegistryIsStillValid` |
| E10 | The session cookie has **no `Secure`** attribute by default. | §4.4 says Secure. | `web_ui.cookie_secure` (Task 15, default `false`) adds it; production behind TLS sets it `true`. Pinned by `TestChar_PasswordLogin_SetsSessionCookieAndRedirects` (exact default `Set-Cookie`) and `TestSessionCookie_SecureFollowsConfig` (both settings). |
| E11 | A password login for an unknown username returns without running bcrypt (a timing difference). | Unspecified. | `TestPasswords_Verify` |
| E12 | Test-only: a `webui` handler built without a keyring didn't register the probe routes. Production always passes a keyring. | n/a | Removed with `TestWebAuthnProbeRoutes_NotRegisteredWithoutKeyring` (Task 11); `authlocal` requires a keyring. |
| E13 | Login and logout are not atomic per user: a login unlocks the key, then creates the session; a logout runs Validate → Lock → Destroy; no lock spans the steps, so a logout can lock the key a concurrent login of the same user just unlocked. Kept from today. | One per-user lock spans unlock-and-create, destroy-and-lock and reap-and-lock (§4.3). | `authlocal` package doc (not testable deterministically) |
| E14 | With passkeys disabled the `/api/webauthn/*` routes didn't exist (mux `404 page not found`; a wrong method was also `404`). Now they are always registered and answer `404 WEBAUTHN_DISABLED`; a wrong method gets the mux's `405`. The browser never calls them while the UI is hidden. | `404 WEBAUTHN_DISABLED`. | `TestChar_PasskeysDisabled_HidesUIAndRoutes` (status unchanged), `TestPasskeyRoutes_FollowInfoPerRequest` |

---

## File Structure

| File | Action | Responsibility |
|------|--------|---------------|
| `cmd/miranda/llm_trace.go`, `internal/notify/service.go`, `internal/schedule/schedule.go`, `internal/mcp/mcp.go` (+ 4 files `make fmt` reformats) | Modify | Task 0: make master's `make check` green |
| `internal/webui/characterization_test.go`, `characterization_passkeys_test.go` | Create | Pin web UI auth behaviour over the real stack |
| `internal/httpapi/characterization_test.go` | Create | Pin `authorize()` cookie/bearer behaviour |
| `internal/agent_loop/characterization_keys_test.go` | Create | Pin "no client-side key cache" |
| `internal/auth/auth.go`, `errors.go`, `auth_test.go` | Create | Interfaces, contract types, sentinel errors |
| `internal/session/session.go`, `session_test.go` | Modify | `Store.Lookup` (expiry); `CookieName` aliases `auth.CookieName` |
| `internal/authlocal/authlocal.go` | Create | Package doc (edges), `WebAuthn`/`Keyring` subsets, `Deps` |
| `internal/authlocal/passwords.go`, `passwords_test.go` | Create | bcrypt verification moved out of `users.Registry`; `HashPassword` |
| `internal/authlocal/authenticator.go`, `authenticator_test.go`, `helpers_test.go` | Create | Local `Authenticator` |
| `internal/authlocal/sessions.go`, `keys.go`, `sessions_test.go`, `keys_test.go` | Create | Local `SessionValidator`, `KeyProvider` |
| `internal/authlocal/passkeys.go`, `passkeys_test.go` | Create | Local `PasskeyService` |
| `internal/webui/auth.go`, `webauthn.go` | Rewrite | Handlers over the auth interfaces; outage answers |
| `internal/webui/webui.go` | Modify | `New` takes the interfaces and never calls the backend; passkey routes always registered, gated per request |
| `internal/webui/view.go`, `templates/login.html`, `i18n/locales/{ru,be,en}.json`, `static/js/login.js`, `static/js/webauthn.js` | Modify | "Auth service unavailable" login message (Task 11) |
| `internal/webui/auth_seam_test.go` | Create | 502s, lazy `Info`, logout under outage, login under outage, orphan session, cookie Max-Age, options splice |
| `internal/webui/webui_test.go`, `webauthn_test.go`, `notifications_test.go` | Modify | Test helpers build the local auth stack |
| `internal/httpapi/server.go`, `upload.go` | Modify | `authorize` over `SessionValidator`; `writeAuthError` |
| `internal/httpapi/testhelpers_test.go`, `auth_seam_test.go` (new), `*_test.go` call sites | Modify/Create | `localSessions`; 502 tests |
| `internal/agent_loop/orchestrator.go`, `mcp_dispatch.go` | Modify | `SetKeyProvider`; key lookup outcomes |
| `internal/agent_loop/agent_loop_keyprovider_test.go` (new), `agent_loop_keyring_test.go` | Create/Modify | Outage fails the call; locked proceeds |
| `cmd/miranda/main.go` | Modify (T11–T13, T15) | Construct and wire the local implementations; the Plan C requirement comment |
| `internal/users/users.go`, `users_test.go`, `cmd/hashpw/main.go`, `internal/config/config.go`, `internal/keyring/crypto.go`, `internal/webui/view.go` | Modify | Task 14: registry without password auth |
| `internal/config/config.go`, `config_test.go`, `config/config.yaml.dist`, `internal/webui/{auth,webui}.go`, `internal/webui/cookie_secure_test.go` (new), `cmd/miranda/main.go` | Modify/Create | Task 15: `web_ui.cookie_secure` |
| `docs/adr/encryption.md`, `docs/adr/medical-card-session-injection.md`, `internal/{webauthn,keyring,notify}/CLAUDE.md`, `internal/httpapi/telegram.go` | Modify | Task 16: stale references |

**Dependencies (blockedBy):**
- Every task needs T0 (the `make check` gate is meaningless before it).
- T2 needs T1 (same package; T2 uses T1's `charStack` helpers).
- T3, T4, T5 and T7 need only T0.
- T6 needs T5 (`session.CookieName = auth.CookieName`).
- T8 needs T5, T6 (its tests call `Store.Lookup`) and T7.
- T9 and T10 need T8 (shared `helpers_test.go`, `Deps.logger`). They touch disjoint files and may run in parallel.
- T11 needs T2, T9 and T10. It changes `webui.New`'s signature, so it also updates `main.go`.
- T12 needs T3 and T11; T13 needs T4 and T12. **T11 → T12 → T13 → T15 is a chain:** all four edit `cmd/miranda/main.go` (T12 uses T11's `sessionValidator`).
- T14 needs T7 and T11 (it edits `webui_test.go` and `view.go` after T11). It touches no file of T12/T13, so it may run in parallel with them.
- T15 needs T11 (its tests use T11's `stubAuth`, `newStubHandler` and `postLoginForm`), T13 (`main.go` chain) and T14 (both edit `internal/config/config.go`).
- T16 needs all.

**Parallel-safe after T0:** {T1 → T2}, T3, T4, {T5 → T6}, T7. None edits `go.mod`/`go.sum`. Never run `go mod tidy` (it changes nothing here; `go mod tidy -diff` must stay empty).

**Test time:** `internal/webui` takes ~50 s under `-race` (each characterization password login runs Argon2id); everything else is fast.

---
### Task 0: Baseline — make `make check` green on master

**Files:**
- Modify: `cmd/miranda/llm_trace.go`, `internal/notify/service.go`, `internal/schedule/schedule.go`, `internal/mcp/mcp.go`
- Reformat (by `make fmt`): `internal/agent_loop/claude_code_engine_test.go`, `internal/agent_loop/tool_catalog.go`, `internal/history/history.go`, `internal/imageutil/resize.go`

**Dependencies:** none

**Why:** on `master` at `9b9cef8`, with golangci-lint v2.15 and Go 1.27, `make check` is not green: `make fmt` rewrites four unformatted files and lint reports six pre-existing findings (one errcheck, four revive doc-comment, one unused). Every later task's gate is `make check`, so this prep commit comes first. It changes no behaviour and stays its own commit inside this plan (owner decision C), so it can be reviewed apart from the auth work. If your toolchain reports a different set, fix exactly what it reports, the same way, and say so in the commit body.

- [ ] **Step 1: Refresh the tools with the current Go**

govulncheck built with an older Go fails on `golang.org/x/net` v0.56.0 ("file requires newer Go version"):

```bash
make tools
```

- [ ] **Step 2: Reproduce the baseline**

Run: `make check`
Expected: `make fmt` modifies exactly the four files listed under "Reformat"; lint stops with `6 issues` (`cmd/miranda/llm_trace.go:34` errcheck; `internal/notify/service.go:155,159,163` and `internal/schedule/schedule.go:54` revive; `internal/mcp/mcp.go:585` unused `serverForTool`).

- [ ] **Step 3: Fix the six findings**

~~~diff
diff --git a/cmd/miranda/llm_trace.go b/cmd/miranda/llm_trace.go
--- a/cmd/miranda/llm_trace.go
+++ b/cmd/miranda/llm_trace.go
@@ -31,7 +31,7 @@ func runLLMTrace(cfg config.LoggingConfig, args []string) error {
 	if err != nil {
 		return fmt.Errorf("open trace log %s: %w", *file, err)
 	}
-	defer f.Close()
+	defer func() { _ = f.Close() }()
 
 	blocks, err := analyze.ParseAll(f)
 	if err != nil {
diff --git a/internal/mcp/mcp.go b/internal/mcp/mcp.go
--- a/internal/mcp/mcp.go
+++ b/internal/mcp/mcp.go
@@ -31,7 +31,7 @@ var ErrDisconnected = errors.New("mcp: server disconnected")
 
 // prefixedToolName builds the tool name Manager.Tools advertises for a
 // given server/tool pair — the single source of truth for that
-// "<serverName>_<toolName>" convention, used by Tools/Call/serverForTool
+// "<serverName>_<toolName>" convention, used by Tools/Call/serverAndTool
 // below so the format can't drift between where it's built and where it's
 // parsed back apart.
 func prefixedToolName(serverName, toolName string) string {
@@ -530,7 +530,7 @@ func (m *Manager) InjectedArgs(prefixedName string) map[string]string {
 // session-id injection, see docs/medical-card-session-injection.md) that
 // must know the bare tool name, not just its owning server, without
 // duplicating the "<server>_<tool>" convention prefixedToolName already owns
-// as its single source of truth. ServerForTool and serverForTool below both
+// as its single source of truth. ServerForTool below also
 // delegate to the same serverAndTool so there is exactly one place that
 // walks order looking for a prefix match.
 func (m *Manager) ServerAndTool(prefixedName string) (server, tool string, ok bool) {
@@ -582,11 +582,6 @@ func serverAndTool(order []string, prefixedName string) (server, tool string, ok
 	return "", "", false
 }
 
-func serverForTool(order []string, prefixedName string) (string, bool) {
-	server, _, ok := serverAndTool(order, prefixedName)
-	return server, ok
-}
-
 // checkHealth proactively verifies name's currently-connected client is
 // still alive by issuing a lightweight ListTools call, evicting it on
 // ErrDisconnected exactly like Manager.Tools/Call do. Without this,
diff --git a/internal/notify/service.go b/internal/notify/service.go
--- a/internal/notify/service.go
+++ b/internal/notify/service.go
@@ -152,14 +152,17 @@ func normalizeVAPIDSubject(subject string) string {
 // out *Store directly) so a future concern (e.g. rate-limiting reads)
 // has one place to land without touching every caller.
 
+// ListForUser returns userID's newest notifications, at most limit.
 func (s *Service) ListForUser(ctx context.Context, userID string, limit int) ([]Notification, error) {
 	return s.store.ListForUser(ctx, userID, limit)
 }
 
+// UnreadCount returns how many of userID's notifications are unread.
 func (s *Service) UnreadCount(ctx context.Context, userID string) (int, error) {
 	return s.store.UnreadCount(ctx, userID)
 }
 
+// MarkAllRead marks every one of userID's notifications read.
 func (s *Service) MarkAllRead(ctx context.Context, userID string) error {
 	return s.store.MarkAllRead(ctx, userID)
 }
diff --git a/internal/schedule/schedule.go b/internal/schedule/schedule.go
--- a/internal/schedule/schedule.go
+++ b/internal/schedule/schedule.go
@@ -50,6 +50,7 @@ const (
 // never misread as a reminder.
 type Kind string
 
+// The two kinds of scheduled entry; see Kind.
 const (
 	KindTask     Kind = "task"
 	KindReminder Kind = "reminder"
~~~

- [ ] **Step 4: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 5: Commit**

```bash
git add cmd/miranda/llm_trace.go internal/notify/service.go internal/schedule/schedule.go internal/mcp/mcp.go internal/agent_loop/claude_code_engine_test.go internal/agent_loop/tool_catalog.go internal/history/history.go internal/imageutil/resize.go
git commit -m "Make make check green: gofmt, doc comments, unused helper" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 1: Characterization — web UI login, logout and sessions

**Files:**
- Create: `internal/webui/characterization_test.go`

**Dependencies:** Task 0

These tests run the **real** stack (bcrypt registry, `session.Store`, `keyring.Service` on SQLite, `webauthn.Service`) through `webui.New` and pin what a browser sees. `newCharStack` is the only function later tasks may change (Task 11 rewires it); no assertion may change. The cookie name is spelled out (`"miranda_session"`), not taken from a constant, because renaming it logs every user out.

- [ ] **Step 1: Write the tests**

`internal/webui/characterization_test.go`:

```go
package webui

// Characterization tests for the web UI's auth behaviour, run over the real
// stack: session.Store, users.Registry with bcrypt, keyring.Service on
// SQLite and webauthn.Service driven by virtualwebauthn. They pin what a
// browser observes today: cookie name and attributes, redirects, status
// codes, JSON shapes, and the key's lock state.
//
// Plan B (docs/plans/2026-12-11-miranda-auth-interfaces-plan.md in the
// baby-terminal repo) rewires newCharStack only. Every assertion below must
// keep passing unchanged; that is what makes the refactor provably
// behaviour-preserving.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/keyring"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

const (
	charRPID     = "miranda.example.com"
	charOrigin   = "https://" + charRPID
	charPassword = "555"
	// charCookie is spelled out, not taken from a constant: renaming the
	// cookie logs every user out, so it is part of the pinned behaviour.
	charCookie = "miranda_session"
)

// sessionSetCookie is the exact Set-Cookie line a login writes with a 1h
// session TTL: a 43-character base64url token (32 random bytes), no Secure
// attribute, SameSite=Lax.
var sessionSetCookie = regexp.MustCompile(`^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`)

// charStack is the real auth stack behind one Handler.
type charStack struct {
	handler  http.Handler
	sessions *session.Store
	keyring  *keyring.Service
	krStore  *keyring.Store
	webauthn *webauthn.Service
	waStore  *webauthn.Store
}

// newCharStack builds a Handler over the real stack with one user, "alex"
// (password charPassword, language "en"). passkeys=false is
// webauthn.enabled: false.
func newCharStack(t *testing.T, ttl time.Duration, passkeys bool) *charStack {
	t.Helper()
	dir := t.TempDir()
	cfgs := []config.UserConfig{
		{Username: "alex", PasswordHash: mustHash(t, charPassword), FullName: "Alex", Language: "en"},
	}
	registry, err := users.NewRegistry(cfgs)
	require.NoError(t, err)
	sessions := session.NewStore(ttl)

	krStore, err := keyring.Open(filepath.Join(dir, "keyring.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = krStore.Close() })
	kr := keyring.NewService(krStore, keyring.NewCache())

	waStore, err := webauthn.Open(filepath.Join(dir, "webauthn.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = waStore.Close() })
	wa, err := webauthn.NewService(charRPID, "Miranda Test", []string{charOrigin}, waStore, webauthn.NewCeremonyStore(time.Minute), registry)
	require.NoError(t, err)

	var waForHandler WebAuthnService // a true nil interface when disabled
	if passkeys {
		waForHandler = wa
	}
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, waForHandler, nil, kr, registry, sessions, "ru", "", testLogger())
	require.NoError(t, err)
	return &charStack{handler: h, sessions: sessions, keyring: kr, krStore: krStore, webauthn: wa, waStore: waStore}
}

func (s *charStack) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

// passwordLogin submits the login form the way login.html does.
func (s *charStack) passwordLogin(username, password string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return s.serve(req)
}

// withSession adds the session cookie the browser would send.
func withSession(req *http.Request, token string) *http.Request {
	req.AddCookie(&http.Cookie{Name: charCookie, Value: token})
	return req
}

func (s *charStack) keyUnlocked(username string) bool {
	key, ok := s.keyring.Get(username)
	clear(key)
	return ok
}

// setCookie returns the Set-Cookie line for name, or "" if none was written.
func setCookie(rec *httptest.ResponseRecorder, name string) string {
	for _, line := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(line, name+"=") {
			return line
		}
	}
	return ""
}

func sessionToken(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == charCookie {
			return c.Value
		}
	}
	t.Fatal("no session cookie set")
	return ""
}

func TestChar_PasswordLogin_SetsSessionCookieAndRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	rec := s.passwordLogin("alex", charPassword)

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
	require.Regexp(t, sessionSetCookie, setCookie(rec, charCookie))
	require.Equal(t, "miranda_lang=en; Path=/; Max-Age=31536000; SameSite=Lax", setCookie(rec, "miranda_lang"),
		"the first login adopts the account's language")

	username, ok := s.sessions.Validate(sessionToken(t, rec))
	require.True(t, ok)
	require.Equal(t, "alex", username)
}

func TestChar_PasswordLogin_UnlocksKey(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	require.False(t, s.keyUnlocked("alex"))

	s.passwordLogin("alex", charPassword)

	require.True(t, s.keyUnlocked("alex"), "a password login bootstraps or unwraps the master key")
}

func TestChar_PasswordLogin_FailuresRedirectWithError(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	for _, tc := range []struct{ username, password string }{
		{"alex", "wrong"},
		{"nobody", charPassword},
		{"", ""},
	} {
		rec := s.passwordLogin(tc.username, tc.password)
		require.Equal(t, http.StatusSeeOther, rec.Code)
		require.Equal(t, "/login?error=1", rec.Header().Get("Location"))
		require.Empty(t, setCookie(rec, charCookie))
	}
	require.False(t, s.keyUnlocked("alex"))
}

func TestChar_LoginPage_RedirectsWhenAlreadyLoggedIn(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	rec := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/login", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
}

func TestChar_Session_Validation(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	alex, err := s.sessions.Create("alex")
	require.NoError(t, err)
	ghost, err := s.sessions.Create("ghost") // a session for a user the registry doesn't know
	require.NoError(t, err)

	require.Equal(t, http.StatusNoContent, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), alex)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodGet, "/api/session", nil)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), "bogus")).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), ghost)).Code)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), ghost))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
}

func TestChar_Session_ExpiredCookieIsRejected(t *testing.T) {
	s := newCharStack(t, -time.Second, true) // every session is born expired
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), token)).Code)
}

func TestChar_Logout_LocksKeyClearsCookieAndRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"))

	rec := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
	_, ok := s.sessions.Validate(token)
	require.False(t, ok)
	require.False(t, s.keyUnlocked("alex"))
}

func TestChar_Logout_WithoutCookieStillRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	rec := s.serve(httptest.NewRequest(http.MethodPost, "/logout", nil))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
}

// A logout that names no live session locks nothing: neither a request
// without the cookie nor one with a token the store doesn't know touches
// the key of the user who is logged in elsewhere.
func TestChar_Logout_WithoutLiveSessionLeavesKeyUnlocked(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"))

	none := s.serve(httptest.NewRequest(http.MethodPost, "/logout", nil))
	require.Equal(t, http.StatusSeeOther, none.Code)
	require.True(t, s.keyUnlocked("alex"), "no cookie: nothing is locked")

	bogus := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), "bogus"))
	require.Equal(t, http.StatusSeeOther, bogus.Code)
	require.Equal(t, "/login", bogus.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(bogus, charCookie))
	require.True(t, s.keyUnlocked("alex"), "an unknown token: nothing is locked")

	_, ok := s.sessions.Validate(token)
	require.True(t, ok, "the live session is untouched")
}

// Edge E1 (differs from miranda-auth's lock-on-last-session rule): today any
// logout locks the user's key, even while another session of the same user
// is still live.
func TestChar_Logout_OfOneSessionLocksKeyForAll(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	first := sessionToken(t, s.passwordLogin("alex", charPassword))
	second := sessionToken(t, s.passwordLogin("alex", charPassword))

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), first))

	_, ok := s.sessions.Validate(second)
	require.True(t, ok, "the other session survives")
	require.False(t, s.keyUnlocked("alex"), "but the key is locked anyway")
}

// Edge E2 (differs from miranda-auth): logging out an already-expired
// session does not lock the key, and expiry alone never locks it.
func TestChar_Logout_AfterExpiryLeavesKeyUnlocked(t *testing.T) {
	s := newCharStack(t, -time.Second, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"), "the unlock happens before the (already expired) session is created")

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.True(t, s.keyUnlocked("alex"))
}

func TestChar_PasskeysDisabled_HidesUIAndRoutes(t *testing.T) {
	s := newCharStack(t, time.Hour, false)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
	require.Equal(t, http.StatusOK, login.Code)
	require.NotContains(t, login.Body.String(), `id="password-divider"`)

	index := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +false *;`, index.Body.String())

	for _, path := range []string{
		"/api/webauthn/login/begin", "/api/webauthn/login/finish",
		"/api/webauthn/register/begin", "/api/webauthn/register/finish",
		"/api/webauthn/register/probe-begin", "/api/webauthn/register/probe-finish",
	} {
		require.Equal(t, http.StatusNotFound, s.serve(withSession(httptest.NewRequest(http.MethodPost, path, nil), token)).Code, path)
	}
	require.Equal(t, http.StatusNotFound, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token)).Code)
}

func TestChar_PasskeysEnabled_ShowsUI(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
	require.Contains(t, login.Body.String(), `id="password-divider"`)

	index := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +true *;`, index.Body.String())
}
```

- [ ] **Step 2: Run them against today's code**

Run: `go test ./internal/webui/ -run TestChar -race -count=1`
Expected: PASS (they describe today's behaviour).

- [ ] **Step 3: Prove they can fail (mutation check, then revert)**

In `internal/webui/auth.go`'s `issueSessionCookie`, change `SameSite: http.SameSiteLaxMode` to `http.SameSiteStrictMode`; in `handleLogout`, replace `h.keyring.Lock(username)` with `_ = username`. Run the same command.
Expected: FAIL in `TestChar_PasswordLogin_SetsSessionCookieAndRedirects` (Set-Cookie no longer matches), `TestChar_Logout_LocksKeyClearsCookieAndRedirects` and `TestChar_Logout_OfOneSessionLocksKeyForAll` (key still unlocked). Revert both edits: `git checkout internal/webui/auth.go`.

Then, separately, make every logout lock alex's key, live session or not: insert `h.keyring.Lock("alex")` as the first statement of `handleLogout`. Run the same command.
Expected: FAIL in `TestChar_Logout_WithoutLiveSessionLeavesKeyUnlocked` and `TestChar_Logout_AfterExpiryLeavesKeyUnlocked`. Revert: `git checkout internal/webui/auth.go`.

- [ ] **Step 4: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/webui/characterization_test.go
git commit -m "Pin web UI login, logout and session behaviour" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 2: Characterization — passkey endpoints

**Files:**
- Create: `internal/webui/characterization_passkeys_test.go`

**Dependencies:** Task 1 (uses `charStack`, `withSession`, `setCookie`, `sessionToken`, `sessionSetCookie`)

Real ceremonies through the HTTP endpoints, driven by `virtualwebauthn` (already a test dependency of `internal/webauthn`). `virtualwebauthn` doesn't produce PRF output itself, but PRF results are client-extension output, which the authenticator doesn't sign: `withPRF` adds `clientExtensionResults.prf.results.first` to an assertion exactly as a PRF-capable browser reports it (the technique miranda-auth's `TestProbeFinish_AddsPasskeySlot` uses). `TestChar_PasskeyLogin_WithPRFUnlocksKey` therefore pins the PRF path end to end through the web UI: probe-finish adds the passkey's key slot, logout locks the key, and a passkey login reporting the same PRF output unlocks it. The fake-based tests in `webauthn_test.go` keep pinning the failure branches.

- [ ] **Step 1: Write the tests**

`internal/webui/characterization_passkeys_test.go`:

```go
package webui

// Passkey characterization tests: real webauthn.Service ceremonies driven
// by virtualwebauthn through the HTTP endpoints, pinning the browser-facing
// JSON shapes and status codes. virtualwebauthn doesn't produce PRF output
// itself, but PRF results are unsigned client-extension output, so withPRF
// adds them to an assertion the way a PRF-capable browser reports them;
// that pins the probe's key slot and the PRF unlock on passkey login end to
// end.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	virtualwebauthn "github.com/descope/virtualwebauthn"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/keyring"
)

var charRP = virtualwebauthn.RelyingParty{ID: charRPID, Name: "Miranda Test", Origin: charOrigin}

// withSibling adds one top-level field to a browser credential JSON, the
// way webauthn.js sends ceremonyId, nickname and credentialId.
func withSibling(t *testing.T, credentialJSON, key, value string) []byte {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(credentialJSON), &m))
	m[key] = value
	out, err := json.Marshal(m)
	require.NoError(t, err)
	return out
}

// withPRF adds a PRF "first" result to an assertion's client-extension
// output, base64url-encoded as webauthn.js's credentialToJSON sends it.
func withPRF(t *testing.T, assertionJSON string, prf []byte) string {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(assertionJSON), &m))
	m["clientExtensionResults"] = map[string]any{
		"prf": map[string]any{"results": map[string]string{"first": base64.RawURLEncoding.EncodeToString(prf)}},
	}
	out, err := json.Marshal(m)
	require.NoError(t, err)
	return string(out)
}

func jsonKeys(t *testing.T, body []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &m))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *charStack) post(path, token string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if token != "" {
		withSession(req, token)
	}
	return s.serve(req)
}

// charPasskey is one passkey registered through the HTTP endpoints.
type charPasskey struct {
	authenticator virtualwebauthn.Authenticator
	credential    virtualwebauthn.Credential
	finish        *httptest.ResponseRecorder
}

// registerPasskey runs register/begin and register/finish for alex's session.
func (s *charStack) registerPasskey(t *testing.T, token string) *charPasskey {
	t.Helper()
	begin := s.post("/api/webauthn/register/begin", token, nil)
	require.Equal(t, http.StatusOK, begin.Code, begin.Body.String())
	opts, err := virtualwebauthn.ParseAttestationOptions(begin.Body.String())
	require.NoError(t, err)

	handle, ok, err := s.waStore.UserHandle(t.Context(), charRPID, "alex")
	require.NoError(t, err)
	require.True(t, ok)
	authenticator := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{UserHandle: handle})
	credential := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	attestation := virtualwebauthn.CreateAttestationResponse(charRP, authenticator, credential, *opts)

	finish := s.post("/api/webauthn/register/finish", token, withSibling(t, attestation, "nickname", "Phone"))
	authenticator.AddCredential(credential)
	return &charPasskey{authenticator: authenticator, credential: credential, finish: finish}
}

// assertion answers options (a begin response body) with pk.
func (pk *charPasskey) assertion(t *testing.T, options string) string {
	t.Helper()
	opts, err := virtualwebauthn.ParseAssertionOptions(options)
	require.NoError(t, err)
	pk.credential.Counter++
	return virtualwebauthn.CreateAssertionResponse(charRP, pk.authenticator, pk.credential, *opts)
}

func (pk *charPasskey) id() string {
	return base64.RawURLEncoding.EncodeToString(pk.credential.ID)
}

func TestChar_PasskeyRegister_ShapesAndList(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	empty := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
	require.Equal(t, http.StatusOK, empty.Code)
	require.Equal(t, "null\n", empty.Body.String(), "no passkeys is a JSON null, not []")

	begin := s.post("/api/webauthn/register/begin", token, nil)
	require.Equal(t, http.StatusOK, begin.Code)
	require.Equal(t, "application/json", begin.Header().Get("Content-Type"))
	require.Equal(t, []string{"publicKey"}, jsonKeys(t, begin.Body.Bytes()), "creation options at the top level")
	require.True(t, strings.HasSuffix(begin.Body.String(), "}\n"))

	pk := s.registerPasskey(t, token)
	require.Equal(t, http.StatusOK, pk.finish.Code, pk.finish.Body.String())
	require.Equal(t, `{"id":"`+pk.id()+`","nickname":"Phone","transports":"","created_at":""}`+"\n", pk.finish.Body.String(),
		"finish echoes only id and nickname; the other fields are empty until the list reads them back")

	list := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
	require.Equal(t, http.StatusOK, list.Code)
	var items []map[string]any
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &items), "a bare JSON array")
	require.Len(t, items, 1)
	require.Equal(t, pk.id(), items[0]["id"])
}

func TestChar_PasskeyRegister_FinishFailureIs400(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	rec := s.post("/api/webauthn/register/finish", token, []byte(`{"nickname":"x"}`)) // no begin: no ceremony

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.True(t, strings.HasPrefix(rec.Body.String(), "registration failed: "), rec.Body.String())
}

func TestChar_PasskeyEndpoints_RequireSession(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	for _, path := range []string{
		"/api/webauthn/register/begin", "/api/webauthn/register/finish",
		"/api/webauthn/register/probe-begin", "/api/webauthn/register/probe-finish",
	} {
		require.Equal(t, http.StatusUnauthorized, s.post(path, "", nil).Code, path)
	}
	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/AQID", nil)).Code)
}

func TestChar_PasskeyLogin_BeginShapeAndFinishIssuesCookie(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)
	pk := s.registerPasskey(t, token)
	require.Equal(t, http.StatusOK, pk.finish.Code)

	begin := s.post("/api/webauthn/login/begin", "", nil)
	require.Equal(t, http.StatusOK, begin.Code)
	require.Equal(t, "application/json", begin.Header().Get("Content-Type"))
	require.Equal(t, []string{"ceremonyId", "publicKey"}, jsonKeys(t, begin.Body.Bytes()), "assertion options flattened beside ceremonyId")
	require.True(t, strings.HasPrefix(begin.Body.String(), `{"ceremonyId":"`), "ceremonyId comes first")
	require.True(t, strings.HasSuffix(begin.Body.String(), "}\n"))
	var b struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &b))

	finish := s.post("/api/webauthn/login/finish", "", withSibling(t, pk.assertion(t, begin.Body.String()), "ceremonyId", b.CeremonyID))

	require.Equal(t, http.StatusOK, finish.Code, finish.Body.String())
	require.Equal(t, "{\"redirect\":\"/\"}\n", finish.Body.String())
	require.Regexp(t, sessionSetCookie, setCookie(finish, charCookie))
	require.Equal(t, "miranda_lang=en; Path=/; Max-Age=31536000; SameSite=Lax", setCookie(finish, "miranda_lang"))
	username, ok := s.sessions.Validate(sessionToken(t, finish))
	require.True(t, ok)
	require.Equal(t, "alex", username)
	require.False(t, s.keyUnlocked("alex"), "a passkey login without PRF output unlocks nothing")
}

func TestChar_PasskeyLogin_Failures(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)
	pk := s.registerPasskey(t, token)

	missing := s.post("/api/webauthn/login/finish", "", []byte(`{"id":"x"}`))
	require.Equal(t, http.StatusBadRequest, missing.Code)
	require.Equal(t, "missing ceremonyId\n", missing.Body.String())

	unknown := s.post("/api/webauthn/login/finish", "", []byte(`{"ceremonyId":"nope"}`))
	require.Equal(t, http.StatusUnauthorized, unknown.Code)
	require.True(t, strings.HasPrefix(unknown.Body.String(), "login failed: "), unknown.Body.String())

	begin := s.post("/api/webauthn/login/begin", "", nil)
	var b struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &b))
	body := withSibling(t, pk.assertion(t, begin.Body.String()), "ceremonyId", b.CeremonyID)
	require.Equal(t, http.StatusOK, s.post("/api/webauthn/login/finish", "", body).Code)
	require.Equal(t, http.StatusUnauthorized, s.post("/api/webauthn/login/finish", "", body).Code, "a ceremony is single-use")
}

func TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword)) // unlocks the key: a password slot exists
	pk := s.registerPasskey(t, token)
	ctx := t.Context()
	require.NoError(t, s.keyring.AddPasskeySlot(ctx, "alex", pk.credential.ID, bytes.Repeat([]byte{7}, 32)))
	slots, err := s.krStore.CountSlots(ctx, "alex")
	require.NoError(t, err)
	require.Equal(t, 2, slots)

	bad := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/!!", nil), token))
	require.Equal(t, http.StatusBadRequest, bad.Code)

	rec := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), nil), token))

	require.Equal(t, http.StatusNoContent, rec.Code)
	list := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
	require.Equal(t, "null\n", list.Body.String())
	_, found, err := s.krStore.GetSlot(ctx, "alex", keyring.SlotTypeWebAuthn, pk.id())
	require.NoError(t, err)
	require.False(t, found, "the passkey's key slot goes with it")
	slots, err = s.krStore.CountSlots(ctx, "alex")
	require.NoError(t, err)
	require.Equal(t, 1, slots, "the password slot stays")

	again := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), nil), token))
	require.Equal(t, http.StatusNoContent, again.Code, "deleting a missing credential is still 204")
}

func TestChar_PasskeyProbe(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)
	pk := s.registerPasskey(t, token)
	probeReq := []byte(`{"credentialId":"` + pk.id() + `"}`)

	missing := s.post("/api/webauthn/register/probe-begin", token, []byte(`{}`))
	require.Equal(t, http.StatusBadRequest, missing.Code)
	require.Equal(t, "missing credentialId\n", missing.Body.String())

	unknown := s.post("/api/webauthn/register/probe-begin", token, []byte(`{"credentialId":"AQID"}`))
	require.Equal(t, http.StatusInternalServerError, unknown.Code)

	begin := s.post("/api/webauthn/register/probe-begin", token, probeReq)
	require.Equal(t, http.StatusOK, begin.Code, begin.Body.String())
	require.Equal(t, []string{"publicKey"}, jsonKeys(t, begin.Body.Bytes()))

	finish := s.post("/api/webauthn/register/probe-finish", token, withSibling(t, pk.assertion(t, begin.Body.String()), "credentialId", pk.id()))
	require.Equal(t, http.StatusUnprocessableEntity, finish.Code, "virtualwebauthn returns no PRF output")
	require.Equal(t, "authenticator did not return a prf result\n", finish.Body.String())

	replay := s.post("/api/webauthn/register/probe-finish", token, withSibling(t, pk.assertion(t, begin.Body.String()), "credentialId", pk.id()))
	require.Equal(t, http.StatusBadRequest, replay.Code, "the probe ceremony is single-use")
	require.True(t, strings.HasPrefix(replay.Body.String(), "key probe failed: "), replay.Body.String())
}

// The PRF path end to end: the probe wraps the unlocked key under the
// passkey's PRF output (a new slot), and a later passkey login that reports
// the same PRF output unlocks the key again after a logout locked it.
func TestChar_PasskeyLogin_WithPRFUnlocksKey(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword)) // unlocks the key
	pk := s.registerPasskey(t, token)
	require.Equal(t, http.StatusOK, pk.finish.Code)
	prf := bytes.Repeat([]byte{9}, 32)

	probeBegin := s.post("/api/webauthn/register/probe-begin", token, []byte(`{"credentialId":"`+pk.id()+`"}`))
	require.Equal(t, http.StatusOK, probeBegin.Code, probeBegin.Body.String())
	probeFinish := s.post("/api/webauthn/register/probe-finish", token,
		withSibling(t, withPRF(t, pk.assertion(t, probeBegin.Body.String()), prf), "credentialId", pk.id()))
	require.Equal(t, http.StatusNoContent, probeFinish.Code, probeFinish.Body.String())
	_, found, err := s.krStore.GetSlot(t.Context(), "alex", keyring.SlotTypeWebAuthn, pk.id())
	require.NoError(t, err)
	require.True(t, found, "the probe adds the passkey's key slot")

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))
	require.False(t, s.keyUnlocked("alex"))

	begin := s.post("/api/webauthn/login/begin", "", nil)
	require.Equal(t, http.StatusOK, begin.Code)
	var b struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &b))
	finish := s.post("/api/webauthn/login/finish", "",
		withSibling(t, withPRF(t, pk.assertion(t, begin.Body.String()), prf), "ceremonyId", b.CeremonyID))

	require.Equal(t, http.StatusOK, finish.Code, finish.Body.String())
	require.Regexp(t, sessionSetCookie, setCookie(finish, charCookie))
	require.True(t, s.keyUnlocked("alex"), "a passkey login with the slot's PRF output unlocks the key")
}
```

- [ ] **Step 2: Run them against today's code**

Run: `go test ./internal/webui/ -run TestChar_Passkey -race -count=1`
Expected: PASS.

- [ ] **Step 3: Prove they can fail (mutation check, then revert)**

In `internal/webui/webauthn.go`, change `webauthnLoginBeginResponse`'s tag `json:"ceremonyId"` to `json:"ceremony_id"`, and in `handleWebAuthnDeleteCredential` delete the `h.keyring.RemoveSlotForCredential` block. Run the same command.
Expected: FAIL in `TestChar_PasskeyLogin_BeginShapeAndFinishIssuesCookie`, `TestChar_PasskeyLogin_Failures` and `TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot`. Revert: `git checkout internal/webui/webauthn.go`.

Then, separately, drop the PRF output on passkey login: in `handleWebAuthnLoginFinish` change `h.keyring.UnlockWithPRF(r.Context(), username, credentialID, prfOutput)` to `…, prfOutput[:0])`. Run the same command.
Expected: FAIL in `TestChar_PasskeyLogin_WithPRFUnlocksKey` only (`a passkey login with the slot's PRF output unlocks the key`). Revert: `git checkout internal/webui/webauthn.go`.

- [ ] **Step 4: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/webui/characterization_passkeys_test.go
git commit -m "Pin passkey endpoint shapes and status codes" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 3: Characterization — `httpapi.authorize`

**Files:**
- Create: `internal/httpapi/characterization_test.go`

**Dependencies:** Task 0

Existing tests already cover a valid cookie's identity, an invalid cookie (`401`), cross-user `/ws/chat` (`403`) and bearer-only `/ws/chat` (`403`). These add expiry, the bearer fallback, the registry-free cookie path (edge E9) and `/ws/logs`. The E9 test configures a registry, as production does, that doesn't know the session's user, so it fails if `authorize` ever starts checking the registry.

- [ ] **Step 1: Write the tests**

`internal/httpapi/characterization_test.go`:

```go
package httpapi

// Characterization tests for authorize(): how a session cookie and the
// bearer token combine on POST /api/v1/input and GET /ws/logs. Plan B
// switches authorize() to auth.SessionValidator; these assertions must keep
// passing unchanged.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda-llm/llmtest"
	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
)

// postInput sends one /api/v1/input request with an optional session
// cookie (spelled out: the name is part of the pinned behaviour) and an
// optional bearer token, and returns the status code.
func postInput(t *testing.T, url, cookie, bearer string, in agentloop.InputRequest) int {
	t.Helper()
	body, err := json.Marshal(in)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, url+"/api/v1/input", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "miranda_session", Value: cookie})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestChar_Authorize_ExpiredCookieFallsBackToBearer(t *testing.T) {
	o, historyStore, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	sessions := session.NewStore(-time.Second) // born expired
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessions)
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, token, "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}))

	convos, err := historyStore.RecentConversations(t.Context(), "bob", 10)
	require.NoError(t, err)
	require.Len(t, convos, 1, "the bearer path keeps the client-supplied identity")
	anna, err := historyStore.RecentConversations(t.Context(), "anna", 10)
	require.NoError(t, err)
	require.Empty(t, anna, "an expired cookie confers no identity")
}

func TestChar_Authorize_ExpiredCookieWithoutBearerIsUnauthorized(t *testing.T) {
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
	sessions := session.NewStore(-time.Second)
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessions)
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, token, "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}

// The HTTP API trusts a live session's username as is; unlike the web UI's
// middleware it never checks the user against the registry, even with a
// registry configured (as in production) that doesn't know the user.
func TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted(t *testing.T) {
	o, historyStore, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "anna", PasswordHash: "x"}})
	require.NoError(t, err)
	_, known := registry.Get("ghost")
	require.False(t, known)
	sessions := session.NewStore(time.Hour)
	token, err := sessions.Create("ghost")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, sessions)
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, token, "", agentloop.InputRequest{Source: "cli", UserID: "someone-else", Text: "hi"}))

	convos, err := historyStore.RecentConversations(t.Context(), "ghost", 10)
	require.NoError(t, err)
	require.Len(t, convos, 1)
}

func TestChar_WSLogs_SessionCookieAuthorizes(t *testing.T) {
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
	sessions := session.NewStore(time.Hour)
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessions)
	ts := httptest.NewServer(server)
	defer ts.Close()

	unauth, err := http.Get(ts.URL + "/ws/logs")
	require.NoError(t, err)
	defer unauth.Body.Close()
	require.Equal(t, http.StatusUnauthorized, unauth.StatusCode)

	header := http.Header{}
	header.Set("Cookie", "miranda_session="+token)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/logs"
	conn, _, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: header}) //nolint:bodyclose // closed below
	require.NoError(t, err)
	_ = conn.CloseNow()
}
```

- [ ] **Step 2: Run them against today's code**

Run: `go test ./internal/httpapi/ -run TestChar -race -count=1`
Expected: PASS.

- [ ] **Step 3: Prove they can fail (mutation check, then revert)**

In `internal/httpapi/server.go`'s `authorize`, delete the `if s.bearerAuthorized(r) { return "", true }` block. Run the same command.
Expected: FAIL in `TestChar_Authorize_ExpiredCookieFallsBackToBearer`. Revert: `git checkout internal/httpapi/server.go`.

Then, separately, make `authorize` reject sessions for users the registry doesn't know: inside `if username, valid := s.sessions.Validate(cookie.Value); valid {`, before `return username, true`, insert
```go
if s.users != nil {
	if _, known := s.users.Get(username); !known {
		return "", false
	}
}
```
Run: `go test ./internal/httpapi/ -race -count=1`
Expected: FAIL in `TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted` only. Revert: `git checkout internal/httpapi/server.go`.

- [ ] **Step 4: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/httpapi/characterization_test.go
git commit -m "Pin how authorize combines the session cookie and bearer token" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 4: Characterization — keys are read at call time

**Files:**
- Create: `internal/agent_loop/characterization_keys_test.go`

**Dependencies:** Task 0

`agent_loop_keyring_test.go` already pins injection, the server-configured arg name, the non-whitelisted strip, the locked case and that history never sees the key. This adds the property §4.4 makes explicit for Plan C: there is no client-side key cache, so a key locked between two turns is never injected again.

- [ ] **Step 1: Write the test**

`internal/agent_loop/characterization_keys_test.go`:

```go
package agentloop

// Characterization test for key injection: Miranda keeps no key cache of its
// own, so a key locked between two turns is never injected again. Plan B
// moves injection behind auth.KeyProvider; this must keep passing (the
// extraction plan's §4.4 forbids a client-side key cache).

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

func TestChar_KeyIsReadAtCallTime(t *testing.T) {
	diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"one"}`}},
		llmtest.Response{Text: "Done."},
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-2", Name: "diary_add_entry", Arguments: `{"text":"two"}`}},
		llmtest.Response{Text: "Done again."},
	)
	o, _, _ := newTestOrchestrator(t, provider, diary)
	svc := newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901"))
	o.SetKeyring(svc)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "first"})
	require.NoError(t, err)
	svc.Lock("alex")
	_, err = o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "second"})
	require.NoError(t, err)

	require.Len(t, diary.Calls, 2)
	require.Contains(t, diary.Calls[0].ArgumentsJSON, `"encryption_key"`)
	require.NotContains(t, diary.Calls[1].ArgumentsJSON, `"encryption_key"`, "a locked key is never injected, even mid-conversation")
}
```

- [ ] **Step 2: Run it against today's code**

Run: `go test ./internal/agent_loop/ -run TestChar -race -count=1`
Expected: PASS.

- [ ] **Step 3: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 4: Commit**

```bash
git add internal/agent_loop/characterization_keys_test.go
git commit -m "Pin that encryption keys are read at tool-call time" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 5: `internal/auth` — interfaces, types and errors

**Files:**
- Create: `internal/auth/auth.go`, `internal/auth/errors.go`
- Test: `internal/auth/auth_test.go`

**Dependencies:** Task 0

Design notes:
- **Shapes from §4.2.** `Session{Token, User, ExpiresAt, KeyBearing}` is both the login response and a positive introspection; `Ceremony{ID, Options}` is `{challenge_id, public_key_options}`; passkey calls take the session token, as the contract's `{session_token, …}` bodies do. Credential ids are `[]byte` (the web UI already decodes the browser's base64url and answers `400` on garbage); Plan C re-encodes them.
- **Raw payloads.** Options and credentials are `json.RawMessage`. `webui` passes the browser's body through unchanged, Miranda's sibling fields (`ceremonyId`, `nickname`, `credentialId`) included (owner decision C): the local implementation hands it to `internal/webauthn` as today, and Plan C's relay strips the fields per §5.2. The package doc records this.
- **`Users`.** `Authenticator.Users` is `GET /v1/users`; Plan C's start-up check compares it with `users.yaml` and logs a `Warn` (§3). Plan B adds the method and the local implementation only.
- **Plan C requirement.** The package doc states that the remote `Authenticator` and `SessionValidator` are built from one client sharing one introspection cache, and that `Logout` evicts the token from it; otherwise a logged-out cookie keeps validating from the cache. `main.go` repeats it where the implementations are built (Task 11).
- **Error semantics for callers.** `SessionValidator.Validate`: `ErrInvalidSession` means "no session"; any other error means the state is unknown, so callers answer `502` and never log out (owner decision B). `Logout`: any error means the session may still be live, so the caller keeps the cookie. `Info` may fail like any call; callers ask it when they need it.
- **Errors.** One sentinel per §4.2 code, `FromCode` for Plan C, `ErrUnavailable` for transport failures. `auth.Wrap(kind, err)` classifies without changing `Error()`, so texts the browser shows today ("registration failed: …", "login failed: …", "key probe failed: …") stay byte-identical.
- **Secrets.** `Session.LogValue` drops the token from structured logs.

- [ ] **Step 1: Write the failing tests**

`internal/auth/auth_test.go`:

```go
package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// contractCodes is every error code of the extraction plan's §4.2 list.
var contractCodes = []string{
	"UNAUTHORIZED_CLIENT", "FORBIDDEN", "BAD_REQUEST", "INVALID_CREDENTIALS",
	"RATE_LIMITED", "INVALID_SESSION", "KEY_LOCKED", "WEBAUTHN_DISABLED",
	"BAD_CREDENTIAL", "ORIGIN_NOT_ALLOWED", "INVALID_CEREMONY",
	"INVALID_ASSERTION", "REGISTRATION_FAILED", "UNKNOWN_CREDENTIAL",
	"PROBE_FAILED", "NO_PRF", "SLOT_FAILED", "LAST_KEY_SLOT", "NOT_FOUND",
	"INTERNAL",
}

func TestFromCode_EveryContractCodeHasItsOwnSentinel(t *testing.T) {
	seen := map[error]string{}
	for _, code := range contractCodes {
		err := FromCode(code)
		require.NotNil(t, err, code)
		require.NotErrorIs(t, err, ErrUnavailable, code)
		if other, dup := seen[err]; dup {
			t.Fatalf("%s and %s map to the same error", code, other)
		}
		seen[err] = code
	}
	require.Len(t, codeErrors, len(contractCodes), "no codes beyond the contract's")
}

func TestFromCode_UnknownCodeIsNil(t *testing.T) {
	require.NoError(t, FromCode("NO_SUCH_CODE"))
	require.NoError(t, FromCode(""))
}

func TestRateLimitedError_MatchesSentinelAndCarriesDelay(t *testing.T) {
	var err error = &RateLimitedError{RetryAfter: 90 * time.Second}

	require.ErrorIs(t, err, ErrRateLimited)
	var rl *RateLimitedError
	require.ErrorAs(t, err, &rl)
	require.Equal(t, 90*time.Second, rl.RetryAfter)
	require.Contains(t, err.Error(), "1m30s")
}

func TestWrap_KeepsTheUnderlyingMessage(t *testing.T) {
	inner := errors.New("webauthn: finish registration: boom")
	err := Wrap(ErrRegistrationFailed, inner)

	require.Equal(t, "webauthn: finish registration: boom", err.Error())
	require.ErrorIs(t, err, ErrRegistrationFailed)
	require.ErrorIs(t, err, inner)
	require.NotErrorIs(t, err, ErrProbeFailed)
}

func TestWrap_UnderlyingErrorsRemainReachableWithAs(t *testing.T) {
	err := Wrap(ErrInternal, &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist})

	var pathErr *fs.PathError
	require.ErrorAs(t, err, &pathErr)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestWrap_NilUnderlyingUsesKindMessage(t *testing.T) {
	err := Wrap(ErrNoPRF, nil)
	require.Equal(t, ErrNoPRF.Error(), err.Error())
	require.ErrorIs(t, err, ErrNoPRF)
}

func TestSession_LogValueOmitsToken(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	s := Session{Token: "secret-token-value", User: User{Username: "alex"}, KeyBearing: true}

	logger.Info("login", "session", s)

	require.NotContains(t, buf.String(), "secret-token-value")
	require.Contains(t, buf.String(), `"username":"alex"`)
}

func TestCredentialInfo_JSONShapeIsTheBrowsers(t *testing.T) {
	out, err := json.Marshal(CredentialInfo{ID: "AQID", Nickname: "Phone", CreatedAt: "2026-01-01"})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"AQID","nickname":"Phone","transports":"","created_at":"2026-01-01"}`, string(out))
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/auth/`
Expected: FAIL — the package has no non-test files (`undefined: FromCode`, …).

- [ ] **Step 3: Implement**

`internal/auth/auth.go`:

```go
// Package auth is the seam between Miranda and whatever verifies its users:
// password and passkey login, session validation, passkey management and
// per-user encryption keys. internal/webui, internal/httpapi and
// internal/agent_loop depend only on the interfaces here, never on
// internal/session, internal/keyring or internal/webauthn.
//
// The interfaces are shaped after the miranda-auth HTTP contract (extraction
// plan §4.2): opaque session tokens and ceremony ids, raw JSON for WebAuthn
// options and credentials, key_bearing and expires_at on every session, and
// one sentinel error per contract error code (see errors.go). Two
// implementations exist or will:
//   - internal/authlocal (today): in-process, wrapping Miranda's own
//     packages with exactly the behaviour Miranda had before this seam;
//   - internal/authclient (Plan C): miranda-auth over HTTPS.
//
// Requirement on the remote implementation (Plan C): its Authenticator and
// SessionValidator are built from one client sharing one introspection
// cache, and Authenticator.Logout evicts the token from that cache. Two
// clients, or two caches, would let a logged-out cookie keep validating
// from the stale cache until the entry expired.
//
// Callers pass the browser's WebAuthn JSON through unchanged, Miranda's
// sibling fields (ceremonyId, nickname, credentialId) included. The local
// implementation hands it to internal/webauthn as before; the remote one
// (Plan C's relay) strips those fields before sending the credential.
//
// This package imports nothing from Miranda, so both can depend on it.
package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// CookieName is the name of Miranda's own session cookie, set by
// internal/webui on login and read by internal/webui and internal/httpapi.
// It is Miranda's, not part of the miranda-auth contract (each app names its
// own cookie). Renaming it logs every user out.
const CookieName = "miranda_session"

// User is the identity a session belongs to (contract: user).
type User struct {
	Username string
	FullName string // may be empty
}

// Session is a live login session (contract: the login response and a
// positive introspection).
type Session struct {
	// Token is the opaque session token, the value of Miranda's session
	// cookie. A secret: never log it (LogValue redacts it).
	Token     string
	User      User
	ExpiresAt time.Time
	// KeyBearing reports whether the user's encryption key was unlocked
	// for this session. See the implementation for what it means exactly.
	KeyBearing bool
}

// LogValue keeps the token out of logs when a Session is logged whole.
func (s Session) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("username", s.User.Username),
		slog.Time("expires_at", s.ExpiresAt),
		slog.Bool("key_bearing", s.KeyBearing),
	)
}

// Info describes the auth backend's capabilities (contract: GET /v1/info).
type Info struct {
	// WebAuthnEnabled is false when passkeys are switched off; the web UI
	// then hides the passkey button and section, and its /api/webauthn/*
	// routes answer 404 WEBAUTHN_DISABLED. The web UI asks for Info when
	// it needs it, never once at start-up, so an auth outage at Miranda's
	// start doesn't break the web UI.
	WebAuthnEnabled bool
}

// Ceremony is a started discoverable passkey login (contract:
// {challenge_id, public_key_options}).
type Ceremony struct {
	// ID is the opaque ceremony id the browser echoes back on finish.
	ID string
	// Options is the WebAuthn credential request options JSON object,
	// shaped as navigator.credentials.get() takes it ({"publicKey": ...}).
	Options json.RawMessage
}

// CredentialInfo is a display-safe view of one registered passkey. The JSON
// tags are the shape the browser receives today; do not change them.
type CredentialInfo struct {
	ID         string `json:"id"` // base64url, no padding
	Nickname   string `json:"nickname"`
	Transports string `json:"transports"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at,omitempty"`
}

// Authenticator logs users in and out.
//
// Every method may return ErrUnavailable when the backend can't be reached.
type Authenticator interface {
	// Info reports the backend's capabilities.
	Info(ctx context.Context) (Info, error)

	// Users lists the users the backend knows (contract: GET /v1/users).
	// Miranda's start-up check compares it with users.yaml and logs a
	// Warn for any Miranda user the backend doesn't know (extraction plan
	// §3); a failure there is a Warn too, never fatal.
	Users(ctx context.Context) ([]User, error)

	// LoginPassword verifies a password and starts a session. Errors:
	// ErrInvalidCredentials (also for an unknown user), ErrRateLimited
	// (a *RateLimitedError carrying the retry delay), ErrInternal.
	LoginPassword(ctx context.Context, username, password string) (Session, error)

	// BeginPasskeyLogin starts a discoverable (usernameless) passkey login.
	// Errors: ErrWebAuthnDisabled.
	BeginPasskeyLogin(ctx context.Context) (Ceremony, error)

	// FinishPasskeyLogin verifies the browser's assertion for ceremonyID
	// and starts a session. credential is the browser's PublicKeyCredential
	// JSON, PRF extension results included; it may still carry Miranda's
	// own sibling field (ceremonyId), which implementations must ignore or
	// strip. Errors: ErrInvalidCeremony, ErrInvalidAssertion,
	// ErrBadCredential, ErrOriginNotAllowed, ErrWebAuthnDisabled,
	// ErrInternal.
	FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (Session, error)

	// Logout ends the session. Idempotent: an unknown or expired token is
	// not an error. Any error means the session may still be live, so the
	// caller keeps the session cookie.
	Logout(ctx context.Context, token string) error
}

// SessionValidator resolves a session token to its live session.
type SessionValidator interface {
	// Validate returns the session for token. ErrInvalidSession means an
	// unknown, expired or logged-out token: the caller treats the request
	// as having no session. Any other error (ErrUnavailable when the
	// backend can't be reached, ErrInternal, ErrRateLimited) means the
	// session's state is unknown: the caller answers 502, never 401 or a
	// login redirect, and never falls back to another credential, so an
	// outage logs nobody out.
	Validate(ctx context.Context, token string) (Session, error)
}

// PasskeyService manages the passkeys of the user a session token belongs
// to. Every method returns ErrInvalidSession for a dead token,
// ErrWebAuthnDisabled when passkeys are off and ErrUnavailable when the
// backend can't be reached. Credential payloads may still carry Miranda's
// own sibling fields (nickname, credentialId); implementations must ignore
// or strip them.
type PasskeyService interface {
	// BeginRegistration returns the credential creation options JSON
	// object ({"publicKey": ...}).
	BeginRegistration(ctx context.Context, token string) (json.RawMessage, error)

	// FinishRegistration verifies and stores a new passkey. Errors:
	// ErrRegistrationFailed, ErrBadCredential, ErrOriginNotAllowed.
	FinishRegistration(ctx context.Context, token string, credential json.RawMessage, nickname string) (CredentialInfo, error)

	// BeginProbe starts the follow-up assertion that captures a
	// just-registered passkey's PRF output. Returns credential request
	// options ({"publicKey": ...}). Errors: ErrUnknownCredential.
	BeginProbe(ctx context.Context, token string, credentialID []byte) (json.RawMessage, error)

	// FinishProbe verifies the probe assertion and wraps the user's key
	// under its PRF output. Errors: ErrProbeFailed, ErrNoPRF, ErrSlotFailed.
	FinishProbe(ctx context.Context, token string, credential json.RawMessage) error

	// ListCredentials returns the user's own passkeys. A user with none
	// gets a nil slice.
	ListCredentials(ctx context.Context, token string) ([]CredentialInfo, error)

	// DeleteCredential removes one of the user's passkeys and its key
	// slot. Owned, foreign and missing ids alike succeed. Errors:
	// ErrLastKeySlot when the passkey holds the user's only key slot.
	DeleteCredential(ctx context.Context, token string, credentialID []byte) error
}

// KeyProvider returns a user's unlocked encryption key for injection into
// a tool call. There is deliberately no cache in front of it: every tool
// call asks again.
type KeyProvider interface {
	// Get returns username's master key: an independent copy the caller
	// may clear. Errors: ErrKeyLocked when the key isn't unlocked (the
	// tool call then proceeds without a key, as before); any other error,
	// ErrUnavailable included, means the outcome is unknown and the tool
	// call must fail instead of running without the key.
	Get(ctx context.Context, username string) ([]byte, error)
}
```

`internal/auth/errors.go`:

```go
package auth

import (
	"errors"
	"fmt"
	"time"
)

// One sentinel per miranda-auth error code (extraction plan §4.2), plus
// ErrUnavailable for transport failures, which have no code. Callers test
// them with errors.Is. An implementation that has no counterpart for a code
// (the local one has no rate limit, for example) simply never returns it.
var (
	ErrUnauthorizedClient = errors.New("auth: client not authorized")                  // UNAUTHORIZED_CLIENT
	ErrForbidden          = errors.New("auth: forbidden for this client")              // FORBIDDEN
	ErrBadRequest         = errors.New("auth: bad request")                            // BAD_REQUEST
	ErrInvalidCredentials = errors.New("auth: invalid username or password")           // INVALID_CREDENTIALS
	ErrRateLimited        = errors.New("auth: too many failed attempts")               // RATE_LIMITED
	ErrInvalidSession     = errors.New("auth: invalid session")                        // INVALID_SESSION
	ErrKeyLocked          = errors.New("auth: key locked")                             // KEY_LOCKED
	ErrWebAuthnDisabled   = errors.New("auth: passkeys disabled")                      // WEBAUTHN_DISABLED
	ErrBadCredential      = errors.New("auth: malformed credential")                   // BAD_CREDENTIAL
	ErrOriginNotAllowed   = errors.New("auth: origin not allowed")                     // ORIGIN_NOT_ALLOWED
	ErrInvalidCeremony    = errors.New("auth: unknown or expired ceremony")            // INVALID_CEREMONY
	ErrInvalidAssertion   = errors.New("auth: passkey assertion failed")               // INVALID_ASSERTION
	ErrRegistrationFailed = errors.New("auth: passkey registration failed")            // REGISTRATION_FAILED
	ErrUnknownCredential  = errors.New("auth: unknown credential")                     // UNKNOWN_CREDENTIAL
	ErrProbeFailed        = errors.New("auth: key probe failed")                       // PROBE_FAILED
	ErrNoPRF              = errors.New("auth: authenticator returned no prf result")   // NO_PRF
	ErrSlotFailed         = errors.New("auth: key slot failed")                        // SLOT_FAILED
	ErrLastKeySlot        = errors.New("auth: passkey holds the user's last key slot") // LAST_KEY_SLOT
	ErrNotFound           = errors.New("auth: not found")                              // NOT_FOUND
	ErrInternal           = errors.New("auth: internal error")                         // INTERNAL

	// ErrUnavailable means the auth backend could not be reached or
	// answered with something unusable. It has no contract code.
	ErrUnavailable = errors.New("auth: service unavailable")
)

// codeErrors maps every contract error code to its sentinel.
var codeErrors = map[string]error{
	"UNAUTHORIZED_CLIENT": ErrUnauthorizedClient,
	"FORBIDDEN":           ErrForbidden,
	"BAD_REQUEST":         ErrBadRequest,
	"INVALID_CREDENTIALS": ErrInvalidCredentials,
	"RATE_LIMITED":        ErrRateLimited,
	"INVALID_SESSION":     ErrInvalidSession,
	"KEY_LOCKED":          ErrKeyLocked,
	"WEBAUTHN_DISABLED":   ErrWebAuthnDisabled,
	"BAD_CREDENTIAL":      ErrBadCredential,
	"ORIGIN_NOT_ALLOWED":  ErrOriginNotAllowed,
	"INVALID_CEREMONY":    ErrInvalidCeremony,
	"INVALID_ASSERTION":   ErrInvalidAssertion,
	"REGISTRATION_FAILED": ErrRegistrationFailed,
	"UNKNOWN_CREDENTIAL":  ErrUnknownCredential,
	"PROBE_FAILED":        ErrProbeFailed,
	"NO_PRF":              ErrNoPRF,
	"SLOT_FAILED":         ErrSlotFailed,
	"LAST_KEY_SLOT":       ErrLastKeySlot,
	"NOT_FOUND":           ErrNotFound,
	"INTERNAL":            ErrInternal,
}

// FromCode returns the sentinel for a miranda-auth error code, or nil for
// a code this package doesn't know. A remote client maps the error body's
// code through it.
func FromCode(code string) error {
	return codeErrors[code]
}

// RateLimitedError is a RATE_LIMITED login failure carrying how long the
// user must wait. errors.Is(err, ErrRateLimited) matches it.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("%s, retry after %s", ErrRateLimited, e.RetryAfter)
}

// Is makes errors.Is(err, ErrRateLimited) true.
func (e *RateLimitedError) Is(target error) bool {
	return target == ErrRateLimited
}

// Error classifies an underlying error as one of the sentinels without
// changing its message: Error() is the underlying error's text, so the
// messages the web UI shows today stay byte-identical.
type Error struct {
	Kind error // one of the sentinels above
	Err  error // the underlying error; may be nil
}

// Wrap classifies err as kind. Wrap(kind, nil) is kind's own message.
func Wrap(kind, err error) error {
	return &Error{Kind: kind, Err: err}
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Kind.Error()
	}
	return e.Err.Error()
}

// Is matches the kind.
func (e *Error) Is(target error) bool {
	return target == e.Kind
}

// Unwrap returns the underlying error, so errors.Is/As also see it.
func (e *Error) Unwrap() error {
	return e.Err
}
```

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/auth/ -race -count=1`
Expected: PASS.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/auth
git commit -m "Add internal/auth: login, session, passkey and key interfaces" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 6: `session.Store.Lookup` and the cookie-name alias

**Files:**
- Modify: `internal/session/session.go`
- Test: `internal/session/session_test.go`

**Dependencies:** Task 5

`SessionValidator` reports `expires_at`, which `Store.Validate` doesn't expose. `Lookup` is `Validate` plus the expiry; `Validate` now delegates to it (same eviction rule). `session.CookieName` becomes an alias of `auth.CookieName` so the existing tests that spell it keep compiling; production code switches to `auth.CookieName` in Tasks 11–12. Phase 5 deletes the alias with the package.

- [ ] **Step 1: Write the failing tests** (append to `internal/session/session_test.go`; the hunk below)

~~~diff
diff --git a/internal/session/session_test.go b/internal/session/session_test.go
--- a/internal/session/session_test.go
+++ b/internal/session/session_test.go
@@ -59,3 +59,36 @@ func TestCreate_TokensAreUnique(t *testing.T) {
 	require.NoError(t, err)
 	require.NotEqual(t, t1, t2)
 }
+
+func TestLookup_ReturnsUsernameAndExpiry(t *testing.T) {
+	s := NewStore(time.Hour)
+	before := time.Now()
+	token, err := s.Create("alex")
+	require.NoError(t, err)
+	after := time.Now()
+
+	username, expiresAt, ok := s.Lookup(token)
+	require.True(t, ok)
+	require.Equal(t, "alex", username)
+	require.False(t, expiresAt.Before(before.Add(time.Hour)))
+	require.False(t, expiresAt.After(after.Add(time.Hour)))
+}
+
+func TestLookup_UnknownEmptyAndExpiredFail(t *testing.T) {
+	s := NewStore(time.Hour)
+	_, _, ok := s.Lookup("")
+	require.False(t, ok)
+	_, _, ok = s.Lookup("does-not-exist")
+	require.False(t, ok)
+
+	expired := NewStore(-time.Second)
+	token, err := expired.Create("alex")
+	require.NoError(t, err)
+	_, expiresAt, ok := expired.Lookup(token)
+	require.False(t, ok)
+	require.True(t, expiresAt.IsZero())
+}
+
+func TestCookieName_IsTheAuthPackagesName(t *testing.T) {
+	require.Equal(t, "miranda_session", CookieName)
+}
~~~

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/session/`
Expected: FAIL — `s.Lookup undefined`.

- [ ] **Step 3: Implement**

~~~diff
diff --git a/internal/session/session.go b/internal/session/session.go
--- a/internal/session/session.go
+++ b/internal/session/session.go
@@ -14,15 +14,16 @@ import (
 	"fmt"
 	"sync"
 	"time"
+
+	"github.com/archer-developer/miranda/internal/auth"
 )
 
 const tokenBytes = 32
 
-// CookieName is the cookie both internal/webui (which sets it on login) and
-// internal/httpapi (which reads it to authenticate browser-originated
-// POST /api/v1/input and /ws/logs requests) use, so there's one name to
-// keep in sync rather than two packages agreeing on a string by convention.
-const CookieName = "miranda_session"
+// CookieName is an alias of auth.CookieName, kept so existing tests that
+// spell session.CookieName still compile. Production code uses
+// auth.CookieName.
+const CookieName = auth.CookieName
 
 // Store maps session tokens to the username that created them, expiring
 // them after TTL.
@@ -65,22 +66,29 @@ func (s *Store) Create(username string) (string, error) {
 // Validate returns the username associated with token, if it exists and
 // hasn't expired. An expired session is evicted on lookup.
 func (s *Store) Validate(token string) (string, bool) {
+	username, _, ok := s.Lookup(token)
+	return username, ok
+}
+
+// Lookup is Validate plus the session's expiry time, for callers that
+// report it (internal/authlocal's SessionValidator).
+func (s *Store) Lookup(token string) (username string, expiresAt time.Time, ok bool) {
 	if token == "" {
-		return "", false
+		return "", time.Time{}, false
 	}
 
 	s.mu.Lock()
 	defer s.mu.Unlock()
 
-	e, ok := s.sessions[token]
-	if !ok {
-		return "", false
+	e, found := s.sessions[token]
+	if !found {
+		return "", time.Time{}, false
 	}
 	if time.Now().After(e.expiresAt) {
 		delete(s.sessions, token)
-		return "", false
+		return "", time.Time{}, false
 	}
-	return e.username, true
+	return e.username, e.expiresAt, true
 }
 
 // Destroy invalidates token (logout).
~~~

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/session/ -race -count=1`
Expected: PASS, including the six existing tests.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/session
git commit -m "Add session.Store.Lookup; alias CookieName to auth.CookieName" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 7: `internal/authlocal` — package, dependencies and passwords

**Files:**
- Create: `internal/authlocal/authlocal.go`, `internal/authlocal/passwords.go`
- Test: `internal/authlocal/passwords_test.go`

**Dependencies:** Task 0

`authlocal.WebAuthn` and `authlocal.Keyring` are today's `webui.WebAuthnService` and `webui.KeyringService` (plus `Keyring.Get`), moved here because only the local implementation needs them; Task 11 deletes the `webui` copies. `Passwords` is `users.Registry.Authenticate`'s bcrypt check, moved out of the registry (B-12): same rules, including the early return for an unknown user (edge E11). `users.HashPassword` stays until Task 14 removes it; `authlocal.HashPassword` is its replacement.

The package doc lists every edge, including the races kept from today (edge E13): login is unlock → create and logout is Validate → Lock → Destroy, with no lock spanning the steps. `testPassword` is long and distinctive, so the later "the password is never logged" checks can't be fooled by a timestamp or duration that happens to contain it; the tests hash at `bcrypt.MinCost`, which keeps `-race` fast.

- [ ] **Step 1: Write the failing tests**

`internal/authlocal/passwords_test.go`:

```go
package authlocal

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/archer-developer/miranda/internal/config"
)

// testPassword is alex's password in every authlocal test. It is long and
// distinctive so that a check that the log doesn't contain it can't be
// fooled by a timestamp, a duration or a port that happens to contain it.
const testPassword = "Zq7-correct-horse-battery"

// mustHash hashes at bcrypt.MinCost: tests check verification, not cost,
// and DefaultCost is slow under -race.
func mustHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return string(hash)
}

// Moved from users.TestAuthenticate_CorrectAndIncorrectPassword.
func TestPasswords_Verify(t *testing.T) {
	p := NewPasswords([]config.UserConfig{
		{Username: "alex", PasswordHash: mustHash(t, testPassword)},
		{Username: "nohash"},
	})

	require.True(t, p.Verify("alex", testPassword))
	require.False(t, p.Verify("alex", "wrong"))
	require.False(t, p.Verify("alex", ""))
	require.False(t, p.Verify("nobody", testPassword))
	require.False(t, p.Verify("nohash", ""))
}

func TestHashPassword_ProducesVerifiableDefaultCostHashes(t *testing.T) {
	a, err := HashPassword(testPassword)
	require.NoError(t, err)
	b, err := HashPassword(testPassword)
	require.NoError(t, err)
	require.NotEqual(t, a, b, "bcrypt salts every hash")
	require.Regexp(t, `^\$2a\$10\$`, a)
	require.True(t, NewPasswords([]config.UserConfig{{Username: "alex", PasswordHash: a}}).Verify("alex", testPassword))
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/authlocal/`
Expected: FAIL — no non-test files (`undefined: NewPasswords`).

- [ ] **Step 3: Implement**

`internal/authlocal/authlocal.go`:

```go
// Package authlocal implements internal/auth's interfaces in-process, over
// Miranda's own packages: internal/session (sessions), the bcrypt hashes
// from config (passwords), internal/keyring (keys) and internal/webauthn
// (passkeys). It reproduces exactly the behaviour Miranda had before the
// auth seam existed, including where that differs from miranda-auth:
//
//   - Any logout locks the user's key, even while another session of the
//     same user is live (miranda-auth: only the last key-bearing session).
//   - Session expiry never locks a key, and logging out an already-expired
//     session doesn't either (miranda-auth: the reaper locks on expiry).
//   - KeyProvider.Get returns a key whenever it is unlocked, with or
//     without a live session (miranda-auth: requires a live key-bearing
//     session).
//   - Session.KeyBearing means "the user's key is unlocked right now",
//     not "this session unlocked it".
//   - Passkey deletion removes the credential first and its key slot
//     best-effort afterwards, and never refuses with ErrLastKeySlot.
//   - There is no rate limit, no origin allow-list beyond the WebAuthn
//     relying party's own origins, and no transport. The local
//     implementation never returns ErrRateLimited, ErrOriginNotAllowed,
//     ErrBadCredential, ErrInvalidCeremony (an unknown ceremony is
//     ErrInvalidAssertion, as it was a 401 before), ErrUnknownCredential,
//     ErrLastKeySlot, ErrForbidden, ErrUnauthorizedClient, ErrBadRequest,
//     ErrNotFound, ErrKeyLocked from anything but KeyProvider, or
//     ErrUnavailable.
//   - Login and logout are not atomic per user, exactly as before: a
//     password or PRF login unlocks the key and then creates the session,
//     and a logout validates the token, locks the key and then destroys the
//     session, with no lock spanning the steps. A logout racing another
//     login of the same user can therefore lock the key that login just
//     unlocked, and a concurrent Validate→Lock→Destroy can interleave with
//     an unlock→Create. miranda-auth closes both with a per-user lock
//     (extraction plan §4.3); this package keeps today's races.
//
// Plan C replaces this package with an HTTPS client of miranda-auth; Phase
// 5 deletes it.
package authlocal

import (
	"context"
	"log/slog"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

// WebAuthn is the subset of *webauthn.Service this package uses. A nil
// WebAuthn means passkeys are disabled (webauthn.enabled: false).
type WebAuthn interface {
	BeginRegistration(ctx context.Context, username, ceremonyKey string) (*protocol.CredentialCreation, error)
	FinishRegistration(ctx context.Context, username, ceremonyKey, nickname string, body []byte) (webauthn.CredentialInfo, error)
	BeginDiscoverableLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error)
	FinishDiscoverableLogin(ctx context.Context, ceremonyID string, body []byte) (username string, credentialID, prfOutput []byte, err error)
	ListCredentials(ctx context.Context, username string) ([]webauthn.CredentialInfo, error)
	DeleteCredential(ctx context.Context, username string, credentialID []byte) error
	BeginKeyProbe(ctx context.Context, username, ceremonyKey string, credentialID []byte) (*protocol.CredentialAssertion, error)
	FinishKeyProbe(ctx context.Context, username, ceremonyKey string, body []byte) (credentialID, prfOutput []byte, err error)
}

// Keyring is the subset of *keyring.Service this package uses. It is
// required: cmd/miranda always has a keyring (it has no config toggle).
type Keyring interface {
	UnlockWithPassword(ctx context.Context, username, password string) error
	UnlockWithPRF(ctx context.Context, username string, credentialID, prfOutput []byte) error
	AddPasskeySlot(ctx context.Context, username string, credentialID, prfOutput []byte) error
	RemoveSlotForCredential(ctx context.Context, username string, credentialID []byte) error
	Lock(username string)
	Get(username string) ([]byte, bool)
}

// Deps are the packages the local implementation wraps.
type Deps struct {
	Users     *users.Registry
	Passwords Passwords
	Sessions  *session.Store
	Keyring   Keyring  // required
	WebAuthn  WebAuthn // nil: passkeys disabled
	Logger    *slog.Logger
}
```

`internal/authlocal/passwords.go`:

```go
package authlocal

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/archer-developer/miranda/internal/config"
)

// Passwords maps a username to its bcrypt hash from config.yaml's
// users[].password_hash. Password verification lives here, not in
// users.Registry: the registry only resolves identities.
type Passwords map[string]string

// NewPasswords collects the configured hashes. Users without a hash can't
// log in with a password.
func NewPasswords(cfgs []config.UserConfig) Passwords {
	p := make(Passwords, len(cfgs))
	for _, c := range cfgs {
		if c.PasswordHash != "" {
			p[c.Username] = c.PasswordHash
		}
	}
	return p
}

// Verify reports whether password matches username's hash. An unknown user
// fails without running bcrypt, exactly as users.Registry.Authenticate did.
func (p Passwords) Verify(username, password string) bool {
	hash, ok := p[username]
	if !ok || hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// HashPassword bcrypt-hashes password for config.yaml's
// users[].password_hash (see cmd/hashpw). Not called at runtime.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("authlocal: hash password: %w", err)
	}
	return string(hash), nil
}
```

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/authlocal/ -race -count=1`
Expected: PASS.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/authlocal
git commit -m "Add internal/authlocal with password verification" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 8: Local `Authenticator`

**Files:**
- Create: `internal/authlocal/authenticator.go`
- Test: `internal/authlocal/helpers_test.go`, `internal/authlocal/authenticator_test.go`

**Dependencies:** Tasks 5, 6, 7

Behaviour, line by line from today's handlers:
- **Password login** (`webui/auth.go` `handleLoginSubmit`): verify, unlock best-effort (`Warn "keyring: unlock with password failed"`), then create the session — in that order, so an expired-TTL store still unlocks (edge E2's setup).
- **Passkey login** (`webui/webauthn.go` `handleWebAuthnLoginFinish`): finish the ceremony (any failure → `ErrInvalidAssertion` carrying the original message, edge E6), resolve the user in the registry (missing → `ErrInternal`, which was the `500` branch), unlock with PRF best-effort (`Warn "keyring: unlock with prf failed"`), create the session.
- **Logout** (`handleLogout`): `Validate` → `Lock` → `Destroy`; edges E1, E2, E13. Never fails.
- **`Users`**: the registry's users (B-18). Never fails.
- **`ExpiresAt`** is taken just before `Create`, so it is never later than the store's own expiry; the web UI rounds the cookie's `Max-Age` up from it (Task 11), which yields exactly the TTL. The test brackets it: not before `before+1h`, not after `after+1h`, with `before`/`after` read around the call, so it can't flake on a slow runner.
- **`KeyBearing`** is "unlocked now" (edge E4).

`helpers_test.go` builds a real registry, session store and SQLite keyring per test, a recording `fakeWebAuthn`, a `failingKeyring`, and a race-safe log buffer used to check that no password or token is ever logged. It is used by Tasks 9 and 10 too (`krStore` is for Task 10's slot checks).

- [ ] **Step 1: Write the test helpers and failing tests**

`internal/authlocal/helpers_test.go`:

```go
package authlocal

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/keyring"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

var errBoom = errors.New("boom")

// syncBuffer is a log sink safe for concurrent writers.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// testEnv is a local auth stack: a real registry (alex/testPassword/"Alex"), a
// real session store (1h), a real keyring on SQLite, an optional fake
// WebAuthn and a captured log.
type testEnv struct {
	deps    Deps
	keyring *keyring.Service
	krStore *keyring.Store
	log     *syncBuffer
}

func newTestEnv(t *testing.T, wa WebAuthn) *testEnv {
	t.Helper()
	cfgs := []config.UserConfig{
		{Username: "alex", PasswordHash: mustHash(t, testPassword), FullName: "Alex"},
		// A hash without a registry entry can't happen from one config, but
		// LoginPassword must still refuse it.
	}
	registry, err := users.NewRegistry(cfgs)
	require.NoError(t, err)
	passwords := NewPasswords(cfgs)
	passwords["ghost"] = mustHash(t, testPassword)

	store, err := keyring.Open(filepath.Join(t.TempDir(), "keyring.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	kr := keyring.NewService(store, keyring.NewCache())

	log := &syncBuffer{}
	return &testEnv{
		deps: Deps{
			Users:     registry,
			Passwords: passwords,
			Sessions:  session.NewStore(time.Hour),
			Keyring:   kr,
			WebAuthn:  wa,
			Logger:    slog.New(slog.NewTextHandler(log, nil)),
		},
		keyring: kr,
		krStore: store,
		log:     log,
	}
}

func (e *testEnv) keyUnlocked(username string) bool {
	return keyUnlocked(e.keyring, username)
}

// failingKeyring is a real keyring whose unlocks and slot calls fail.
type failingKeyring struct {
	Keyring
}

func (failingKeyring) UnlockWithPassword(context.Context, string, string) error { return errBoom }
func (failingKeyring) UnlockWithPRF(context.Context, string, []byte, []byte) error {
	return errBoom
}
func (failingKeyring) AddPasskeySlot(context.Context, string, []byte, []byte) error {
	return errBoom
}
func (failingKeyring) RemoveSlotForCredential(context.Context, string, []byte) error {
	return errBoom
}

// fakeWebAuthn returns canned results and records its arguments.
type fakeWebAuthn struct {
	creation    *protocol.CredentialCreation
	beginRegErr error
	finishInfo  webauthn.CredentialInfo
	finishErr   error

	assertion   *protocol.CredentialAssertion
	ceremonyID  string
	beginLogErr error
	loginUser   string
	loginCredID []byte
	loginPRF    []byte
	loginErr    error

	credentials []webauthn.CredentialInfo
	listErr     error
	deleteErr   error

	probeAssertion *protocol.CredentialAssertion
	probeBeginErr  error
	probeCredID    []byte
	probePRF       []byte
	probeErr       error

	gotUsername, gotCeremonyKey, gotNickname, gotCeremonyID string
	gotBody, gotCredentialID                                []byte
}

func (f *fakeWebAuthn) BeginRegistration(_ context.Context, username, ceremonyKey string) (*protocol.CredentialCreation, error) {
	f.gotUsername, f.gotCeremonyKey = username, ceremonyKey
	return f.creation, f.beginRegErr
}

func (f *fakeWebAuthn) FinishRegistration(_ context.Context, username, ceremonyKey, nickname string, body []byte) (webauthn.CredentialInfo, error) {
	f.gotUsername, f.gotCeremonyKey, f.gotNickname, f.gotBody = username, ceremonyKey, nickname, body
	return f.finishInfo, f.finishErr
}

func (f *fakeWebAuthn) BeginDiscoverableLogin(context.Context) (*protocol.CredentialAssertion, string, error) {
	return f.assertion, f.ceremonyID, f.beginLogErr
}

func (f *fakeWebAuthn) FinishDiscoverableLogin(_ context.Context, ceremonyID string, body []byte) (string, []byte, []byte, error) {
	f.gotCeremonyID, f.gotBody = ceremonyID, body
	return f.loginUser, f.loginCredID, f.loginPRF, f.loginErr
}

func (f *fakeWebAuthn) ListCredentials(_ context.Context, username string) ([]webauthn.CredentialInfo, error) {
	f.gotUsername = username
	return f.credentials, f.listErr
}

func (f *fakeWebAuthn) DeleteCredential(_ context.Context, username string, credentialID []byte) error {
	f.gotUsername, f.gotCredentialID = username, credentialID
	return f.deleteErr
}

func (f *fakeWebAuthn) BeginKeyProbe(_ context.Context, username, ceremonyKey string, credentialID []byte) (*protocol.CredentialAssertion, error) {
	f.gotUsername, f.gotCeremonyKey, f.gotCredentialID = username, ceremonyKey, credentialID
	return f.probeAssertion, f.probeBeginErr
}

func (f *fakeWebAuthn) FinishKeyProbe(_ context.Context, username, ceremonyKey string, body []byte) ([]byte, []byte, error) {
	f.gotUsername, f.gotCeremonyKey, f.gotBody = username, ceremonyKey, body
	return f.probeCredID, f.probePRF, f.probeErr
}
```

`internal/authlocal/authenticator_test.go`:

```go
package authlocal

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
)

func TestInfo_FollowsWebAuthnPresence(t *testing.T) {
	off, err := NewAuthenticator(newTestEnv(t, nil).deps).Info(t.Context())
	require.NoError(t, err)
	require.False(t, off.WebAuthnEnabled)

	on, err := NewAuthenticator(newTestEnv(t, &fakeWebAuthn{}).deps).Info(t.Context())
	require.NoError(t, err)
	require.True(t, on.WebAuthnEnabled)
}

func TestUsers_ListsTheRegistry(t *testing.T) {
	e := newTestEnv(t, nil)

	list, err := NewAuthenticator(e.deps).Users(t.Context())

	require.NoError(t, err)
	require.Equal(t, []auth.User{{Username: "alex", FullName: "Alex"}}, list,
		"the registry's users; ghost has only a password hash, not a registry entry")
}

func TestLoginPassword_ReturnsSessionAndUnlocksKey(t *testing.T) {
	e := newTestEnv(t, nil)
	before := time.Now()

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	after := time.Now()

	require.NoError(t, err)
	require.NotEmpty(t, sess.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.False(t, sess.ExpiresAt.Before(before.Add(time.Hour)), "the TTL counts from the login, not earlier")
	require.False(t, sess.ExpiresAt.After(after.Add(time.Hour)), "and not from later")
	require.True(t, sess.KeyBearing)
	require.True(t, e.keyUnlocked("alex"))
	username, ok := e.deps.Sessions.Validate(sess.Token)
	require.True(t, ok)
	require.Equal(t, "alex", username)
}

func TestLoginPassword_ExpiresAtNeverAfterTheStoresExpiry(t *testing.T) {
	e := newTestEnv(t, nil)

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	_, storeExpiry, ok := e.deps.Sessions.Lookup(sess.Token)
	require.True(t, ok)
	require.False(t, sess.ExpiresAt.After(storeExpiry))
}

func TestLoginPassword_InvalidCredentials(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)

	for _, tc := range []struct{ username, password string }{
		{"alex", "wrong"},
		{"nobody", testPassword},
		{"ghost", testPassword}, // has a hash but no registry entry
	} {
		sess, err := a.LoginPassword(t.Context(), tc.username, tc.password)
		require.ErrorIs(t, err, auth.ErrInvalidCredentials, tc.username)
		require.Empty(t, sess.Token)
	}
	require.False(t, e.keyUnlocked("alex"))
}

func TestLoginPassword_UnlockFailureStillLogsIn(t *testing.T) {
	e := newTestEnv(t, nil)
	e.deps.Keyring = failingKeyring{Keyring: e.keyring}

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)

	require.NoError(t, err, "a keyring failure never fails a login")
	require.False(t, sess.KeyBearing)
	require.Contains(t, e.log.String(), "keyring: unlock with password failed")
	require.NotContains(t, e.log.String(), testPassword, "the password is never logged")
	require.NotContains(t, e.log.String(), sess.Token, "the token is never logged")
}

func TestBeginPasskeyLogin(t *testing.T) {
	assertion := &protocol.CredentialAssertion{Response: protocol.PublicKeyCredentialRequestOptions{RelyingPartyID: "rp.example"}}
	fake := &fakeWebAuthn{assertion: assertion, ceremonyID: "ceremony-1"}

	c, err := NewAuthenticator(newTestEnv(t, fake).deps).BeginPasskeyLogin(t.Context())

	require.NoError(t, err)
	require.Equal(t, "ceremony-1", c.ID)
	want, err := json.Marshal(assertion)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(c.Options))
}

func TestBeginPasskeyLogin_Errors(t *testing.T) {
	_, err := NewAuthenticator(newTestEnv(t, nil).deps).BeginPasskeyLogin(t.Context())
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)

	_, err = NewAuthenticator(newTestEnv(t, &fakeWebAuthn{beginLogErr: errBoom}).deps).BeginPasskeyLogin(t.Context())
	require.ErrorIs(t, err, errBoom)
}

func TestFinishPasskeyLogin_IssuesSessionAndUnlocksWithPRF(t *testing.T) {
	fake := &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1, 2, 3}, loginPRF: bytes.Repeat([]byte{4}, 32)}
	e := newTestEnv(t, fake)
	credential := json.RawMessage(`{"ceremonyId":"ceremony-1","id":"abc"}`)

	sess, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "ceremony-1", credential)

	require.NoError(t, err)
	require.Equal(t, "ceremony-1", fake.gotCeremonyID)
	require.Equal(t, []byte(credential), fake.gotBody, "the browser body reaches webauthn unchanged")
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.True(t, sess.KeyBearing, "PRF output on a first login bootstraps the key")
	require.True(t, e.keyUnlocked("alex"))
}

func TestFinishPasskeyLogin_NoPRFUnlocksNothing(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1}})

	sess, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.NoError(t, err)
	require.False(t, sess.KeyBearing)
}

func TestFinishPasskeyLogin_PRFUnlockFailureStillLogsIn(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1}, loginPRF: []byte{2}})
	e.deps.Keyring = failingKeyring{Keyring: e.keyring}

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.NoError(t, err)
	require.Contains(t, e.log.String(), "keyring: unlock with prf failed")
}

func TestFinishPasskeyLogin_CeremonyFailureKeepsMessage(t *testing.T) {
	inner := errors.New("webauthn: login ceremony expired or not found")
	e := newTestEnv(t, &fakeWebAuthn{loginErr: inner})

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.ErrorIs(t, err, auth.ErrInvalidAssertion)
	require.Equal(t, inner.Error(), err.Error(), "the 401 body text stays what it was")
}

func TestFinishPasskeyLogin_UnconfiguredUserIsInternal(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "ghost", loginCredID: []byte{1}, loginPRF: []byte{2}})

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.ErrorIs(t, err, auth.ErrInternal)
	require.False(t, e.keyUnlocked("ghost"), "no unlock for a user the registry doesn't know")
}

func TestFinishPasskeyLogin_Disabled(t *testing.T) {
	_, err := NewAuthenticator(newTestEnv(t, nil).deps).FinishPasskeyLogin(t.Context(), "c", nil)
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}

func TestLogout_LocksKeyAndDestroysSession(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)
	sess, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), sess.Token))

	_, ok := e.deps.Sessions.Validate(sess.Token)
	require.False(t, ok)
	require.False(t, e.keyUnlocked("alex"))
	require.NoError(t, a.Logout(t.Context(), sess.Token), "idempotent")
	require.NoError(t, a.Logout(t.Context(), ""), "idempotent")
}

// Edge E1: today's semantics, not miranda-auth's lock-on-last-session.
func TestLogout_LocksKeyEvenWithAnotherSessionLive(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)
	first, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)
	second, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), first.Token))

	_, ok := e.deps.Sessions.Validate(second.Token)
	require.True(t, ok)
	require.False(t, e.keyUnlocked("alex"))
}

// Edge E2: an expired session's logout locks nothing.
func TestLogout_ExpiredSessionLeavesKeyUnlocked(t *testing.T) {
	e := newTestEnv(t, nil)
	e.deps.Sessions = session.NewStore(-time.Second)
	a := NewAuthenticator(e.deps)
	sess, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), sess.Token))

	require.True(t, e.keyUnlocked("alex"))
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/authlocal/`
Expected: FAIL — `undefined: NewAuthenticator`, `undefined: keyUnlocked`.

- [ ] **Step 3: Implement**

`internal/authlocal/authenticator.go`:

```go
package authlocal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/users"
)

// Authenticator is the local auth.Authenticator.
type Authenticator struct {
	d Deps
}

var _ auth.Authenticator = (*Authenticator)(nil)

// NewAuthenticator builds the local Authenticator. d.Users, d.Sessions and
// d.Keyring are required; d.WebAuthn nil disables passkey login.
func NewAuthenticator(d Deps) *Authenticator {
	return &Authenticator{d: d}
}

// Info reports whether passkeys are enabled. It never fails.
func (a *Authenticator) Info(context.Context) (auth.Info, error) {
	return auth.Info{WebAuthnEnabled: a.d.WebAuthn != nil}, nil
}

// Users lists the registry's users, the only users the local
// implementation can log in. It never fails.
func (a *Authenticator) Users(context.Context) ([]auth.User, error) {
	all := a.d.Users.All()
	list := make([]auth.User, 0, len(all))
	for _, u := range all {
		list = append(list, userOf(u))
	}
	return list, nil
}

// LoginPassword checks the password, unlocks (or on a first login
// bootstraps) the user's key best-effort, then creates the session, in
// that order, exactly as the login handler did before. An unlock failure is
// logged and the login still succeeds, with KeyBearing false.
func (a *Authenticator) LoginPassword(ctx context.Context, username, password string) (auth.Session, error) {
	if !a.d.Passwords.Verify(username, password) {
		return auth.Session{}, auth.ErrInvalidCredentials
	}
	u, ok := a.d.Users.Get(username)
	if !ok {
		return auth.Session{}, auth.ErrInvalidCredentials
	}
	if err := a.d.Keyring.UnlockWithPassword(ctx, u.Username, password); err != nil {
		a.d.logger().Warn("keyring: unlock with password failed", "username", u.Username, "error", err)
	}
	return a.issue(u)
}

// BeginPasskeyLogin starts a discoverable login ceremony.
func (a *Authenticator) BeginPasskeyLogin(ctx context.Context) (auth.Ceremony, error) {
	if a.d.WebAuthn == nil {
		return auth.Ceremony{}, auth.ErrWebAuthnDisabled
	}
	assertion, ceremonyID, err := a.d.WebAuthn.BeginDiscoverableLogin(ctx)
	if err != nil {
		return auth.Ceremony{}, err
	}
	options, err := json.Marshal(assertion)
	if err != nil {
		return auth.Ceremony{}, auth.Wrap(auth.ErrInternal, err)
	}
	return auth.Ceremony{ID: ceremonyID, Options: options}, nil
}

// FinishPasskeyLogin verifies the assertion, resolves the user, unlocks the
// key with the assertion's PRF output best-effort (no PRF output is a
// no-op), then creates the session. Every ceremony failure, an unknown or
// reused ceremony included, is ErrInvalidAssertion with the underlying
// message: the handler answered 401 for all of them before.
func (a *Authenticator) FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (auth.Session, error) {
	if a.d.WebAuthn == nil {
		return auth.Session{}, auth.ErrWebAuthnDisabled
	}
	username, credentialID, prfOutput, err := a.d.WebAuthn.FinishDiscoverableLogin(ctx, ceremonyID, credential)
	if err != nil {
		return auth.Session{}, auth.Wrap(auth.ErrInvalidAssertion, err)
	}
	u, ok := a.d.Users.Get(username)
	if !ok {
		return auth.Session{}, auth.Wrap(auth.ErrInternal, fmt.Errorf("authlocal: passkey user %q is not configured", username))
	}
	if err := a.d.Keyring.UnlockWithPRF(ctx, u.Username, credentialID, prfOutput); err != nil {
		a.d.logger().Warn("keyring: unlock with prf failed", "username", u.Username, "error", err)
	}
	return a.issue(u)
}

// Logout locks the user's key and destroys the session. Today's semantics,
// kept on purpose (see the package doc): any logout locks the key, even with
// another session of the user still live; an expired or unknown token locks
// nothing. Never fails.
func (a *Authenticator) Logout(_ context.Context, token string) error {
	if username, ok := a.d.Sessions.Validate(token); ok {
		a.d.Keyring.Lock(username)
	}
	a.d.Sessions.Destroy(token)
	return nil
}

// issue creates the session, the step shared by both login methods.
// ExpiresAt is taken just before Create, so it is never later than the
// store's own expiry.
func (a *Authenticator) issue(u users.User) (auth.Session, error) {
	now := time.Now()
	token, err := a.d.Sessions.Create(u.Username)
	if err != nil {
		return auth.Session{}, auth.Wrap(auth.ErrInternal, err)
	}
	return auth.Session{
		Token:      token,
		User:       userOf(u),
		ExpiresAt:  now.Add(a.d.Sessions.TTL()),
		KeyBearing: keyUnlocked(a.d.Keyring, u.Username),
	}, nil
}

func userOf(u users.User) auth.User {
	return auth.User{Username: u.Username, FullName: u.FullName}
}

func (d Deps) logger() *slog.Logger {
	if d.Logger == nil {
		return slog.Default()
	}
	return d.Logger
}

// keyUnlocked reports whether username's key is in the keyring cache now.
// kr may be nil (then: false).
func keyUnlocked(kr Keyring, username string) bool {
	if kr == nil {
		return false
	}
	key, ok := kr.Get(username)
	clear(key) // Get returns an independent copy
	return ok
}
```

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/authlocal/ -race -count=1`
Expected: PASS.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/authlocal
git commit -m "Add the local Authenticator with today's unlock and lock rules" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 9: Local `SessionValidator` and `KeyProvider`

**Files:**
- Create: `internal/authlocal/sessions.go`, `internal/authlocal/keys.go`
- Test: `internal/authlocal/sessions_test.go`, `internal/authlocal/keys_test.go`

**Dependencies:** Task 8

- `SessionValidator.Validate` accepts a live session for a username the registry doesn't know, because `httpapi.authorize` always did (edge E9); `webui` rejects it itself (Task 11). The registry and keyring are optional so `httpapi` tests can wrap a bare store.
- `KeyProvider.Get` is `keyring.Service.Get`: a copy of the key, or `ErrKeyLocked` (edge E3). It never returns `ErrUnavailable`.
- **Concurrency test.** `TestKeyProvider_ConcurrentLockNeverYieldsATornKey` checks the invariant on every read while another goroutine keeps unlocking and locking (and `Lock` zeroes the cached bytes in place): each `Get` returns the whole key or `ErrKeyLocked`, never a torn or zeroed key, and a reader scribbling over its copy never affects another reader. The writer runs 500 rounds and keeps each unlock until some reader has got the key, so the test requires `hits >= 500`: the scribbling path is always exercised, never skipped by an unlucky schedule. A failing reader stops the writer, so a failure can't hang the test. Goroutines report with `t.Errorf` (never `require`, which may not be called off the test goroutine).

- [ ] **Step 1: Write the failing tests**

`internal/authlocal/sessions_test.go`:

```go
package authlocal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
)

func TestValidate_LiveSession(t *testing.T) {
	e := newTestEnv(t, nil)
	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)
	v := NewSessionValidator(e.deps.Sessions, e.deps.Users, e.keyring)

	got, err := v.Validate(t.Context(), sess.Token)

	require.NoError(t, err)
	require.Equal(t, sess.Token, got.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, got.User)
	_, storeExpiry, _ := e.deps.Sessions.Lookup(sess.Token)
	require.Equal(t, storeExpiry, got.ExpiresAt)
	require.True(t, got.KeyBearing)

	e.keyring.Lock("alex")
	got, err = v.Validate(t.Context(), sess.Token)
	require.NoError(t, err)
	require.False(t, got.KeyBearing, "KeyBearing is the key's state now, not at login")
}

func TestValidate_DeadTokens(t *testing.T) {
	store := session.NewStore(time.Hour)
	expired := session.NewStore(-time.Second)
	expiredToken, err := expired.Create("alex")
	require.NoError(t, err)

	for _, tc := range []struct {
		store *session.Store
		token string
	}{
		{store, ""},
		{store, "unknown"},
		{expired, expiredToken},
	} {
		_, err := NewSessionValidator(tc.store, nil, nil).Validate(t.Context(), tc.token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
	}
}

// internal/httpapi accepted a live session for a username the registry
// doesn't know; the validator must too.
func TestValidate_UserMissingFromRegistryIsStillValid(t *testing.T) {
	e := newTestEnv(t, nil)
	token, err := e.deps.Sessions.Create("ghost")
	require.NoError(t, err)

	got, err := NewSessionValidator(e.deps.Sessions, e.deps.Users, e.keyring).Validate(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, auth.User{Username: "ghost"}, got.User)
}

func TestValidate_WithoutRegistryOrKeyring(t *testing.T) {
	store := session.NewStore(time.Hour)
	token, err := store.Create("alex")
	require.NoError(t, err)

	got, err := NewSessionValidator(store, nil, nil).Validate(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, auth.User{Username: "alex"}, got.User)
	require.False(t, got.KeyBearing)
}
```

`internal/authlocal/keys_test.go`:

```go
package authlocal

import (
	"bytes"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/keyring"
)

func newCacheKeyring(t *testing.T) (*keyring.Service, *keyring.Cache) {
	t.Helper()
	store, err := keyring.Open(filepath.Join(t.TempDir(), "keyring.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	cache := keyring.NewCache()
	return keyring.NewService(store, cache), cache
}

func TestKeyProvider_ReturnsUnlockedKeyOrErrKeyLocked(t *testing.T) {
	svc, cache := newCacheKeyring(t)
	key := bytes.Repeat([]byte{9}, 32)
	cache.Unlock("alex", bytes.Clone(key))
	p := NewKeyProvider(svc)

	got, err := p.Get(t.Context(), "alex")
	require.NoError(t, err)
	require.Equal(t, key, got)

	_, err = p.Get(t.Context(), "anna")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	svc.Lock("alex")
	_, err = p.Get(t.Context(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked)
}

// Every Get must return either the whole key or ErrKeyLocked, never a torn
// or zeroed key, while another goroutine keeps locking (which zeroes the
// cached bytes in place) and unlocking. Each reader also scribbles over the
// key it got: if Get handed out the cache's own array, or one shared copy,
// that would corrupt what later readers see. Checked on every read, not
// only at the end. The writer keeps each unlock until some reader has got
// the key, so every round has hits and the scribbling is exercised.
func TestKeyProvider_ConcurrentLockNeverYieldsATornKey(t *testing.T) {
	svc, cache := newCacheKeyring(t)
	want := bytes.Repeat([]byte{0xA5}, 32)
	p := NewKeyProvider(svc)

	var stop atomic.Bool
	var hits, misses atomic.Int64
	var wg sync.WaitGroup
	wg.Go(func() {
		defer stop.Store(true)
		for range 500 {
			target := hits.Load() + 1
			cache.Unlock("alex", bytes.Clone(want))
			for hits.Load() < target && !stop.Load() {
				runtime.Gosched()
			}
			svc.Lock("alex")
			if stop.Load() {
				return // a reader failed
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				got, err := p.Get(t.Context(), "alex")
				switch {
				case errors.Is(err, auth.ErrKeyLocked):
					misses.Add(1)
				case err != nil:
					t.Errorf("unexpected error: %v", err)
					stop.Store(true)
					return
				case !bytes.Equal(got, want):
					t.Errorf("torn key: %x", got)
					stop.Store(true)
					return
				default:
					hits.Add(1)
					clear(got) // must not affect the cache or another reader
				}
			}
		})
	}
	wg.Wait()

	require.GreaterOrEqual(t, hits.Load(), int64(500), "every unlock was read at least once")
	cache.Unlock("alex", bytes.Clone(want))
	got, err := p.Get(t.Context(), "alex")
	require.NoError(t, err)
	require.Equal(t, want, got)
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/authlocal/`
Expected: FAIL — `undefined: NewSessionValidator`, `undefined: NewKeyProvider`.

- [ ] **Step 3: Implement**

`internal/authlocal/sessions.go`:

```go
package authlocal

import (
	"context"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
)

// SessionValidator is the local auth.SessionValidator over the in-memory
// session store.
type SessionValidator struct {
	store   *session.Store
	users   *users.Registry
	keyring Keyring
}

var _ auth.SessionValidator = (*SessionValidator)(nil)

// NewSessionValidator builds the local SessionValidator. registry and kr
// are optional: without them Session.User.FullName stays empty and
// Session.KeyBearing false. Pass untyped nil, never a nil pointer, for an
// absent kr.
func NewSessionValidator(store *session.Store, registry *users.Registry, kr Keyring) *SessionValidator {
	return &SessionValidator{store: store, users: registry, keyring: kr}
}

// Validate returns the live session for token, or ErrInvalidSession. A
// session whose user isn't in the registry is still valid here, as it was
// for internal/httpapi; internal/webui rejects it itself.
func (v *SessionValidator) Validate(_ context.Context, token string) (auth.Session, error) {
	username, expiresAt, ok := v.store.Lookup(token)
	if !ok {
		return auth.Session{}, auth.ErrInvalidSession
	}
	u := auth.User{Username: username}
	if v.users != nil {
		if ru, found := v.users.Get(username); found {
			u.FullName = ru.FullName
		}
	}
	return auth.Session{
		Token:      token,
		User:       u,
		ExpiresAt:  expiresAt,
		KeyBearing: keyUnlocked(v.keyring, username),
	}, nil
}
```

`internal/authlocal/keys.go`:

```go
package authlocal

import (
	"context"

	"github.com/archer-developer/miranda/internal/auth"
)

// KeyGetter is the one keyring method KeyProvider needs.
type KeyGetter interface {
	Get(username string) ([]byte, bool)
}

// KeyProvider is the local auth.KeyProvider over the keyring cache.
type KeyProvider struct {
	keys KeyGetter
}

var _ auth.KeyProvider = (*KeyProvider)(nil)

// NewKeyProvider builds the local KeyProvider.
func NewKeyProvider(keys KeyGetter) *KeyProvider {
	return &KeyProvider{keys: keys}
}

// Get returns a copy of username's unlocked key, or ErrKeyLocked. Unlike
// miranda-auth it doesn't ask for a live session: the key is returned
// whenever it is unlocked, as before. It never returns ErrUnavailable.
func (p *KeyProvider) Get(_ context.Context, username string) ([]byte, error) {
	key, ok := p.keys.Get(username)
	if !ok {
		return nil, auth.ErrKeyLocked
	}
	return key, nil
}
```

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/authlocal/ -race -count=3`
Expected: PASS three times.

- [ ] **Step 5: Prove the concurrency test can fail (mutation check, then revert)**

Make `KeyProvider` cache the first key it gets and hand that same slice to every caller (a `mu sync.Mutex` and a `last []byte` field; `Get` returns `p.last` when set). Run: `go test ./internal/authlocal/ -run ConcurrentLock -race -count=1`
Expected: FAIL with `torn key: 0000…` (one reader's `clear` reaches the others). This is exactly the client-side cache §4.4 forbids. It fails on every run (20 of 20 with `-count=20` in the verification run), because every round has at least one hit. Revert the edit.

- [ ] **Step 6: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 7: Commit**

```bash
git add internal/authlocal
git commit -m "Add the local SessionValidator and KeyProvider" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 10: Local `PasskeyService`

**Files:**
- Create: `internal/authlocal/passkeys.go`
- Test: `internal/authlocal/passkeys_test.go`

**Dependencies:** Task 8 (may run in parallel with Task 9)

Each method resolves the token to its user and uses the token as the WebAuthn ceremony key, exactly as the handlers did with the cookie value. Results:
- register finish: any failure → `ErrRegistrationFailed` with the original message (it was `400 "registration failed: " + err`);
- probe finish: ceremony failure → `ErrProbeFailed`; no PRF output → `ErrNoPRF`; slot failure (including a locked key, `keyring.ErrNotUnlocked`) → `ErrSlotFailed`. The slot is bound to the credential id the assertion was verified against;
- probe begin for an unknown credential: a plain error (edge E7);
- list: `nil` when there are none, which the browser receives as `null` (pinned by `TestChar_PasskeyRegister_ShapesAndList`);
- delete: credential first, then the slot best-effort with `Warn "keyring: remove slot for deleted credential failed"` (edge E5).

The tests bootstrap alex's key through a PRF slot instead of a password login, which keeps Argon2id out of this file.

- [ ] **Step 1: Write the failing tests**

`internal/authlocal/passkeys_test.go`:

```go
package authlocal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/keyring"
	"github.com/archer-developer/miranda/internal/webauthn"
)

// passkeyEnv is a testEnv where alex has a session and an unlocked key, and
// a Passkeys over it. The key is bootstrapped through a PRF slot rather
// than a password login, which keeps Argon2id out of these tests.
type passkeyEnv struct {
	*testEnv
	fake  *fakeWebAuthn
	token string
	p     *Passkeys
}

func newPasskeyEnv(t *testing.T, fake *fakeWebAuthn) *passkeyEnv {
	t.Helper()
	e := newTestEnv(t, fake)
	token, err := e.deps.Sessions.Create("alex")
	require.NoError(t, err)
	require.NoError(t, e.keyring.UnlockWithPRF(t.Context(), "alex", []byte("bootstrap-credential"), bytes.Repeat([]byte{1}, 32)))
	return &passkeyEnv{testEnv: e, fake: fake, token: token, p: NewPasskeys(e.deps)}
}

func TestPasskeys_EveryMethodRejectsADeadToken(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{})
	ctx := t.Context()

	_, err := pe.p.BeginRegistration(ctx, "dead")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	_, err = pe.p.FinishRegistration(ctx, "dead", nil, "")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	_, err = pe.p.BeginProbe(ctx, "dead", nil)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.ErrorIs(t, pe.p.FinishProbe(ctx, "dead", nil), auth.ErrInvalidSession)
	_, err = pe.p.ListCredentials(ctx, "dead")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.ErrorIs(t, pe.p.DeleteCredential(ctx, "dead", nil), auth.ErrInvalidSession)
	require.Empty(t, pe.fake.gotUsername, "webauthn is never reached")
}

func TestPasskeys_DisabledWithoutWebAuthn(t *testing.T) {
	e := newTestEnv(t, nil)
	token, err := e.deps.Sessions.Create("alex")
	require.NoError(t, err)

	_, err = NewPasskeys(e.deps).BeginRegistration(t.Context(), token)
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}

func TestBeginRegistration_KeyedBySessionToken(t *testing.T) {
	creation := &protocol.CredentialCreation{Response: protocol.PublicKeyCredentialCreationOptions{Timeout: 60000}}
	pe := newPasskeyEnv(t, &fakeWebAuthn{creation: creation})

	options, err := pe.p.BeginRegistration(t.Context(), pe.token)

	require.NoError(t, err)
	require.Equal(t, "alex", pe.fake.gotUsername)
	require.Equal(t, pe.token, pe.fake.gotCeremonyKey)
	want, err := json.Marshal(creation)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(options))
}

func TestFinishRegistration(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{finishInfo: webauthn.CredentialInfo{ID: "cred-1", Nickname: "Phone"}})
	body := json.RawMessage(`{"id":"abc","nickname":"Phone"}`)

	info, err := pe.p.FinishRegistration(t.Context(), pe.token, body, "Phone")

	require.NoError(t, err)
	require.Equal(t, auth.CredentialInfo{ID: "cred-1", Nickname: "Phone"}, info)
	require.Equal(t, []byte(body), pe.fake.gotBody, "the whole browser body reaches webauthn")
	require.Equal(t, "Phone", pe.fake.gotNickname)
	require.Equal(t, pe.token, pe.fake.gotCeremonyKey)
}

func TestFinishRegistration_FailureKeepsMessage(t *testing.T) {
	inner := errors.New("webauthn: registration ceremony expired or not found")
	pe := newPasskeyEnv(t, &fakeWebAuthn{finishErr: inner})

	_, err := pe.p.FinishRegistration(t.Context(), pe.token, nil, "")

	require.ErrorIs(t, err, auth.ErrRegistrationFailed)
	require.Equal(t, inner.Error(), err.Error())
}

func TestBeginProbe(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{probeAssertion: &protocol.CredentialAssertion{}})

	options, err := pe.p.BeginProbe(t.Context(), pe.token, []byte{9, 9})

	require.NoError(t, err)
	require.Equal(t, []byte{9, 9}, pe.fake.gotCredentialID)
	require.Equal(t, pe.token, pe.fake.gotCeremonyKey)
	require.True(t, json.Valid(options))

	pe.fake.probeBeginErr = errBoom
	_, err = pe.p.BeginProbe(t.Context(), pe.token, []byte{1})
	require.ErrorIs(t, err, errBoom)
	require.NotErrorIs(t, err, auth.ErrUnknownCredential, "the local implementation never claims UNKNOWN_CREDENTIAL")
}

func TestFinishProbe_AddsSlotForTheVerifiedCredential(t *testing.T) {
	verifiedID := []byte{1, 2, 3}
	pe := newPasskeyEnv(t, &fakeWebAuthn{probeCredID: verifiedID, probePRF: bytes.Repeat([]byte{7}, 32)})
	ctx := t.Context()

	require.NoError(t, pe.p.FinishProbe(ctx, pe.token, json.RawMessage(`{"credentialId":"CQkJ"}`)))

	_, found, err := pe.krStore.GetSlot(ctx, "alex", keyring.SlotTypeWebAuthn, base64.RawURLEncoding.EncodeToString(verifiedID))
	require.NoError(t, err)
	require.True(t, found, "the slot is bound to the verified id, not the claimed one")
}

func TestFinishProbe_Errors(t *testing.T) {
	ctx := t.Context()

	pe := newPasskeyEnv(t, &fakeWebAuthn{probeErr: errBoom})
	err := pe.p.FinishProbe(ctx, pe.token, nil)
	require.ErrorIs(t, err, auth.ErrProbeFailed)
	require.Equal(t, "boom", err.Error())

	pe = newPasskeyEnv(t, &fakeWebAuthn{probeCredID: []byte{1}})
	require.ErrorIs(t, pe.p.FinishProbe(ctx, pe.token, nil), auth.ErrNoPRF)

	pe = newPasskeyEnv(t, &fakeWebAuthn{probeCredID: []byte{1}, probePRF: []byte{2}})
	pe.deps.Keyring = failingKeyring{Keyring: pe.keyring}
	err = NewPasskeys(pe.deps).FinishProbe(ctx, pe.token, nil)
	require.ErrorIs(t, err, auth.ErrSlotFailed)
	require.Equal(t, "boom", err.Error())
}

func TestFinishProbe_LockedKeyIsSlotFailed(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{probeCredID: []byte{1}, probePRF: []byte{2}})
	pe.keyring.Lock("alex")

	err := pe.p.FinishProbe(t.Context(), pe.token, nil)

	require.ErrorIs(t, err, auth.ErrSlotFailed)
	require.ErrorIs(t, err, keyring.ErrNotUnlocked)
}

func TestListCredentials(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{})
	list, err := pe.p.ListCredentials(t.Context(), pe.token)
	require.NoError(t, err)
	require.Nil(t, list, "none is nil, which the browser receives as null")

	pe.fake.credentials = []webauthn.CredentialInfo{{ID: "a", Nickname: "n", Transports: "internal", CreatedAt: "c", LastUsedAt: "l"}}
	list, err = pe.p.ListCredentials(t.Context(), pe.token)
	require.NoError(t, err)
	require.Equal(t, []auth.CredentialInfo{{ID: "a", Nickname: "n", Transports: "internal", CreatedAt: "c", LastUsedAt: "l"}}, list)
	require.Equal(t, "alex", pe.fake.gotUsername)

	pe.fake.listErr = errBoom
	_, err = pe.p.ListCredentials(t.Context(), pe.token)
	require.ErrorIs(t, err, errBoom)
}

func TestDeleteCredential_RemovesCredentialThenSlot(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{})
	ctx := t.Context()
	id := []byte{4, 5, 6}
	require.NoError(t, pe.keyring.AddPasskeySlot(ctx, "alex", id, bytes.Repeat([]byte{7}, 32)))

	require.NoError(t, pe.p.DeleteCredential(ctx, pe.token, id))

	require.Equal(t, id, pe.fake.gotCredentialID)
	_, found, err := pe.krStore.GetSlot(ctx, "alex", keyring.SlotTypeWebAuthn, base64.RawURLEncoding.EncodeToString(id))
	require.NoError(t, err)
	require.False(t, found)
}

func TestDeleteCredential_CredentialErrorKeepsSlot(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{deleteErr: errBoom})
	ctx := t.Context()
	id := []byte{4, 5, 6}
	require.NoError(t, pe.keyring.AddPasskeySlot(ctx, "alex", id, bytes.Repeat([]byte{7}, 32)))

	require.ErrorIs(t, pe.p.DeleteCredential(ctx, pe.token, id), errBoom)

	_, found, err := pe.krStore.GetSlot(ctx, "alex", keyring.SlotTypeWebAuthn, base64.RawURLEncoding.EncodeToString(id))
	require.NoError(t, err)
	require.True(t, found)
}

func TestDeleteCredential_SlotFailureIsOnlyLogged(t *testing.T) {
	pe := newPasskeyEnv(t, &fakeWebAuthn{})
	pe.deps.Keyring = failingKeyring{Keyring: pe.keyring}

	require.NoError(t, NewPasskeys(pe.deps).DeleteCredential(t.Context(), pe.token, []byte{1}))
	require.Contains(t, pe.log.String(), "keyring: remove slot for deleted credential failed")
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/authlocal/`
Expected: FAIL — `undefined: NewPasskeys`.

- [ ] **Step 3: Implement**

`internal/authlocal/passkeys.go`:

```go
package authlocal

import (
	"context"
	"encoding/json"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/webauthn"
)

// Passkeys is the local auth.PasskeyService. The session token doubles as
// the WebAuthn ceremony key for registration and probe ceremonies, as it did
// in the handlers before.
type Passkeys struct {
	d Deps
}

var _ auth.PasskeyService = (*Passkeys)(nil)

// NewPasskeys builds the local PasskeyService. d.Sessions and d.Keyring
// are required; d.WebAuthn nil makes every method ErrWebAuthnDisabled.
func NewPasskeys(d Deps) *Passkeys {
	return &Passkeys{d: d}
}

// owner resolves the session token's user.
func (p *Passkeys) owner(token string) (string, error) {
	if p.d.WebAuthn == nil {
		return "", auth.ErrWebAuthnDisabled
	}
	username, ok := p.d.Sessions.Validate(token)
	if !ok {
		return "", auth.ErrInvalidSession
	}
	return username, nil
}

// BeginRegistration starts an "add a passkey" ceremony.
func (p *Passkeys) BeginRegistration(ctx context.Context, token string) (json.RawMessage, error) {
	username, err := p.owner(token)
	if err != nil {
		return nil, err
	}
	creation, err := p.d.WebAuthn.BeginRegistration(ctx, username, token)
	if err != nil {
		return nil, err
	}
	return marshalOptions(creation)
}

// FinishRegistration verifies and stores the new passkey. Every failure is
// ErrRegistrationFailed with the underlying message, which the profile
// screen shows.
func (p *Passkeys) FinishRegistration(ctx context.Context, token string, credential json.RawMessage, nickname string) (auth.CredentialInfo, error) {
	username, err := p.owner(token)
	if err != nil {
		return auth.CredentialInfo{}, err
	}
	info, err := p.d.WebAuthn.FinishRegistration(ctx, username, token, nickname, credential)
	if err != nil {
		return auth.CredentialInfo{}, auth.Wrap(auth.ErrRegistrationFailed, err)
	}
	return credentialInfoOf(info), nil
}

// BeginProbe starts the PRF-capturing assertion for one credential. An
// unknown credential is a plain error (it was a 500 before), never
// ErrUnknownCredential.
func (p *Passkeys) BeginProbe(ctx context.Context, token string, credentialID []byte) (json.RawMessage, error) {
	username, err := p.owner(token)
	if err != nil {
		return nil, err
	}
	assertion, err := p.d.WebAuthn.BeginKeyProbe(ctx, username, token, credentialID)
	if err != nil {
		return nil, err
	}
	return marshalOptions(assertion)
}

// FinishProbe verifies the probe assertion and adds a key slot wrapped
// under its PRF output, bound to the credential id the assertion was
// verified against (never the client's claimed credentialId).
func (p *Passkeys) FinishProbe(ctx context.Context, token string, credential json.RawMessage) error {
	username, err := p.owner(token)
	if err != nil {
		return err
	}
	credentialID, prfOutput, err := p.d.WebAuthn.FinishKeyProbe(ctx, username, token, credential)
	if err != nil {
		return auth.Wrap(auth.ErrProbeFailed, err)
	}
	if len(prfOutput) == 0 {
		return auth.ErrNoPRF
	}
	if err := p.d.Keyring.AddPasskeySlot(ctx, username, credentialID, prfOutput); err != nil {
		return auth.Wrap(auth.ErrSlotFailed, err)
	}
	return nil
}

// ListCredentials returns the user's passkeys; nil (JSON null) when there
// are none, as before.
func (p *Passkeys) ListCredentials(ctx context.Context, token string) ([]auth.CredentialInfo, error) {
	username, err := p.owner(token)
	if err != nil {
		return nil, err
	}
	list, err := p.d.WebAuthn.ListCredentials(ctx, username)
	if err != nil || list == nil {
		return nil, err
	}
	out := make([]auth.CredentialInfo, len(list))
	for i, info := range list {
		out[i] = credentialInfoOf(info)
	}
	return out, nil
}

// DeleteCredential deletes the passkey, then drops its key slot
// best-effort, in that order, as before. It never returns ErrLastKeySlot.
func (p *Passkeys) DeleteCredential(ctx context.Context, token string, credentialID []byte) error {
	username, err := p.owner(token)
	if err != nil {
		return err
	}
	if err := p.d.WebAuthn.DeleteCredential(ctx, username, credentialID); err != nil {
		return err
	}
	if err := p.d.Keyring.RemoveSlotForCredential(ctx, username, credentialID); err != nil {
		p.d.logger().Warn("keyring: remove slot for deleted credential failed", "username", username, "error", err)
	}
	return nil
}

func marshalOptions(v any) (json.RawMessage, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return nil, auth.Wrap(auth.ErrInternal, err)
	}
	return out, nil
}

func credentialInfoOf(info webauthn.CredentialInfo) auth.CredentialInfo {
	return auth.CredentialInfo{
		ID:         info.ID,
		Nickname:   info.Nickname,
		Transports: info.Transports,
		CreatedAt:  info.CreatedAt,
		LastUsedAt: info.LastUsedAt,
	}
}
```

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/authlocal/ -race -count=1`
Expected: PASS (about 5 s).

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/authlocal
git commit -m "Add the local PasskeyService" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 11: Switch `internal/webui` to the auth interfaces

**Files:**
- Rewrite: `internal/webui/auth.go`, `internal/webui/webauthn.go`
- Modify: `internal/webui/webui.go`, `internal/webui/view.go`, `internal/webui/templates/login.html`, `internal/webui/i18n/locales/{ru,be,en}.json`, `internal/webui/static/js/login.js`, `internal/webui/static/js/webauthn.js`, `cmd/miranda/main.go`
- Test: `internal/webui/auth_seam_test.go` (new); `internal/webui/webui_test.go`, `webauthn_test.go`, `notifications_test.go`, `characterization_test.go` (constructors only)

**Dependencies:** Tasks 2, 9, 10

This is the largest task and cannot be split: `webui.New`'s signature changes, and every caller (eight test helpers and `main.go`) must change in the same commit for `make check` to stay green.

What changes:
- `webui.New(h, mem, turns, notifySvc, authn, sessions, passkeys, usersRegistry, defaultLanguage, avatarsDir, logger)`. `WebAuthnService` and `KeyringService` are gone (moved to `authlocal` in Task 7).
- **`Info` is asked per request, never in `New`** (B-7). `New` makes no auth call, so a miranda-auth outage while Miranda starts can't stop the web UI (§3). The eight `/api/webauthn/*` routes are always registered behind `requirePasskeys`, which runs before the session check: passkeys off → `404 WEBAUTHN_DISABLED` (edge E14); `Info` fails → `502`. The login page and `/` ask `Info` for the passkey UI and answer `502` when it fails. The probe pair is gated like the rest (edge E12). Plan C's client may cache `GET /v1/info` itself.
- **Session checks** (middleware): `SessionValidator.Validate`, then the registry (a session for an unknown user is no session, as before). `ErrInvalidSession` is "no session" as today; **any other error** (`ErrUnavailable`, `ErrInternal`, `ErrRateLimited`) → `502 "auth service unavailable"` for pages and APIs, never a redirect or `401`, and the cookie is never touched (B-10, `sessionCheckFailed`). The login page still renders when the check fails.
- **Logout**: `Authenticator.Logout`. Success or `ErrInvalidSession` clears the cookie and redirects as today; any other error keeps the cookie and answers `502`, because the session may still be live (B-10).
- **Login**: `Authenticator`. A password login that fails with `ErrUnavailable` redirects to `/login?error=unavailable`; the template renders `login_unavailable` ("Сервис авторизации недоступен. Попробуйте позже." in ru) in the same alert box as `?error=1`, never the wrong-password text. Every other error keeps `?error=1`. Passkey `login/finish` answers `502` for `ErrUnavailable` (it already did for begin); `webauthn.js` now attaches the HTTP status to the error it throws, and `login.js` shows `login_unavailable` for a `502` and the generic biometric error otherwise (B-16). The cookie's `Max-Age` is `ceil(time.Until(ExpiresAt))` seconds — exactly the TTL for a fresh local session (the characterization regex pins `Max-Age=3600`); a session that has already expired gets `-1` (`Max-Age=0`), never `0`, which would mean a cookie that lives until the browser closes. A login for a user missing from the registry is logged out and refused (B-11).
- Passkey endpoints: `PasskeyService`, keyed by the cookie's token. Browser JSON is unchanged: `withCeremonyID` splices `"ceremonyId"` in front of the raw options, producing the bytes the old `webauthnLoginBeginResponse` struct encoded; `writeRawJSON` writes raw options plus the newline `json.Encoder` added. Every log line keeps its message and fields; `webui` logs what it returns, `authlocal` logs what it swallows.
- `main.go` builds `authlocal.Deps` once and passes `NewAuthenticator`, `NewSessionValidator` and `NewPasskeys` to `webui.New`. The `webauthnSvc` variable keeps its true-nil-interface rule (now typed `authlocal.WebAuthn`). A comment records the Plan C requirement (B-19): one client, one introspection cache, `Logout` evicts.
- The existing fake-based tests keep every assertion: the helpers now build the local implementation around the same `fakeWebAuthnService`/`fakeKeyringService` (which gains `Get`). `TestWebAuthnProbeRoutes_NotRegisteredWithoutKeyring` is deleted (edge E12: a test-only mode).
- The characterization tests change only `newCharStack`'s body.

- [ ] **Step 1: Write the failing seam tests**

`internal/webui/auth_seam_test.go`:

```go
package webui

// Tests for what the web UI does with the auth seam's answers that the
// local implementation never gives (ErrUnavailable and the other backend
// errors, a failing Info, a session for a user the registry doesn't know)
// — Plan C's remote client will — plus the cookie lifetime and the login
// options splice.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

// stubAuth implements all three auth interfaces with canned answers.
type stubAuth struct {
	info        auth.Info
	infoErr     error
	infoCalls   int
	login       auth.Session
	loginErr    error
	logoutErr   error
	validate    auth.Session
	validateErr error
	passkeyErr  error
	loggedOut   []string
}

func (s *stubAuth) Info(context.Context) (auth.Info, error) {
	s.infoCalls++
	return s.info, s.infoErr
}
func (s *stubAuth) Users(context.Context) ([]auth.User, error) { return nil, nil }
func (s *stubAuth) LoginPassword(context.Context, string, string) (auth.Session, error) {
	return s.login, s.loginErr
}
func (s *stubAuth) BeginPasskeyLogin(context.Context) (auth.Ceremony, error) {
	return auth.Ceremony{}, s.passkeyErr
}
func (s *stubAuth) FinishPasskeyLogin(context.Context, string, json.RawMessage) (auth.Session, error) {
	return s.login, s.loginErr
}
func (s *stubAuth) Logout(_ context.Context, token string) error {
	s.loggedOut = append(s.loggedOut, token)
	return s.logoutErr
}
func (s *stubAuth) Validate(context.Context, string) (auth.Session, error) {
	return s.validate, s.validateErr
}
func (s *stubAuth) BeginRegistration(context.Context, string) (json.RawMessage, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) FinishRegistration(context.Context, string, json.RawMessage, string) (auth.CredentialInfo, error) {
	return auth.CredentialInfo{}, s.passkeyErr
}
func (s *stubAuth) BeginProbe(context.Context, string, []byte) (json.RawMessage, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) FinishProbe(context.Context, string, json.RawMessage) error { return s.passkeyErr }
func (s *stubAuth) ListCredentials(context.Context, string) ([]auth.CredentialInfo, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) DeleteCredential(context.Context, string, []byte) error { return s.passkeyErr }

func newStubHandler(t *testing.T, stub *stubAuth) *Handler {
	t.Helper()
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, stub, stub, stub, registry, "ru", "", testLogger())
	require.NoError(t, err)
	return h
}

func stubRequest(method, target string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(`{"credentialId":"AQID"}`))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "tok"})
	return req
}

func serveStub(h *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// backendErrors are the session-check failures that are not
// ErrInvalidSession: the session's state is unknown.
var backendErrors = []error{
	auth.ErrUnavailable,
	auth.Wrap(auth.ErrInternal, errors.New("boom")),
	&auth.RateLimitedError{RetryAfter: time.Minute},
}

func TestSessionCheckFailure_Is502NeverALogout(t *testing.T) {
	for _, backendErr := range backendErrors {
		h := newStubHandler(t, &stubAuth{validateErr: backendErr})

		page := serveStub(h, stubRequest(http.MethodGet, "/"))
		require.Equal(t, http.StatusBadGateway, page.Code, "not a redirect to /login: %v", backendErr)
		require.Equal(t, "auth service unavailable\n", page.Body.String())
		require.Empty(t, page.Header().Values("Set-Cookie"), "the cookie stays")

		api := serveStub(h, stubRequest(http.MethodGet, "/api/session"))
		require.Equal(t, http.StatusBadGateway, api.Code, "not a 401, which auth-fetch.js treats as logged out: %v", backendErr)
		require.Empty(t, api.Header().Values("Set-Cookie"))

		login := serveStub(h, stubRequest(http.MethodGet, "/login"))
		require.Equal(t, http.StatusOK, login.Code, "the login page still renders")
	}
}

func TestSessionCheck_InvalidSessionIsStillALogout(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})

	page := serveStub(h, stubRequest(http.MethodGet, "/"))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodGet, "/api/session")).Code)
}

func TestLogout_BackendFailureKeepsTheCookie(t *testing.T) {
	for _, backendErr := range backendErrors {
		stub := &stubAuth{logoutErr: backendErr}
		h := newStubHandler(t, stub)

		rec := serveStub(h, stubRequest(http.MethodPost, "/logout"))

		require.Equal(t, http.StatusBadGateway, rec.Code, "%v", backendErr)
		require.Empty(t, rec.Header().Values("Set-Cookie"), "the session may still be live: the cookie stays")
		require.Equal(t, []string{"tok"}, stub.loggedOut)
	}
}

func TestLogout_InvalidSessionClearsTheCookie(t *testing.T) {
	h := newStubHandler(t, &stubAuth{logoutErr: auth.ErrInvalidSession})

	rec := serveStub(h, stubRequest(http.MethodPost, "/logout"))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, []string{"miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax"}, rec.Header().Values("Set-Cookie"))
}

func postLoginForm(h *Handler, username, password string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return serveStub(h, req)
}

func TestPasswordLogin_UnavailableShowsTheServiceMessage(t *testing.T) {
	h := newStubHandler(t, &stubAuth{loginErr: auth.ErrUnavailable})

	rec := postLoginForm(h, "alex", "x")

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login?error=unavailable", rec.Header().Get("Location"))
	require.Empty(t, rec.Header().Values("Set-Cookie"))

	// The alert box's text; every string is also in the page's i18n JSON.
	const unavailable = "<span>Сервис авторизации недоступен. Попробуйте позже.</span>"
	const wrongPassword = "<span>Неверное имя пользователя или пароль.</span>"
	page := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=unavailable", nil)) // default language ru
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), unavailable)
	require.NotContains(t, page.Body.String(), wrongPassword)

	wrong := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=1", nil))
	require.Contains(t, wrong.Body.String(), wrongPassword)
	require.NotContains(t, wrong.Body.String(), unavailable)
}

func TestPasswordLogin_WrongPasswordIsStillError1(t *testing.T) {
	h := newStubHandler(t, &stubAuth{loginErr: auth.ErrInvalidCredentials})

	require.Equal(t, "/login?error=1", postLoginForm(h, "alex", "x").Header().Get("Location"))
}

func TestPasskeyLogin_UnavailableIs502(t *testing.T) {
	h := newStubHandler(t, &stubAuth{info: auth.Info{WebAuthnEnabled: true}, loginErr: auth.ErrUnavailable})

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	rec := serveStub(h, req)

	require.Equal(t, http.StatusBadGateway, rec.Code, "login.js shows the service message for a 502")
	require.Equal(t, "auth service unavailable\n", rec.Body.String())
	require.Empty(t, rec.Header().Values("Set-Cookie"))
}

func TestAuthUnavailable_PasskeyEndpointsAre502(t *testing.T) {
	stub := &stubAuth{
		info:       auth.Info{WebAuthnEnabled: true},
		validate:   auth.Session{User: auth.User{Username: "alex"}},
		passkeyErr: auth.ErrUnavailable,
	}
	h := newStubHandler(t, stub)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
		{http.MethodPost, "/api/webauthn/login/begin"},
	} {
		require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(tc.method, tc.path)).Code, tc.path)
	}
}

func TestPasskeyEndpoints_SessionGoneMidRequestIs401(t *testing.T) {
	stub := &stubAuth{
		info:       auth.Info{WebAuthnEnabled: true},
		validate:   auth.Session{User: auth.User{Username: "alex"}},
		passkeyErr: auth.ErrInvalidSession,
	}
	h := newStubHandler(t, stub)

	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/register/begin")).Code)
	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodGet, "/api/webauthn/credentials")).Code)
}

func TestNew_NeverCallsInfo(t *testing.T) {
	stub := &stubAuth{infoErr: auth.ErrUnavailable}

	h := newStubHandler(t, stub) // an auth outage at start-up

	require.Zero(t, stub.infoCalls)
	asset := serveStub(h, httptest.NewRequest(http.MethodGet, "/static/v"+h.assetVersion+"/brand/icon.svg", nil))
	require.Equal(t, http.StatusOK, asset.Code, "the web UI serves")
}

func TestPasskeyRoutes_FollowInfoPerRequest(t *testing.T) {
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, passkeyErr: auth.ErrWebAuthnDisabled}
	h := newStubHandler(t, stub)
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/webauthn/login/begin"},
		{http.MethodPost, "/api/webauthn/login/finish"},
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
	}

	for _, rt := range routes { // disabled
		rec := serveStub(h, stubRequest(rt.method, rt.path))
		require.Equal(t, http.StatusNotFound, rec.Code, rt.path)
		require.Equal(t, "WEBAUTHN_DISABLED\n", rec.Body.String(), rt.path)
	}
	unauthenticated := serveStub(h, httptest.NewRequest(http.MethodPost, "/api/webauthn/register/begin", nil))
	require.Equal(t, http.StatusNotFound, unauthenticated.Code, "disabled is a 404 before the session check")

	stub.info = auth.Info{WebAuthnEnabled: true} // switched on, no restart
	require.Equal(t, http.StatusInternalServerError, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/login/begin")).Code,
		"the route now reaches the handler (the stub's passkey error is a 500)")

	stub.infoErr = auth.ErrUnavailable
	for _, rt := range routes {
		require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(rt.method, rt.path)).Code, rt.path)
	}
}

func TestPages_InfoFailureIs502(t *testing.T) {
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, infoErr: auth.ErrUnavailable}
	h := newStubHandler(t, stub)

	require.Equal(t, http.StatusBadGateway, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Code)
	require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(http.MethodGet, "/")).Code)
	require.Equal(t, http.StatusNoContent, serveStub(h, stubRequest(http.MethodGet, "/api/session")).Code,
		"the APIs don't need Info")
}

func TestPages_PasskeyUIFollowsInfoPerRequest(t *testing.T) {
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}}
	h := newStubHandler(t, stub)

	require.NotContains(t, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String(), `id="password-divider"`)
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +false *;`, serveStub(h, stubRequest(http.MethodGet, "/")).Body.String())

	stub.info = auth.Info{WebAuthnEnabled: true}
	require.Contains(t, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String(), `id="password-divider"`)
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +true *;`, serveStub(h, stubRequest(http.MethodGet, "/")).Body.String())
}

func TestLogin_SessionForUserMissingFromRegistryIsDropped(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "orphan", User: auth.User{Username: "ghost"}, ExpiresAt: time.Now().Add(time.Hour)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "ghost", "x")

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"))
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, []string{"orphan"}, stub.loggedOut)
}

func TestPasskeyLogin_SessionForUserMissingFromRegistryIsDropped(t *testing.T) {
	stub := &stubAuth{
		info:  auth.Info{WebAuthnEnabled: true},
		login: auth.Session{Token: "orphan", User: auth.User{Username: "ghost"}, ExpiresAt: time.Now().Add(time.Hour)},
	}
	h := newStubHandler(t, stub)

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	rec := serveStub(h, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, []string{"orphan"}, stub.loggedOut)
}

func TestPasskeyLogin_InternalErrorIs500(t *testing.T) {
	h := newStubHandler(t, &stubAuth{info: auth.Info{WebAuthnEnabled: true}, loginErr: auth.Wrap(auth.ErrInternal, nil)})

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	require.Equal(t, http.StatusInternalServerError, serveStub(h, req).Code)
}

func TestLoginCookie_MaxAgeFollowsExpiresAt(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "alex", "x")

	require.Equal(t, "/", rec.Header().Get("Location"))
	require.Contains(t, rec.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; SameSite=Lax")
}

func TestCookieMaxAge_RoundsUp(t *testing.T) {
	require.Equal(t, 3600, cookieMaxAge(time.Now().Add(time.Hour)))
	require.Equal(t, 1, cookieMaxAge(time.Now().Add(500*time.Millisecond)))
}

func TestCookieMaxAge_ExpiredDeletesTheCookie(t *testing.T) {
	require.Equal(t, -1, cookieMaxAge(time.Now()), "0 would make a cookie that lives until the browser closes")
	require.Equal(t, -1, cookieMaxAge(time.Now().Add(-time.Second)))
	require.Equal(t, -1, cookieMaxAge(time.Time{}))
}

func TestLoginCookie_ExpiredSessionGetsMaxAge0(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(-time.Second)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "alex", "x")

	require.Contains(t, rec.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=0; HttpOnly; SameSite=Lax")
}

func TestWithCeremonyID(t *testing.T) {
	for _, tc := range []struct {
		name, options, want string
	}{
		{"object", `{"publicKey":{"challenge":"abc"}}`, `{"ceremonyId":"c-1","publicKey":{"challenge":"abc"}}`},
		{"two members", `{"publicKey":{},"mediation":"conditional"}`, `{"ceremonyId":"c-1","publicKey":{},"mediation":"conditional"}`},
		{"empty object", `{}`, `{"ceremonyId":"c-1"}`},
		{"null", `null`, `{"ceremonyId":"c-1"}`},
		{"nothing", ``, `{"ceremonyId":"c-1"}`},
		{"whitespace", " {\"a\":1} \n", `{"ceremonyId":"c-1","a":1}`},
	} {
		got, err := withCeremonyID("c-1", json.RawMessage(tc.options))
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, string(got), tc.name)
	}

	got, err := withCeremonyID(`a"<b>`, json.RawMessage(`{}`))
	require.NoError(t, err)
	id, err := json.Marshal(`a"<b>`)
	require.NoError(t, err)
	require.Equal(t, `{"ceremonyId":`+string(id)+`}`, string(got), "escaped exactly as encoding/json does")
	require.NotContains(t, string(got), "<", "HTML-escaped, as json.Encoder did")

	for _, bad := range []string{`[1]`, `"x"`, `{"a":`} {
		_, err := withCeremonyID("c", json.RawMessage(bad))
		require.Error(t, err, bad)
	}
}
```

Run: `go test ./internal/webui/`
Expected: FAIL to compile — `too many arguments in call to New` / `cannot use stub … as WebAuthnService`.

- [ ] **Step 2: Rebuild the test helpers on the local implementation**

`internal/webui/webui_test.go`:

~~~diff
diff --git a/internal/webui/webui_test.go b/internal/webui/webui_test.go
--- a/internal/webui/webui_test.go
+++ b/internal/webui/webui_test.go
@@ -17,6 +17,7 @@ import (
 
 	"github.com/stretchr/testify/require"
 
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/replyformat"
@@ -92,8 +93,40 @@ func mustHash(t *testing.T, password string) string {
 	return hash
 }
 
+// newLocalAuth is the auth stack the handler tests run on: the local
+// implementation (internal/authlocal) over a real session store (1h) and
+// one configured user, "alex"/"555". wa nil disables passkeys; kr nil
+// means a fakeKeyringService.
+func newLocalAuth(t *testing.T, wa authlocal.WebAuthn, kr authlocal.Keyring) authlocal.Deps {
+	t.Helper()
+	cfgs := []config.UserConfig{{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"}}
+	registry, err := users.NewRegistry(cfgs)
+	require.NoError(t, err)
+	if kr == nil {
+		kr = &fakeKeyringService{}
+	}
+	return authlocal.Deps{
+		Users:     registry,
+		Passwords: authlocal.NewPasswords(cfgs),
+		Sessions:  session.NewStore(time.Hour),
+		Keyring:   kr,
+		WebAuthn:  wa,
+		Logger:    testLogger(),
+	}
+}
+
+// newHandlerWith builds a Handler over the local auth implementation d.
+func newHandlerWith(t *testing.T, hist History, mem Memory, turns TurnTracker, notifySvc Notify, d authlocal.Deps, avatarsDir string) *Handler {
+	t.Helper()
+	h, err := New(hist, mem, turns, notifySvc,
+		authlocal.NewAuthenticator(d), authlocal.NewSessionValidator(d.Sessions, d.Users, d.Keyring), authlocal.NewPasskeys(d),
+		d.Users, "ru", avatarsDir, testLogger())
+	require.NoError(t, err)
+	return h
+}
+
 // newTestHandler builds a Handler with one configured user ("alex"/"555")
-// and returns it alongside its Registry/Store so tests can create sessions
+// and returns it alongside its session store so tests can create sessions
 // directly without going through the login form.
 func newTestHandler(t *testing.T, fake *fakeHistory) (*Handler, *session.Store) {
 	t.Helper()
@@ -103,46 +136,25 @@ func newTestHandler(t *testing.T, fake *fakeHistory) (*Handler, *session.Store)
 
 func newTestHandlerWithMemory(t *testing.T, fake *fakeHistory) (*Handler, *session.Store, *fakeMemory) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	d := newLocalAuth(t, nil, nil)
 	mem := newFakeMemory()
-
-	h, err := New(fake, mem, nil, nil, nil, nil, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions, mem
+	return newHandlerWith(t, fake, mem, nil, nil, d, ""), d.Sessions, mem
 }
 
 // newTestHandlerWithTurns is newTestHandler plus a fakeTurnTracker, for
 // tests covering GET /api/turn-status.
 func newTestHandlerWithTurns(t *testing.T, turns *fakeTurnTracker) (*Handler, *session.Store) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-
-	h, err := New(&fakeHistory{}, newFakeMemory(), turns, nil, nil, nil, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions
+	d := newLocalAuth(t, nil, nil)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), turns, nil, d, ""), d.Sessions
 }
 
 // newTestHandlerWithKeyring is newTestHandler plus a fakeKeyringService, for
 // tests covering the password-login/logout keyring hooks (no WebAuthn).
 func newTestHandlerWithKeyring(t *testing.T, keyringFake *fakeKeyringService) (*Handler, *session.Store) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, nil, keyringFake, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions
+	d := newLocalAuth(t, nil, keyringFake)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, d, ""), d.Sessions
 }
 
 func authedRequest(t *testing.T, sessions *session.Store, method, target string) *http.Request {
@@ -329,11 +341,7 @@ func TestServesLocalAvatarFiles(t *testing.T) {
 	dir := t.TempDir()
 	require.NoError(t, os.WriteFile(filepath.Join(dir, "alex.png"), []byte("fake-png-bytes"), 0o644))
 
-	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", PasswordHash: mustHash(t, "555")}})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, nil, nil, registry, sessions, "ru", dir, testLogger())
-	require.NoError(t, err)
+	h := newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, newLocalAuth(t, nil, nil), dir)
 
 	req := httptest.NewRequest(http.MethodGet, "/static/avatars/alex.png", nil)
 	rec := httptest.NewRecorder()
~~~

`internal/webui/webauthn_test.go`:

~~~diff
diff --git a/internal/webui/webauthn_test.go b/internal/webui/webauthn_test.go
--- a/internal/webui/webauthn_test.go
+++ b/internal/webui/webauthn_test.go
@@ -9,20 +9,17 @@ import (
 	"net/http"
 	"net/http/httptest"
 	"testing"
-	"time"
 
 	"github.com/go-webauthn/webauthn/protocol"
 	"github.com/stretchr/testify/require"
 
-	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/session"
-	"github.com/archer-developer/miranda/internal/users"
 	"github.com/archer-developer/miranda/internal/webauthn"
 )
 
 var errBoom = errors.New("boom")
 
-// fakeWebAuthnService implements WebAuthnService with canned
+// fakeWebAuthnService implements authlocal.WebAuthn with canned
 // results/errors, recording the arguments each method was called with so
 // tests can assert the handlers wire request data through correctly.
 type fakeWebAuthnService struct {
@@ -105,8 +102,9 @@ func (f *fakeWebAuthnService) FinishKeyProbe(ctx context.Context, username, cere
 	return f.probeCredentialID, f.probePRFOutput, f.probeFinishErr
 }
 
-// fakeKeyringService implements KeyringService with canned errors,
-// recording the arguments each method was called with.
+// fakeKeyringService implements authlocal.Keyring with canned errors,
+// recording the arguments each method was called with. Get always reports
+// the key locked.
 type fakeKeyringService struct {
 	unlockPasswordErr error
 	unlockPRFErr      error
@@ -142,42 +140,32 @@ func (f *fakeKeyringService) Lock(username string) {
 	f.gotLockUsername = username
 }
 
+func (f *fakeKeyringService) Get(string) ([]byte, bool) {
+	return nil, false
+}
+
 func (f *fakeKeyringService) RemoveSlotForCredential(ctx context.Context, username string, credentialID []byte) error {
 	f.gotRemoveSlotUsername, f.gotRemoveSlotCredentialID = username, credentialID
 	return f.removeSlotErr
 }
 
 // newTestHandlerWithWebAuthn builds a Handler with passkeys enabled (a
-// fakeWebAuthnService), one configured user ("alex"/"555"), and returns the
-// handler, its session store, and the fake so tests can set canned
-// responses and assert on recorded calls.
+// fakeWebAuthnService behind the local auth implementation), one configured
+// user ("alex"/"555"), and returns the handler and its session store; the
+// test keeps the fake to set canned responses and assert on recorded calls.
 func newTestHandlerWithWebAuthn(t *testing.T, fake *fakeWebAuthnService) (*Handler, *session.Store) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, fake, nil, nil, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions
+	d := newLocalAuth(t, fake, nil)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, d, ""), d.Sessions
 }
 
-// newTestHandlerWithWebAuthnAndKeyring is newTestHandlerWithWebAuthn plus a
-// fakeKeyringService, for tests covering the login/logout/registration
-// hooks that unlock/lock/add a wrapped-key slot.
+// newTestHandlerWithWebAuthnAndKeyring is newTestHandlerWithWebAuthn with a
+// caller-supplied fakeKeyringService, for tests covering the
+// login/logout/registration hooks that unlock/lock/add a wrapped-key slot.
 func newTestHandlerWithWebAuthnAndKeyring(t *testing.T, fake *fakeWebAuthnService, keyringFake *fakeKeyringService) (*Handler, *session.Store) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, fake, nil, keyringFake, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions
+	d := newLocalAuth(t, fake, keyringFake)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, d, ""), d.Sessions
 }
 
 func TestWebAuthnRoutes_NotRegisteredWhenServiceIsNil(t *testing.T) {
@@ -415,20 +403,6 @@ func TestHandleWebAuthnDeleteCredential_RemovesOrphanedKeyringSlot(t *testing.T)
 	require.Equal(t, rawID, keyringFake.gotRemoveSlotCredentialID)
 }
 
-func TestWebAuthnProbeRoutes_NotRegisteredWithoutKeyring(t *testing.T) {
-	fake := &fakeWebAuthnService{}
-	h, sessions := newTestHandlerWithWebAuthn(t, fake) // webauthn set, keyring nil
-
-	token, err := sessions.Create("alex")
-	require.NoError(t, err)
-	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/register/probe-begin", bytes.NewReader([]byte(`{"credentialId":"abc"}`)))
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
-	rec := httptest.NewRecorder()
-	h.ServeHTTP(rec, req)
-
-	require.Equal(t, http.StatusNotFound, rec.Code, "the probe routes only make sense when there's a keyring to hand PRF output to")
-}
-
 func TestHandleWebAuthnRegisterProbeBegin_ReturnsAssertionForRequestedCredential(t *testing.T) {
 	rawID := []byte{9, 9, 9}
 	fake := &fakeWebAuthnService{probeAssertion: &protocol.CredentialAssertion{}}
~~~

`internal/webui/notifications_test.go`:

~~~diff
diff --git a/internal/webui/notifications_test.go b/internal/webui/notifications_test.go
--- a/internal/webui/notifications_test.go
+++ b/internal/webui/notifications_test.go
@@ -7,14 +7,11 @@ import (
 	"net/http"
 	"net/http/httptest"
 	"testing"
-	"time"
 
 	"github.com/stretchr/testify/require"
 
-	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/notify"
 	"github.com/archer-developer/miranda/internal/session"
-	"github.com/archer-developer/miranda/internal/users"
 )
 
 // fakeNotify implements Notify with canned results/errors, recording the
@@ -73,15 +70,8 @@ func (f *fakeNotify) VAPIDPublicKey() string { return f.vapidKey }
 // responses and assert on recorded calls.
 func newTestHandlerWithNotify(t *testing.T, fake *fakeNotify) (*Handler, *session.Store) {
 	t.Helper()
-	registry, err := users.NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"},
-	})
-	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
-
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, fake, nil, registry, sessions, "ru", "", testLogger())
-	require.NoError(t, err)
-	return h, sessions
+	d := newLocalAuth(t, nil, nil)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, fake, d, ""), d.Sessions
 }
 
 func TestNotificationRoutes_NotRegisteredWhenServiceIsNil(t *testing.T) {
~~~

`internal/webui/characterization_test.go` (constructor only — no assertion changes):

~~~diff
diff --git a/internal/webui/characterization_test.go b/internal/webui/characterization_test.go
--- a/internal/webui/characterization_test.go
+++ b/internal/webui/characterization_test.go
@@ -23,6 +23,7 @@ import (
 
 	"github.com/stretchr/testify/require"
 
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/keyring"
 	"github.com/archer-developer/miranda/internal/session"
@@ -78,11 +79,19 @@ func newCharStack(t *testing.T, ttl time.Duration, passkeys bool) *charStack {
 	wa, err := webauthn.NewService(charRPID, "Miranda Test", []string{charOrigin}, waStore, webauthn.NewCeremonyStore(time.Minute), registry)
 	require.NoError(t, err)
 
-	var waForHandler WebAuthnService // a true nil interface when disabled
-	if passkeys {
-		waForHandler = wa
+	d := authlocal.Deps{
+		Users:     registry,
+		Passwords: authlocal.NewPasswords(cfgs),
+		Sessions:  sessions,
+		Keyring:   kr,
+		Logger:    testLogger(),
 	}
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, waForHandler, nil, kr, registry, sessions, "ru", "", testLogger())
+	if passkeys { // left a nil interface when disabled
+		d.WebAuthn = wa
+	}
+	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil,
+		authlocal.NewAuthenticator(d), authlocal.NewSessionValidator(sessions, registry, kr), authlocal.NewPasskeys(d),
+		registry, "ru", "", testLogger())
 	require.NoError(t, err)
 	return &charStack{handler: h, sessions: sessions, keyring: kr, krStore: krStore, webauthn: wa, waStore: waStore}
 }
~~~

- [ ] **Step 3: Rewrite the handlers**

`internal/webui/auth.go`:

```go
package webui

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/users"
)

type ctxKey int

const userCtxKey ctxKey = iota

// requireAuth gates an HTML page: unauthenticated requests are redirected
// to the login page.
func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := h.authenticatedUser(r)
		if err != nil {
			if sessionCheckFailed(w, err) {
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, user)))
	})
}

// requireAuthAPI gates a JSON endpoint: unauthenticated requests get a 401
// instead of a redirect, since the caller here is fetch(), not a browser
// navigation.
func (h *Handler) requireAuthAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := h.authenticatedUser(r)
		if err != nil {
			if sessionCheckFailed(w, err) {
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, user)))
	})
}

// errAuthUnavailableText is the body of every 502 the web UI answers when
// the auth backend couldn't give an answer.
const errAuthUnavailableText = "auth service unavailable"

// sessionCheckFailed answers 502 and reports true when a session check
// failed with anything but ErrInvalidSession: ErrUnavailable, ErrInternal,
// ErrRateLimited or any other error means the session's state is unknown
// (extraction plan §4.4). Never a 401 or a redirect, which auth-fetch.js
// treats as "logged out", so an outage doesn't throw every user back to the
// login page. The local implementation only ever returns ErrInvalidSession.
func sessionCheckFailed(w http.ResponseWriter, err error) bool {
	if errors.Is(err, auth.ErrInvalidSession) {
		return false
	}
	http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
	return true
}

// authUnavailable answers 502 and reports true when err is ErrUnavailable:
// the auth backend couldn't be reached. Used where every other error has
// its own answer (the login and passkey endpoints).
func authUnavailable(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, auth.ErrUnavailable) {
		return false
	}
	http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
	return true
}

// passkeysEnabled asks the Authenticator whether passkeys are on. It is
// asked whenever it is needed, never once at start-up, so an auth outage
// while Miranda starts doesn't break the web UI; the remote implementation
// may cache GET /v1/info itself (Plan C).
func (h *Handler) passkeysEnabled(ctx context.Context) (bool, error) {
	info, err := h.authn.Info(ctx)
	if err != nil {
		return false, err
	}
	return info.WebAuthnEnabled, nil
}

// requirePasskeys gates every /api/webauthn/* route on Info: 404
// WEBAUTHN_DISABLED while passkeys are off (the routes were never
// registered before, also a 404), 502 when Info fails. It runs before the
// session check, so a disabled route is a 404 for everyone.
func (h *Handler) requirePasskeys(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enabled, err := h.passkeysEnabled(r.Context())
		if err != nil {
			h.logger.Warn("auth: info failed", "error", err)
			http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
			return
		}
		if !enabled {
			http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleSessionCheck is a deliberately trivial authenticated GET —
// requireAuthAPI does all the actual work — that reconnecting-ws.js pings
// after a WebSocket close. A WS handshake the server rejected for a dead
// session (see internal/httpapi/server.go's authorize()) surfaces to the
// browser as a generic, reason-less close (browsers don't expose the HTTP
// status a rejected Upgrade request got); this endpoint gives that dead-end
// a way back into the ordinary fetch()-based 401/403 handling in
// auth-fetch.js instead of retrying the WS forever with no explanation.
func (h *Handler) handleSessionCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// authenticatedUser validates the session cookie, if any, and resolves it
// to the full User record. A session whose user the registry doesn't know
// is treated as no session (ErrInvalidSession).
func (h *Handler) authenticatedUser(r *http.Request) (users.User, error) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return users.User{}, auth.ErrInvalidSession
	}
	sess, err := h.sessions.Validate(r.Context(), cookie.Value)
	if err != nil {
		return users.User{}, err
	}
	u, ok := h.users.Get(sess.User.Username)
	if !ok {
		return users.User{}, auth.ErrInvalidSession
	}
	return u, nil
}

// currentUser reads the User a requireAuth*/requireAuthAPI middleware
// already resolved and stashed in the request context.
func currentUser(r *http.Request) *users.User {
	u, ok := r.Context().Value(userCtxKey).(users.User)
	if !ok {
		return nil
	}
	return &u
}

func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if _, err := h.authenticatedUser(r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	passkeys, err := h.passkeysEnabled(r.Context())
	if err != nil {
		h.logger.Warn("auth: info failed", "error", err)
		http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
		return
	}

	lang := h.resolveLanguage(r, nil)
	strings := localizedStrings(lang)
	data := loginPageData{
		Lang:            lang,
		Strings:         strings,
		StringsJSON:     stringsJSON(strings),
		Error:           r.URL.Query().Get("error") == "1",
		Unavailable:     r.URL.Query().Get("error") == "unavailable",
		Expired:         r.URL.Query().Get("expired") == "1",
		Languages:       languageOptions(lang),
		WebAuthnEnabled: passkeys,
		AssetVersion:    h.assetVersion,
	}

	// no-store: same reasoning as handleIndex — the login page is just as
	// valid a PWA entry point (see login.html's manifest link) and must
	// never be served stale from cache either.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.loginTmpl.Execute(w, data)
}

// handleLoginSubmit logs in with the password form. The Authenticator
// verifies the password, unlocks the user's key best-effort (a keyring
// failure never fails a login) and creates the session. An unreachable auth
// backend redirects back with ?error=unavailable ("auth service
// unavailable", never the wrong-password message); any other failure with
// ?error=1.
func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}

	sess, err := h.authn.LoginPassword(r.Context(), r.FormValue("username"), r.FormValue("password"))
	if errors.Is(err, auth.ErrUnavailable) {
		h.logger.Warn("auth: password login failed, auth service unavailable", "error", err)
		http.Redirect(w, r, "/login?error=unavailable", http.StatusSeeOther)
		return
	}
	if err != nil {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}
	user, ok := h.users.Get(sess.User.Username)
	if !ok {
		h.dropOrphanSession(r.Context(), sess)
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}

	h.setSessionCookie(w, r, user, sess)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// dropOrphanSession logs out a session the auth backend issued for a user
// Miranda's registry doesn't know (a config mismatch; extraction plan
// §5.2), so no session, and no unlocked key, is left behind that nothing
// uses. Unreachable with the local implementation, which only knows
// registry users.
func (h *Handler) dropOrphanSession(ctx context.Context, sess auth.Session) {
	h.logger.Warn("auth: login for a user missing from users.yaml, session dropped", "username", sess.User.Username)
	if err := h.authn.Logout(ctx, sess.Token); err != nil {
		h.logger.Warn("auth: dropping orphan session failed", "username", sess.User.Username, "error", err)
	}
}

// setSessionCookie sets the session cookie — the final step shared by
// every login method (password form, WebAuthn — see webauthn.go's
// login/finish handler), so the two auth paths can never drift apart on
// cookie attributes or first-login language adoption.
func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, user users.User, sess auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    sess.Token,
		Path:     "/",
		HttpOnly: true,
		// Lax rather than Strict: still blocks the cookie on cross-site POSTs
		// (the CSRF-relevant case) while allowing normal top-level navigation
		// to work. No separate CSRF token — this is a small home-LAN
		// dashboard, not a multi-tenant public service.
		SameSite: http.SameSiteLaxMode,
		MaxAge:   cookieMaxAge(sess.ExpiresAt),
	})

	// First login this session: adopt the account's preferred language if
	// nothing's been explicitly chosen via the switcher yet.
	if user.Language != "" {
		if _, err := r.Cookie(langCookieName); err != nil {
			setLangCookie(w, user.Language)
		}
	}
}

// cookieMaxAge is the cookie lifetime in whole seconds until expiresAt,
// rounded up: a session issued with a 30-day TTL gets exactly 30 days, as
// it did when Max-Age was the store's TTL. A session that has already
// expired gets -1 (Max-Age=0, delete the cookie): 0 would mean no Max-Age
// at all, a cookie that lives until the browser closes.
func cookieMaxAge(expiresAt time.Time) int {
	n := int(math.Ceil(time.Until(expiresAt).Seconds()))
	if n <= 0 {
		return -1
	}
	return n
}

// handleLogout ends the session and clears the cookie. If the auth backend
// couldn't end it (any error but ErrInvalidSession, which means there is
// nothing left to end), the session may still be live: answer 502 and keep
// the cookie, so the user can try again instead of believing they are
// logged out.
func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieName); err == nil {
		// Logout also locks the user's master key (see
		// authlocal.Authenticator.Logout for the exact rule).
		if err := h.authn.Logout(r.Context(), cookie.Value); err != nil && !errors.Is(err, auth.ErrInvalidSession) {
			h.logger.Warn("auth: logout failed, session kept", "error", err)
			http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
```

`internal/webui/webauthn.go`:

```go
package webui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/archer-developer/miranda/internal/auth"
)

// passkeyAuthError answers the two auth-seam errors every passkey endpoint
// shares — ErrUnavailable (502, see authUnavailable) and ErrInvalidSession
// (401: the session died between the middleware and this call) — and
// reports whether it did.
func passkeyAuthError(w http.ResponseWriter, err error) bool {
	if authUnavailable(w, err) {
		return true
	}
	if errors.Is(err, auth.ErrInvalidSession) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return true
	}
	return false
}

// cookieToken reads the session cookie requireAuthAPI already validated.
func cookieToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	return cookie.Value, true
}

// writeRawJSON writes an already-encoded JSON value exactly as writeJSON's
// json.Encoder would have: the bytes, then a newline.
func writeRawJSON(w http.ResponseWriter, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
	_, _ = w.Write([]byte("\n"))
}

// handleWebAuthnRegisterBegin starts an "add a passkey" ceremony for the
// logged-in user, from the profile screen. The ceremony is keyed by the
// caller's own session token, so no separate ceremony id round-trips to the
// client the way login's does (see handleWebAuthnLoginBegin).
func (h *Handler) handleWebAuthnRegisterBegin(w http.ResponseWriter, r *http.Request) {
	token, ok := cookieToken(w, r)
	if !ok {
		return
	}

	options, err := h.passkeys.BeginRegistration(r.Context(), token)
	if err != nil {
		if passkeyAuthError(w, err) {
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeRawJSON(w, options)
}

// webauthnRegisterFinishRequest is the browser's PublicKeyCredential JSON
// from navigator.credentials.create(), plus one sibling field this
// endpoint needs and the WebAuthn spec doesn't define. Only Nickname is
// read here — the whole body is passed on as the credential.
type webauthnRegisterFinishRequest struct {
	Nickname string `json:"nickname"`
}

// handleWebAuthnRegisterFinish completes a passkey registration ceremony.
func (h *Handler) handleWebAuthnRegisterFinish(w http.ResponseWriter, r *http.Request) {
	token, ok := cookieToken(w, r)
	if !ok {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	var req webauthnRegisterFinishRequest
	_ = json.Unmarshal(body, &req) // nickname is optional; malformed JSON surfaces below anyway

	info, err := h.passkeys.FinishRegistration(r.Context(), token, body, req.Nickname)
	if err != nil {
		if passkeyAuthError(w, err) {
			return
		}
		h.logger.Warn("webauthn: registration failed",
			"error", err, "username", currentUser(r).Username, "remote_addr", r.RemoteAddr, "user_agent", r.UserAgent())
		http.Error(w, "registration failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, info)
}

// handleWebAuthnLoginBegin starts a passwordless, usernameless login
// ceremony for the login page's biometric button. Unauthenticated by
// design — this *is* the login mechanism.
func (h *Handler) handleWebAuthnLoginBegin(w http.ResponseWriter, r *http.Request) {
	ceremony, err := h.authn.BeginPasskeyLogin(r.Context())
	if err == nil {
		var body []byte
		if body, err = withCeremonyID(ceremony.ID, ceremony.Options); err == nil {
			writeRawJSON(w, body)
			return
		}
	}
	if authUnavailable(w, err) {
		return
	}
	h.logger.Warn("webauthn: discoverable login begin failed",
		"error", err, "remote_addr", r.RemoteAddr, "user_agent", r.UserAgent())
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// withCeremonyID puts the ceremony id the client must echo back on finish
// in front of the standard assertion options, at the top level (so the
// browser's navigator.credentials.get() can use the JSON as-is):
// {"ceremonyId":"...","publicKey":{...}}. These are the exact bytes the
// handler encoded before options became raw JSON.
func withCeremonyID(ceremonyID string, options json.RawMessage) ([]byte, error) {
	id, err := json.Marshal(ceremonyID)
	if err != nil {
		return nil, err
	}
	obj := bytes.TrimSpace(options)
	if len(obj) == 0 || bytes.Equal(obj, []byte("null")) {
		obj = []byte("{}")
	}
	if obj[0] != '{' {
		return nil, fmt.Errorf("webui: login options are not a JSON object")
	}
	rest := bytes.TrimSpace(obj[1:])

	out := append([]byte(`{"ceremonyId":`), id...)
	if len(rest) > 0 && rest[0] != '}' {
		out = append(out, ',')
	}
	out = append(out, rest...)
	if !json.Valid(out) {
		return nil, fmt.Errorf("webui: login options are not valid JSON")
	}
	return out, nil
}

// handleWebAuthnLoginFinish completes a passwordless login ceremony and, on
// success, sets the session cookie exactly like password login does (see
// auth.go's setSessionCookie). The body is the browser's
// PublicKeyCredential JSON with a sibling ceremonyId; it is passed on whole.
func (h *Handler) handleWebAuthnLoginFinish(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	var req struct {
		CeremonyID string `json:"ceremonyId"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.CeremonyID == "" {
		http.Error(w, "missing ceremonyId", http.StatusBadRequest)
		return
	}

	sess, err := h.authn.FinishPasskeyLogin(r.Context(), req.CeremonyID, body)
	if err != nil {
		if authUnavailable(w, err) {
			return
		}
		if errors.Is(err, auth.ErrInternal) {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		// The client only ever shows a generic "biometric sign-in failed"
		// message (see login.js) — this is the only place the actual
		// failure reason (which credential, which validation step) is
		// visible at all, which matters a lot for a ceremony this hard to
		// reproduce from a desk (it depends on a specific phone's
		// authenticator/OS behavior, e.g. Android's Google Password
		// Manager — see webauthn.Store.ReconcileFlags for one such quirk
		// already worked around).
		h.logger.Warn("webauthn: discoverable login failed",
			"error", err, "remote_addr", r.RemoteAddr, "user_agent", r.UserAgent())
		http.Error(w, "login failed: "+err.Error(), http.StatusUnauthorized)
		return
	}

	user, ok := h.users.Get(sess.User.Username)
	if !ok {
		h.dropOrphanSession(r.Context(), sess)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.setSessionCookie(w, r, user, sess)
	writeJSON(w, map[string]string{"redirect": "/"})
}

// handleWebAuthnListCredentials lists the logged-in user's registered
// passkeys for the profile screen's "manage passkeys" section, as a bare
// JSON array (null when there are none).
func (h *Handler) handleWebAuthnListCredentials(w http.ResponseWriter, r *http.Request) {
	token, ok := cookieToken(w, r)
	if !ok {
		return
	}
	list, err := h.passkeys.ListCredentials(r.Context(), token)
	if err != nil {
		if passkeyAuthError(w, err) {
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}

// handleWebAuthnDeleteCredential removes one of the logged-in user's own
// passkeys, and its key slot. The PasskeyService scopes the delete to the
// session's user, so a guessed id can never remove another account's
// credential.
func (h *Handler) handleWebAuthnDeleteCredential(w http.ResponseWriter, r *http.Request) {
	id, err := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid credential id", http.StatusBadRequest)
		return
	}
	token, ok := cookieToken(w, r)
	if !ok {
		return
	}

	if err := h.passkeys.DeleteCredential(r.Context(), token, id); err != nil {
		if passkeyAuthError(w, err) {
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// webauthnProbeRequest carries which credential a probe ceremony targets —
// the request body for probe-begin, and one sibling field alongside the
// full navigator.credentials.get() response for probe-finish, same
// convention as webauthnRegisterFinishRequest's nickname field.
type webauthnProbeRequest struct {
	CredentialID string `json:"credentialId"` // base64url, matches CredentialInfo.ID
}

// parseProbeRequest reads and validates the request body shared by
// handleWebAuthnRegisterProbeBegin/Finish: the session token (ceremonies
// are keyed by it, same as registration), the raw body (probe-finish
// passes it on whole) and the decoded credentialId. Writes the appropriate
// HTTP error and returns ok=false on any failure — callers should return
// immediately in that case.
func (h *Handler) parseProbeRequest(w http.ResponseWriter, r *http.Request) (token string, body, credentialID []byte, ok bool) {
	token, ok = cookieToken(w, r)
	if !ok {
		return "", nil, nil, false
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return "", nil, nil, false
	}
	var req webauthnProbeRequest
	if err := json.Unmarshal(body, &req); err != nil || req.CredentialID == "" {
		http.Error(w, "missing credentialId", http.StatusBadRequest)
		return "", nil, nil, false
	}
	credentialID, err = base64.RawURLEncoding.DecodeString(req.CredentialID)
	if err != nil {
		http.Error(w, "invalid credentialId", http.StatusBadRequest)
		return "", nil, nil, false
	}
	return token, body, credentialID, true
}

// handleWebAuthnRegisterProbeBegin starts the follow-up assertion ceremony
// (see internal/webauthn.Service.BeginKeyProbe) that captures a
// just-registered passkey's PRF output, since registration alone doesn't
// reliably return it across every browser/authenticator. Called by
// webauthn.js's registerPasskey() immediately after register/finish
// succeeds — a failure here must never be treated as the passkey
// registration itself failing (see handleWebAuthnRegisterProbeFinish).
func (h *Handler) handleWebAuthnRegisterProbeBegin(w http.ResponseWriter, r *http.Request) {
	token, _, credentialID, ok := h.parseProbeRequest(w, r)
	if !ok {
		return
	}

	options, err := h.passkeys.BeginProbe(r.Context(), token, credentialID)
	if err != nil {
		if passkeyAuthError(w, err) {
			return
		}
		h.logger.Warn("webauthn: begin key probe failed", "username", currentUser(r).Username, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeRawJSON(w, options)
}

// handleWebAuthnRegisterProbeFinish completes the probe ceremony, which
// wraps the user's key under the passkey's PRF output. Any failure here —
// the ceremony itself, no PRF output, or a key that isn't unlocked — is
// reported to the client so the profile screen can say "this passkey works
// for login, but not for encrypted-data unlock," but is deliberately never
// surfaced as the passkey registration having failed; that already
// succeeded before this ever ran.
//
// The key slot is bound to the credential id the assertion was verified
// against, never the credentialId this request's body claims.
func (h *Handler) handleWebAuthnRegisterProbeFinish(w http.ResponseWriter, r *http.Request) {
	token, body, _, ok := h.parseProbeRequest(w, r)
	if !ok {
		return
	}

	err := h.passkeys.FinishProbe(r.Context(), token, body)
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if passkeyAuthError(w, err) {
		return
	}
	username := currentUser(r).Username
	switch {
	case errors.Is(err, auth.ErrNoPRF):
		http.Error(w, "authenticator did not return a prf result", http.StatusUnprocessableEntity)
	case errors.Is(err, auth.ErrSlotFailed):
		h.logger.Warn("keyring: add passkey slot failed", "username", username, "error", err)
		http.Error(w, "add passkey slot failed: "+err.Error(), http.StatusConflict)
	default:
		h.logger.Warn("webauthn: finish key probe failed", "username", username, "error", err)
		http.Error(w, "key probe failed: "+err.Error(), http.StatusBadRequest)
	}
}
```

- [ ] **Step 4: Change `New`**

~~~diff
diff --git a/internal/webui/webui.go b/internal/webui/webui.go
--- a/internal/webui/webui.go
+++ b/internal/webui/webui.go
@@ -26,14 +26,11 @@ import (
 	texttemplate "text/template"
 	"time"
 
-	"github.com/go-webauthn/webauthn/protocol"
-
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/notify"
 	"github.com/archer-developer/miranda/internal/replyformat"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
-	"github.com/archer-developer/miranda/internal/webauthn"
 )
 
 //go:embed templates/index.html templates/login.html templates/manifest.webmanifest
@@ -68,29 +65,10 @@ type TurnTracker interface {
 	TurnStatus(userID string) (inProgress bool, startedAt time.Time)
 }
 
-// WebAuthnService is the subset of *webauthn.Service the dashboard needs
-// for passkey registration/login/management. A nil WebAuthnService passed
-// to New disables the feature entirely — see New's doc comment.
-type WebAuthnService interface {
-	BeginRegistration(ctx context.Context, username, ceremonyKey string) (*protocol.CredentialCreation, error)
-	FinishRegistration(ctx context.Context, username, ceremonyKey, nickname string, body []byte) (webauthn.CredentialInfo, error)
-	BeginDiscoverableLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error)
-	FinishDiscoverableLogin(ctx context.Context, ceremonyID string, body []byte) (username string, credentialID, prfOutput []byte, err error)
-	ListCredentials(ctx context.Context, username string) ([]webauthn.CredentialInfo, error)
-	DeleteCredential(ctx context.Context, username string, credentialID []byte) error
-	// BeginKeyProbe/FinishKeyProbe run a follow-up assertion ceremony scoped
-	// to one just-registered credential, so a KeyringService (below) can
-	// capture its PRF output right after registration — see
-	// internal/webauthn.Service.BeginKeyProbe's doc comment.
-	BeginKeyProbe(ctx context.Context, username, ceremonyKey string, credentialID []byte) (*protocol.CredentialAssertion, error)
-	FinishKeyProbe(ctx context.Context, username, ceremonyKey string, body []byte) (credentialID, prfOutput []byte, err error)
-}
-
 // Notify is the subset of *notify.Service the dashboard needs for the
 // bell/notifications screen and the optional Web Push subscribe/unsubscribe
 // endpoints. A nil Notify passed to New disables every /api/notifications
-// and /api/push/* route entirely — see New's doc comment, mirroring
-// WebAuthnService's nil-disables convention.
+// and /api/push/* route entirely — see New's doc comment.
 type Notify interface {
 	ListForUser(ctx context.Context, userID string, limit int) ([]notify.Notification, error)
 	UnreadCount(ctx context.Context, userID string) (int, error)
@@ -105,22 +83,6 @@ type Notify interface {
 	VAPIDPublicKey() string
 }
 
-// KeyringService is the subset of *keyring.Service the dashboard needs to
-// unlock/lock a user's master key around login/logout, and to add a newly
-// registered passkey's wrapped-key slot — see internal/keyring and
-// docs/encryption.md for the full design. The keyring has no config
-// toggle — cmd/miranda always passes a real one — so a nil KeyringService
-// here only ever happens in tests that don't exercise it: login/logout
-// simply skip these calls, and the passkey registration flow skips its
-// PRF probe follow-up too.
-type KeyringService interface {
-	UnlockWithPassword(ctx context.Context, username, password string) error
-	UnlockWithPRF(ctx context.Context, username string, credentialID, prfOutput []byte) error
-	AddPasskeySlot(ctx context.Context, username string, credentialID, prfOutput []byte) error
-	Lock(username string)
-	RemoveSlotForCredential(ctx context.Context, username string, credentialID []byte) error
-}
-
 // Handler serves the dashboard page, its static assets, the auth flow, the
 // dialog history JSON API, the current user's memory file API, and
 // (optionally) passkey registration/login.
@@ -132,11 +94,11 @@ type Handler struct {
 	history         History
 	memory          Memory
 	turns           TurnTracker
-	webauthn        WebAuthnService // nil disables passkey login/registration entirely
-	notify          Notify          // nil disables /api/notifications and /api/push/* entirely
-	keyring         KeyringService  // nil only in tests — cmd/miranda always passes a real one
+	notify          Notify // nil disables /api/notifications and /api/push/* entirely
+	authn           auth.Authenticator
+	sessions        auth.SessionValidator
+	passkeys        auth.PasskeyService
 	users           *users.Registry
-	sessions        *session.Store
 	defaultLanguage string
 	avatarsDir      string // see New's doc comment; "" disables avatar upload/serving entirely
 	assetVersion    string // see staticAssetVersion; templates embed this in /static/v<version>/ URLs
@@ -175,19 +137,22 @@ func staticAssetVersion(fsys fs.FS) (string, error) {
 	return hex.EncodeToString(h.Sum(nil))[:12], nil
 }
 
-// New builds a Handler. usersRegistry and sessions back the mandatory login
-// flow (see auth.go) — with an empty usersRegistry, nobody can log in and
-// the dashboard is unreachable, which is the intended fail-closed state
-// rather than a bug to work around. avatarsDir, if non-empty, is served at
-// /static/avatars/ for UserConfig.Avatar values that name a local file
-// rather than an http(s) URL. webauthnSvc may be nil (config.WebAuthnConfig.Enabled
-// false, the default) — in that case the six /api/webauthn/* routes are
-// never registered at all, and the frontend's own capability check
-// (window.PublicKeyCredential) keeps the passkey UI hidden; nothing in this
-// package needs a separate "is it enabled" branch beyond this one nil check.
-// keyringSvc may independently be nil in tests that don't exercise it — see
-// KeyringService's doc comment.
-func New(h History, mem Memory, turns TurnTracker, webauthnSvc WebAuthnService, notifySvc Notify, keyringSvc KeyringService, usersRegistry *users.Registry, sessions *session.Store, defaultLanguage, avatarsDir string, logger *slog.Logger) (*Handler, error) {
+// New builds a Handler. authn, sessions and passkeys (internal/auth) back
+// the mandatory login flow (see auth.go) and passkey management (see
+// webauthn.go); usersRegistry resolves a session's username to the full
+// account — with an empty registry, nobody can log in and the dashboard is
+// unreachable, which is the intended fail-closed state rather than a bug to
+// work around. avatarsDir, if non-empty, is served at /static/avatars/ for
+// UserConfig.Avatar values that name a local file rather than an http(s)
+// URL.
+//
+// New never calls the auth backend, so an auth outage while Miranda starts
+// doesn't stop the web UI. Whether passkeys are on is asked per request
+// (authn.Info): with passkeys disabled (config.WebAuthnConfig.Enabled
+// false, the default) the eight /api/webauthn/* routes answer 404
+// WEBAUTHN_DISABLED and the templates hide the passkey UI; when Info fails
+// they answer 502.
+func New(h History, mem Memory, turns TurnTracker, notifySvc Notify, authn auth.Authenticator, sessions auth.SessionValidator, passkeys auth.PasskeyService, usersRegistry *users.Registry, defaultLanguage, avatarsDir string, logger *slog.Logger) (*Handler, error) {
 	indexTmpl, err := template.ParseFS(templatesFS, "templates/index.html")
 	if err != nil {
 		return nil, fmt.Errorf("webui: parse index template: %w", err)
@@ -212,11 +177,11 @@ func New(h History, mem Memory, turns TurnTracker, webauthnSvc WebAuthnService,
 		history:         h,
 		memory:          mem,
 		turns:           turns,
-		webauthn:        webauthnSvc,
 		notify:          notifySvc,
-		keyring:         keyringSvc,
-		users:           usersRegistry,
+		authn:           authn,
 		sessions:        sessions,
+		passkeys:        passkeys,
+		users:           usersRegistry,
 		defaultLanguage: defaultLanguage,
 		avatarsDir:      avatarsDir,
 		assetVersion:    assetVersion,
@@ -267,29 +232,23 @@ func New(h History, mem Memory, turns TurnTracker, webauthnSvc WebAuthnService,
 		mux.Handle("POST /api/profile/avatar", handler.requireAuthAPI(http.HandlerFunc(handler.handlePostAvatar)))
 	}
 
-	if webauthnSvc != nil {
-		// Registration/management require being logged in already (adding a
-		// passkey from the profile screen); login is of course the one pair
-		// that must be reachable while unauthenticated — it *is* a login
-		// mechanism.
-		mux.Handle("POST /api/webauthn/register/begin", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnRegisterBegin)))
-		mux.Handle("POST /api/webauthn/register/finish", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnRegisterFinish)))
-		mux.HandleFunc("POST /api/webauthn/login/begin", handler.handleWebAuthnLoginBegin)
-		mux.HandleFunc("POST /api/webauthn/login/finish", handler.handleWebAuthnLoginFinish)
-		mux.Handle("GET /api/webauthn/credentials", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnListCredentials)))
-		mux.Handle("DELETE /api/webauthn/credentials/{id}", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnDeleteCredential)))
-		if keyringSvc != nil {
-			// The PRF-capture follow-up ceremony (see
-			// internal/webauthn.Service.BeginKeyProbe) only makes sense when
-			// there's a KeyringService to hand its output to — with
-			// webauthnSvc set but keyringSvc nil (passkeys enabled, data
-			// encryption not), registration completes without ever running
-			// this pair, same as if the credential's authenticator simply
-			// didn't support PRF.
-			mux.Handle("POST /api/webauthn/register/probe-begin", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnRegisterProbeBegin)))
-			mux.Handle("POST /api/webauthn/register/probe-finish", handler.requireAuthAPI(http.HandlerFunc(handler.handleWebAuthnRegisterProbeFinish)))
-		}
+	// Registration/management require being logged in already (adding a
+	// passkey from the profile screen); login is of course the one pair
+	// that must be reachable while unauthenticated — it *is* a login
+	// mechanism. The probe pair is the PRF-capture follow-up ceremony (see
+	// internal/webauthn.Service.BeginKeyProbe). Every route is registered
+	// always and gated per request by requirePasskeys (auth Info).
+	passkeyAPI := func(next http.HandlerFunc) http.Handler {
+		return handler.requirePasskeys(handler.requireAuthAPI(next))
 	}
+	mux.Handle("POST /api/webauthn/register/begin", passkeyAPI(handler.handleWebAuthnRegisterBegin))
+	mux.Handle("POST /api/webauthn/register/finish", passkeyAPI(handler.handleWebAuthnRegisterFinish))
+	mux.Handle("POST /api/webauthn/login/begin", handler.requirePasskeys(http.HandlerFunc(handler.handleWebAuthnLoginBegin)))
+	mux.Handle("POST /api/webauthn/login/finish", handler.requirePasskeys(http.HandlerFunc(handler.handleWebAuthnLoginFinish)))
+	mux.Handle("GET /api/webauthn/credentials", passkeyAPI(handler.handleWebAuthnListCredentials))
+	mux.Handle("DELETE /api/webauthn/credentials/{id}", passkeyAPI(handler.handleWebAuthnDeleteCredential))
+	mux.Handle("POST /api/webauthn/register/probe-begin", passkeyAPI(handler.handleWebAuthnRegisterProbeBegin))
+	mux.Handle("POST /api/webauthn/register/probe-finish", passkeyAPI(handler.handleWebAuthnRegisterProbeFinish))
 
 	if notifySvc != nil {
 		mux.Handle("GET /api/notifications", handler.requireAuthAPI(http.HandlerFunc(handler.handleGetNotifications)))
@@ -364,6 +323,12 @@ func (h *Handler) handleManifest(w http.ResponseWriter, r *http.Request) {
 }
 
 func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request) {
+	passkeys, err := h.passkeysEnabled(r.Context())
+	if err != nil {
+		h.logger.Warn("auth: info failed", "error", err)
+		http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
+		return
+	}
 	user := currentUser(r)
 	lang := h.resolveLanguage(r, user)
 	strings := localizedStrings(lang)
@@ -376,7 +341,7 @@ func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request) {
 		User:            userView,
 		UserJSON:        toJSON(userView),
 		Languages:       languageOptions(lang),
-		WebAuthnEnabled: h.webauthn != nil,
+		WebAuthnEnabled: passkeys,
 		NotifyEnabled:   h.notify != nil,
 		PushEnabled:     h.notify != nil && h.notify.WebPushEnabled(),
 		AssetVersion:    h.assetVersion,
~~~

- [ ] **Step 5: The "auth service unavailable" login message**

The login view gets an `Unavailable` flag, the template a third alert branch, each locale the `login_unavailable` string, and the passkey button's error handler a `502` branch:

~~~diff
diff --git a/internal/webui/i18n/locales/be.json b/internal/webui/i18n/locales/be.json
--- a/internal/webui/i18n/locales/be.json
+++ b/internal/webui/i18n/locales/be.json
@@ -89,6 +89,7 @@
   "login_button": "Увайсці",
   "login_error": "Няправільнае імя карыстальніка або пароль.",
   "login_expired": "Сесія скончылася. Калі ласка, увайдзіце зноў.",
+  "login_unavailable": "Сэрвіс аўтарызацыі недаступны. Паспрабуйце пазней.",
   "login_or_divider": "або",
   "login_biometric_button": "Увайсці па біяметрыі",
   "login_biometric_error": "Не атрымалася ўвайсці па біяметрыі. Паспрабуйце пароль.",
diff --git a/internal/webui/i18n/locales/en.json b/internal/webui/i18n/locales/en.json
--- a/internal/webui/i18n/locales/en.json
+++ b/internal/webui/i18n/locales/en.json
@@ -89,6 +89,7 @@
   "login_button": "Log in",
   "login_error": "Invalid username or password.",
   "login_expired": "Your session has expired. Please log in again.",
+  "login_unavailable": "The sign-in service is unavailable. Try again later.",
   "login_or_divider": "or",
   "login_biometric_button": "Sign in with biometrics",
   "login_biometric_error": "Biometric sign-in failed. Try your password instead.",
diff --git a/internal/webui/i18n/locales/ru.json b/internal/webui/i18n/locales/ru.json
--- a/internal/webui/i18n/locales/ru.json
+++ b/internal/webui/i18n/locales/ru.json
@@ -89,6 +89,7 @@
   "login_button": "Войти",
   "login_error": "Неверное имя пользователя или пароль.",
   "login_expired": "Сессия истекла. Пожалуйста, войдите снова.",
+  "login_unavailable": "Сервис авторизации недоступен. Попробуйте позже.",
   "login_or_divider": "или",
   "login_biometric_button": "Войти по биометрии",
   "login_biometric_error": "Не удалось войти по биометрии. Попробуйте пароль.",
diff --git a/internal/webui/static/js/login.js b/internal/webui/static/js/login.js
--- a/internal/webui/static/js/login.js
+++ b/internal/webui/static/js/login.js
@@ -65,7 +65,11 @@ if (button && isSupported()) {
       location.href = redirect || "/";
     } catch (err) {
       console.error("webauthn: biometric login failed", err);
-      errorEl.textContent = t("login_biometric_error", "Biometric sign-in failed. Try your password instead.");
+      // 502: the auth service couldn't answer, so the passkey itself may
+      // be fine; anything else is the generic biometric failure.
+      errorEl.textContent = err?.status === 502
+        ? t("login_unavailable", "The sign-in service is unavailable. Try again later.")
+        : t("login_biometric_error", "Biometric sign-in failed. Try your password instead.");
       errorEl.classList.remove("hidden");
       button.disabled = false;
     }
diff --git a/internal/webui/static/js/webauthn.js b/internal/webui/static/js/webauthn.js
--- a/internal/webui/static/js/webauthn.js
+++ b/internal/webui/static/js/webauthn.js
@@ -235,11 +235,20 @@ export async function registerPasskey(nickname) {
   return info;
 }
 
+/** An Error carrying the HTTP status that caused it; 502 means the auth
+ * service is unavailable (see login.js). */
+function httpError(message, status) {
+  const err = new Error(`${message}: ${status}`);
+  err.status = status;
+  return err;
+}
+
 /** Drives a passwordless, usernameless login from the login page's
- * biometric button. Resolves to the JSON {redirect} on success. */
+ * biometric button. Resolves to the JSON {redirect} on success; a failed
+ * request rejects with an Error whose .status is the HTTP status. */
 export async function loginWithPasskey() {
   const beginRes = await fetch("/api/webauthn/login/begin", { method: "POST" });
-  if (!beginRes.ok) throw new Error(`begin failed: ${beginRes.status}`);
+  if (!beginRes.ok) throw httpError("begin failed", beginRes.status);
   const options = await beginRes.json();
   const ceremonyId = options.ceremonyId;
   prepareRequestOptions(options.publicKey);
@@ -253,7 +262,7 @@ export async function loginWithPasskey() {
     headers: { "Content-Type": "application/json" },
     body: JSON.stringify(body),
   });
-  if (!finishRes.ok) throw new Error(`login failed: ${finishRes.status}`);
+  if (!finishRes.ok) throw httpError("login failed", finishRes.status);
   rememberPasskeyLogin();
   return finishRes.json();
 }
diff --git a/internal/webui/templates/login.html b/internal/webui/templates/login.html
--- a/internal/webui/templates/login.html
+++ b/internal/webui/templates/login.html
@@ -76,6 +76,14 @@
         <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="13"/><line x1="12" y1="16" x2="12" y2="16.01"/></svg>
         <span>{{.Strings.login_error}}</span>
       </div>
+      {{else if .Unavailable}}
+      <!-- A password login the auth service couldn't answer
+           (?error=unavailable): the password may well be right, so not
+           the wrong-password message. -->
+      <div role="alert" class="mb-5 flex items-start gap-2.5 rounded-lg border border-(--color-danger-border) bg-(--color-danger-bg) px-3.5 py-3 text-sm text-(--color-danger-text)">
+        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="13"/><line x1="12" y1="16" x2="12" y2="16.01"/></svg>
+        <span>{{.Strings.login_unavailable}}</span>
+      </div>
       {{else if .Expired}}
       <!-- Reached via auth-fetch.js's global 401/403 redirect (static/js/auth-fetch.js),
            not a wrong-password submit — same alert box, a message that
diff --git a/internal/webui/view.go b/internal/webui/view.go
--- a/internal/webui/view.go
+++ b/internal/webui/view.go
@@ -125,7 +125,11 @@ type loginPageData struct {
 	// internal/session.Store's in-memory map) from a wrong-password Error —
 	// same alert box, a message that doesn't imply the user typed something
 	// wrong.
-	Expired         bool
+	Expired bool
+	// Unavailable is a password login the auth backend couldn't answer
+	// (?error=unavailable): "auth service unavailable", not the
+	// wrong-password message.
+	Unavailable     bool
 	Languages       []languageOption
 	WebAuthnEnabled bool
 	AssetVersion    string
~~~

Run: `node --check internal/webui/static/js/webauthn.js && node --check internal/webui/static/js/login.js`
Expected: no output (both parse).

- [ ] **Step 6: Wire `main.go`**

~~~diff
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -28,6 +28,7 @@ import (
 	"github.com/archer-developer/miranda-llm/router"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
 	"github.com/archer-developer/miranda/internal/attachments"
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/backup"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/envfile"
@@ -365,11 +366,12 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	sessions := session.NewStore(sessionTTL)
 
 	// webauthnSvc stays a true nil interface (not a nil *webauthn.Service)
-	// when disabled, so webui.New's "webauthnSvc != nil" check to skip
-	// registering the passkey routes actually works — assigning a nil
-	// *webauthn.Service to an interface variable would produce a non-nil
-	// interface wrapping a nil pointer, the classic Go footgun.
-	var webauthnSvc webui.WebAuthnService
+	// when disabled, so authlocal's "WebAuthn != nil" check (which drives
+	// auth.Info.WebAuthnEnabled, and with it whether webui's passkey routes
+	// answer or 404) actually works — assigning a nil *webauthn.Service to
+	// an interface variable would produce a non-nil interface wrapping a nil
+	// pointer, the classic Go footgun.
+	var webauthnSvc authlocal.WebAuthn
 	if cfg.WebAuthn.Enabled {
 		if cfg.WebAuthn.RPID == "" || len(cfg.WebAuthn.RPOrigins) == 0 {
 			return fmt.Errorf("main: webauthn.enabled is true but rp_id/rp_origins are not configured")
@@ -401,6 +403,26 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	defer func() { _ = keyringStore.Close() }()
 	keyringService := keyring.NewService(keyringStore, keyring.NewCache())
 
+	// The local implementations of internal/auth's interfaces: exactly
+	// today's in-process behaviour (Plan C adds a miranda-auth client).
+	//
+	// Plan C requirement: the remote Authenticator and SessionValidator
+	// must be built from one client sharing one introspection cache, and
+	// Logout must evict the token from it; otherwise a logged-out cookie
+	// keeps validating from a stale cache entry (see internal/auth's
+	// package doc).
+	authDeps := authlocal.Deps{
+		Users:     usersRegistry,
+		Passwords: authlocal.NewPasswords(cfg.Users),
+		Sessions:  sessions,
+		Keyring:   keyringService,
+		WebAuthn:  webauthnSvc,
+		Logger:    logger,
+	}
+	authenticator := authlocal.NewAuthenticator(authDeps)
+	sessionValidator := authlocal.NewSessionValidator(sessions, usersRegistry, keyringService)
+	passkeys := authlocal.NewPasskeys(authDeps)
+
 	tgClient, tgChats, tgSecret, err := setupTelegram(cfg.Telegram, cfg.Storage, logger)
 	if err != nil {
 		return err
@@ -538,7 +560,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 
 	var webHandler http.Handler
 	if cfg.WebUI.Enabled {
-		wh, err := webui.New(historyStore, memoryStore, orchestrator, webauthnSvc, notifyForWebUI, keyringService, usersRegistry, sessions, cfg.WebUI.DefaultLanguage, cfg.Storage.AvatarsDir, logger)
+		wh, err := webui.New(historyStore, memoryStore, orchestrator, notifyForWebUI, authenticator, sessionValidator, passkeys, usersRegistry, cfg.WebUI.DefaultLanguage, cfg.Storage.AvatarsDir, logger)
 		if err != nil {
 			return err
 		}
~~~

- [ ] **Step 7: Run the tests and verify they pass**

Run: `go test ./internal/webui/... -race -count=1`
Expected: PASS — the seam tests, every pre-existing handler test, `internal/webui/i18n`'s locale checks, and all `TestChar_*` tests with unchanged assertions (about 50 s).

Run: `git diff HEAD -- internal/webui/characterization_test.go internal/webui/characterization_passkeys_test.go | grep '^[-+]' | grep -v '^[-+][-+]' | grep -c 'require\.'`
Expected: `0` (no assertion line changed).

- [ ] **Step 8: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 9: Commit**

```bash
git add internal/webui cmd/miranda/main.go
git commit -m "Switch the web UI to the auth interfaces" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 12: Switch `httpapi.authorize` to `SessionValidator`

**Files:**
- Modify: `internal/httpapi/server.go`, `internal/httpapi/upload.go`, `cmd/miranda/main.go`
- Test: `internal/httpapi/auth_seam_test.go` (new), `internal/httpapi/testhelpers_test.go`; `NewServer` call sites in `characterization_test.go`, `server_test.go`, `server_ws_chat_test.go`, `upload_download_test.go`

**Dependencies:** Tasks 3, 11 (chain: `main.go` uses Task 11's `sessionValidator`)

`NewServer` takes an `auth.SessionValidator`. `authorize` returns an error instead of a bool so the five callers (`handleInput`, `handleWSLogs`, `handleWSChat`, `handleUpload`, `handleDownload`) can answer `502` through `writeAuthError`.

The rule (owner decision B): when a cookie is present and its check fails with anything but `ErrInvalidSession`, the request fails with `502` **whatever else it carries** — a valid bearer token or the open LAN dev mode (empty `auth_token`) doesn't rescue it, because the session's state is unknown and falling through would run a logged-in browser's request under another identity. `ErrInvalidSession` is "no session" and falls through to the bearer token exactly as an expired cookie does today. HA and scripts send no cookie, so they keep working through an auth outage. The precedence (a live cookie wins, then the bearer) and the bearer check itself are unchanged.

Test call sites wrap their `*session.Store` in `localSessions`, which keeps a nil store a true nil interface. The E9 characterization test instead gets the production-shaped validator, `authlocal.NewSessionValidator(sessions, registry, nil)`, over the registry that doesn't know `ghost`.

- [ ] **Step 1: Write the failing tests**

`internal/httpapi/auth_seam_test.go`:

```go
package httpapi

// What authorize() does when the auth backend can't answer a session check
// (ErrUnavailable, ErrInternal, ErrRateLimited), which the local
// implementation never reports and Plan C's remote client will.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda-llm/llmtest"
	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
	"github.com/archer-developer/miranda/internal/auth"
)

// failingSessions is a SessionValidator whose every check fails with err.
type failingSessions struct{ err error }

func (f failingSessions) Validate(context.Context, string) (auth.Session, error) {
	return auth.Session{}, f.err
}

// sessionCheckErrors are the failures that leave a session's state unknown.
var sessionCheckErrors = []error{
	auth.ErrUnavailable,
	auth.Wrap(auth.ErrInternal, errors.New("boom")),
	&auth.RateLimitedError{RetryAfter: time.Minute},
}

// newFailingServer is a server whose session checks fail with err, with
// file upload on so every authorize() caller is routed.
func newFailingServer(t *testing.T, authToken string, err error) *httptest.Server {
	t.Helper()
	o, _, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	server := NewServer(o, o.Hub(), authToken, nil, nil, nil, failingSessions{err: err})
	server.SetUploadHandler(0)
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)
	return ts
}

// statusOf sends one request with the given cookie and bearer token (either
// may be empty) and returns the status code.
func statusOf(t *testing.T, method, url, cookie, bearer string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader("{}"))
	require.NoError(t, err)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

// authorizedRoutes are every route authorize() guards.
var authorizedRoutes = []struct{ method, path string }{
	{http.MethodPost, "/api/v1/input"},
	{http.MethodGet, "/ws/logs"},
	{http.MethodGet, "/ws/chat/alex"},
	{http.MethodPost, "/api/upload"},
	{http.MethodGet, "/api/files/some-id"},
}

func TestAuthorize_SessionCheckFailureIs502(t *testing.T) {
	for _, checkErr := range sessionCheckErrors {
		ts := newFailingServer(t, "secret", checkErr)
		for _, rt := range authorizedRoutes {
			require.Equal(t, http.StatusBadGateway, statusOf(t, rt.method, ts.URL+rt.path, "tok", ""),
				"%s %s with %v: an outage must not look like a logout", rt.method, rt.path, checkErr)
		}
	}
}

// A cookie that couldn't be checked wins over a valid bearer token: the
// browser is logged in as someone, and falling through would run its
// request under the bearer path's identity instead.
func TestAuthorize_SessionCheckFailureWinsOverTheBearerToken(t *testing.T) {
	for _, checkErr := range sessionCheckErrors {
		ts := newFailingServer(t, "secret", checkErr)

		require.Equal(t, http.StatusBadGateway, statusOf(t, http.MethodGet, ts.URL+"/ws/chat/alex", "tok", "secret"), "%v", checkErr)
		for _, rt := range authorizedRoutes {
			require.Equal(t, http.StatusBadGateway, statusOf(t, rt.method, ts.URL+rt.path, "tok", "secret"),
				"%s %s with %v", rt.method, rt.path, checkErr)
		}
	}
}

// With server.auth_token empty (LAN dev mode) the bearer check always
// passes; a cookie that couldn't be checked still answers 502 instead of
// running the request as the anonymous default user.
func TestAuthorize_SessionCheckFailureWinsOverOpenDevMode(t *testing.T) {
	ts := newFailingServer(t, "", auth.ErrUnavailable)

	require.Equal(t, http.StatusBadGateway, postInput(t, ts.URL, "tok", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}

func TestAuthorize_BackendDownWithoutCookieIs401(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrUnavailable)

	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, "", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}),
		"no cookie means the backend was never asked")
}

func TestAuthorize_BackendDownStillAcceptsTheBearerTokenWithoutACookie(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrUnavailable)

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, "", "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}),
		"HA and scripts send no cookie and keep working through an auth outage")
}

// An invalid session is no session: the bearer token decides, as before.
func TestAuthorize_InvalidSessionFallsBackToTheBearerToken(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrInvalidSession)

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, "tok", "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}))
	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, "tok", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}
```

`internal/httpapi/testhelpers_test.go`:

~~~diff
diff --git a/internal/httpapi/testhelpers_test.go b/internal/httpapi/testhelpers_test.go
--- a/internal/httpapi/testhelpers_test.go
+++ b/internal/httpapi/testhelpers_test.go
@@ -10,13 +10,26 @@ import (
 	"github.com/archer-developer/miranda-llm/llmtest"
 	"github.com/archer-developer/miranda-llm/router"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
+	"github.com/archer-developer/miranda/internal/auth"
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/hub"
 	"github.com/archer-developer/miranda/internal/mcp"
 	"github.com/archer-developer/miranda/internal/memory"
+	"github.com/archer-developer/miranda/internal/session"
 )
 
+// localSessions wraps a session store in the local auth.SessionValidator,
+// the way cmd/miranda wires it. A nil store stays a true nil interface, so
+// NewServer sees "no session auth" exactly as before.
+func localSessions(store *session.Store) auth.SessionValidator {
+	if store == nil {
+		return nil
+	}
+	return authlocal.NewSessionValidator(store, nil, nil)
+}
+
 // selfEscalation configures provider as its own escalation target — mirrors
 // internal/agent_loop's own test helper of the same name (duplicated rather
 // than exported: it's test-only fixture code, not part of either package's
~~~

Wrap every test call site that passes a session store (12 lines: 4 in `characterization_test.go`, 4 in `server_test.go`, 3 in `server_ws_chat_test.go`, 1 in `upload_download_test.go`):

```bash
perl -pi -e 's/(NewServer\(.*), sessions\)$/$1, localSessions(sessions))/' internal/httpapi/*_test.go
grep -h 'localSessions(sessions)' internal/httpapi/*_test.go | wc -l
```
Expected: `12`.

Give the E9 test the production-shaped validator (the only call site that passes a registry and a validator that knows it):

~~~diff
diff --git a/internal/httpapi/characterization_test.go b/internal/httpapi/characterization_test.go
--- a/internal/httpapi/characterization_test.go
+++ b/internal/httpapi/characterization_test.go
@@ -19,6 +19,7 @@ import (
 
 	"github.com/archer-developer/miranda-llm/llmtest"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
@@ -92,7 +93,7 @@ func TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted(t *testing.T
 	token, err := sessions.Create("ghost")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, authlocal.NewSessionValidator(sessions, registry, nil))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
~~~

Run: `grep -h 'localSessions(sessions)' internal/httpapi/*_test.go | wc -l`
Expected: `11`.

Run: `go test ./internal/httpapi/`
Expected: FAIL to compile — `cannot use localSessions(sessions) (… auth.SessionValidator) as *session.Store`.

- [ ] **Step 2: Implement**

~~~diff
diff --git a/internal/httpapi/server.go b/internal/httpapi/server.go
--- a/internal/httpapi/server.go
+++ b/internal/httpapi/server.go
@@ -6,6 +6,7 @@ package httpapi
 
 import (
 	"encoding/json"
+	"errors"
 	"fmt"
 	"io"
 	"log/slog"
@@ -15,8 +16,8 @@ import (
 	"github.com/coder/websocket/wsjson"
 
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/hub"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
 )
 
@@ -28,7 +29,7 @@ type Server struct {
 	hub           *hub.Hub
 	authToken     string
 	users         *users.Registry
-	sessions      *session.Store
+	sessions      auth.SessionValidator
 	logger        *slog.Logger
 	telegram      *TelegramWebhook // set via SetTelegramWebhook; nil means the channel is disabled
 	upload        *uploadConfig    // set via SetUploadHandler; nil means POST /api/upload, GET /files/{id}, and GET /api/files/{file_id} are not registered
@@ -73,10 +74,12 @@ type uploadConfig struct {
 
 // NewServer builds a Server. webUI, if non-nil, is mounted at "/" (see
 // internal/webui) — nil is fine for tests that only care about the API.
-// usersRegistry/sessions authenticate browser-originated requests (web UI
-// login) as an alternative to authToken's bearer-token auth (HA/curl/scripts);
-// either may be nil, in which case that auth path is simply unavailable.
-func NewServer(orchestrator *agentloop.Orchestrator, h *hub.Hub, authToken string, webUI http.Handler, logger *slog.Logger, usersRegistry *users.Registry, sessions *session.Store) *Server {
+// sessions authenticates browser-originated requests (the web UI's session
+// cookie) as an alternative to authToken's bearer-token auth
+// (HA/curl/scripts); usersRegistry maps raw HA/Telegram ids to usernames.
+// Either may be nil (pass untyped nil, never a nil pointer, for sessions),
+// in which case that path is simply unavailable.
+func NewServer(orchestrator *agentloop.Orchestrator, h *hub.Hub, authToken string, webUI http.Handler, logger *slog.Logger, usersRegistry *users.Registry, sessions auth.SessionValidator) *Server {
 	if logger == nil {
 		logger = slog.Default()
 	}
@@ -167,9 +170,9 @@ func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
 	}
 	s.logger.Info("received input request", "remote_addr", r.RemoteAddr, "body", s.redact(string(body)))
 
-	sessionUser, authenticated := s.authorize(r)
-	if !authenticated {
-		http.Error(w, "unauthorized", http.StatusUnauthorized)
+	sessionUser, err := s.authorize(r)
+	if err != nil {
+		writeAuthError(w, err)
 		return
 	}
 
@@ -220,18 +223,47 @@ func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
 // the bearer token first would make that identity unreachable, since an
 // empty auth_token would short-circuit every request as anonymous before
 // the cookie is ever looked at.
-func (s *Server) authorize(r *http.Request) (sessionUser string, ok bool) {
+//
+// A cookie whose check fails with anything but auth.ErrInvalidSession (the
+// auth backend is unreachable, or answered ErrInternal or ErrRateLimited)
+// fails the request with that error, whatever else it carries: the
+// session's state is unknown, so falling through to the bearer token (or
+// to the open LAN dev mode) would run a logged-in browser's request under
+// another identity. HA and scripts send no cookie, so they keep working
+// through an auth outage. Otherwise it returns errUnauthorized when
+// neither a live session nor the bearer token authorizes the request.
+func (s *Server) authorize(r *http.Request) (sessionUser string, err error) {
 	if s.sessions != nil {
-		if cookie, err := r.Cookie(session.CookieName); err == nil {
-			if username, valid := s.sessions.Validate(cookie.Value); valid {
-				return username, true
+		if cookie, cerr := r.Cookie(auth.CookieName); cerr == nil {
+			sess, verr := s.sessions.Validate(r.Context(), cookie.Value)
+			switch {
+			case verr == nil:
+				return sess.User.Username, nil
+			case !errors.Is(verr, auth.ErrInvalidSession):
+				return "", fmt.Errorf("httpapi: session check failed: %w", verr)
 			}
 		}
 	}
 	if s.bearerAuthorized(r) {
-		return "", true
+		return "", nil
+	}
+	return "", errUnauthorized
+}
+
+// errUnauthorized is authorize's "neither a live session nor the bearer
+// token" answer.
+var errUnauthorized = errors.New("httpapi: unauthorized")
+
+// writeAuthError answers an authorize failure: 401 for errUnauthorized,
+// 502 for a failed session check (extraction plan §4.4: an outage must not
+// look like a logout to the browser). The local implementation only ever
+// fails a session check with auth.ErrInvalidSession.
+func writeAuthError(w http.ResponseWriter, err error) {
+	if errors.Is(err, errUnauthorized) {
+		http.Error(w, "unauthorized", http.StatusUnauthorized)
+		return
 	}
-	return "", false
+	http.Error(w, "auth service unavailable", http.StatusBadGateway)
 }
 
 func (s *Server) bearerAuthorized(r *http.Request) bool {
@@ -247,8 +279,8 @@ func (s *Server) bearerAuthorized(r *http.Request) bool {
 // handleInput — the live log can contain full conversation text, so it's
 // not something to leave open to anyone who finds the URL.
 func (s *Server) handleWSLogs(w http.ResponseWriter, r *http.Request) {
-	if _, ok := s.authorize(r); !ok {
-		http.Error(w, "unauthorized", http.StatusUnauthorized)
+	if _, err := s.authorize(r); err != nil {
+		writeAuthError(w, err)
 		return
 	}
 
@@ -314,9 +346,9 @@ func (s *Server) handleWSLogs(w http.ResponseWriter, r *http.Request) {
 // channel/tab is mid-flight would have no way to show a waiting indicator
 // until the next REST poll tick or the turn's own turn_ended event.
 func (s *Server) handleWSChat(w http.ResponseWriter, r *http.Request) {
-	sessionUser, ok := s.authorize(r)
-	if !ok {
-		http.Error(w, "unauthorized", http.StatusUnauthorized)
+	sessionUser, err := s.authorize(r)
+	if err != nil {
+		writeAuthError(w, err)
 		return
 	}
 	if sessionUser == "" || sessionUser != r.PathValue("username") {
diff --git a/internal/httpapi/upload.go b/internal/httpapi/upload.go
--- a/internal/httpapi/upload.go
+++ b/internal/httpapi/upload.go
@@ -53,9 +53,9 @@ type UploadResponse struct {
 // body; the caller is expected to include the returned file_id in the next
 // InputRequest.Attachments list.
 func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
-	sessionUser, ok := s.authorize(r)
-	if !ok {
-		http.Error(w, "unauthorized", http.StatusUnauthorized)
+	sessionUser, err := s.authorize(r)
+	if err != nil {
+		writeAuthError(w, err)
 		return
 	}
 	if s.upload == nil {
@@ -245,9 +245,9 @@ func (s *Server) handleFilesServe(w http.ResponseWriter, r *http.Request) {
 // retry can re-fetch the same file_id until whichever remote TTL sweeper
 // owns it removes it there.
 func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
-	sessionUser, ok := s.authorize(r)
-	if !ok {
-		http.Error(w, "unauthorized", http.StatusUnauthorized)
+	sessionUser, err := s.authorize(r)
+	if err != nil {
+		writeAuthError(w, err)
 		return
 	}
 	if s.upload == nil {
~~~

- [ ] **Step 3: Wire `main.go`**

~~~diff
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -580,7 +580,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 			"env", cfg.Server.AuthTokenEnv, "http_addr", cfg.Server.HTTPAddr, "tls_enabled", cfg.Server.TLS.Enabled, "tls_addr", cfg.Server.TLS.Addr)
 	}
 
-	server := httpapi.NewServer(orchestrator, eventHub, authToken, webHandler, logger, usersRegistry, sessions)
+	server := httpapi.NewServer(orchestrator, eventHub, authToken, webHandler, logger, usersRegistry, sessionValidator)
 	// handleInput logs the raw request body before auth and parsing, which
 	// makes it the earliest sink for user text anywhere in the process —
 	// earlier than the stores, and it reaches the systemd journal, which our
~~~

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/httpapi/ -race -count=1`
Expected: PASS, including the four `TestChar_*` tests (only their `NewServer` argument changed, plus the `authlocal` import).

- [ ] **Step 5: Prove the new tests can fail (mutation checks, then revert)**

In `authorize`, change `case !errors.Is(verr, auth.ErrInvalidSession):` to `case false:` (a failed check falls through to the bearer token, as before this task). Run the same command.
Expected: FAIL in `TestAuthorize_SessionCheckFailureIs502`, `TestAuthorize_SessionCheckFailureWinsOverTheBearerToken` and `TestAuthorize_SessionCheckFailureWinsOverOpenDevMode`. Undo the one-line edit (not with `git checkout`: Step 2 isn't committed yet).

Then, separately, under `case verr == nil:` insert `if s.users != nil { if _, known := s.users.Get(sess.User.Username); !known { return "", errUnauthorized } }` before the `return`. Run the same command.
Expected: FAIL in `TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted` only. Undo the edit.

- [ ] **Step 6: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 7: Commit**

```bash
git add internal/httpapi cmd/miranda/main.go
git commit -m "Validate httpapi session cookies through auth.SessionValidator" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 13: Switch `agent_loop` key injection to `KeyProvider`

**Files:**
- Modify: `internal/agent_loop/orchestrator.go`, `internal/agent_loop/mcp_dispatch.go`, `cmd/miranda/main.go`
- Test: `internal/agent_loop/agent_loop_keyprovider_test.go` (new); `agent_loop_keyring_test.go`, `characterization_keys_test.go` (`SetKeyring` → `SetKeyProvider(authlocal.NewKeyProvider(…))`)

**Dependencies:** Tasks 4, 12 (chain on `main.go`)

`Orchestrator.SetKeyring(*keyring.Service)` becomes `SetKeyProvider(auth.KeyProvider)`. For a whitelisted server, `executeMCPTool` asks `Get(ctx, userID)`: a key is injected; `ErrKeyLocked` proceeds without one, as today; **any other error** (the outcome is unknown) returns `"error: сервис авторизации недоступен"` as the tool result and never dispatches the call. Non-whitelisted servers never ask, so an auth outage touches no other tool. Locally `Get` only returns a key or `ErrKeyLocked`; the outage branch is tested with a stub.

- [ ] **Step 1: Write the failing tests**

`internal/agent_loop/agent_loop_keyprovider_test.go`:

```go
package agentloop

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
)

// stubKeyProvider answers every Get with err and counts the calls.
type stubKeyProvider struct {
	err   error
	calls atomic.Int32
}

func (s *stubKeyProvider) Get(context.Context, string) ([]byte, error) {
	s.calls.Add(1)
	return nil, s.err
}

// An unreachable auth service must fail an encrypted tool call outright,
// never dispatch it without the key (extraction plan §4.4). The local
// KeyProvider never returns such an error; Plan C's remote one can.
func TestExecuteTool_KeyServiceUnavailableFailsTheCall(t *testing.T) {
	for _, keyErr := range []error{auth.ErrUnavailable, auth.Wrap(auth.ErrInternal, nil)} {
		diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
		provider := llmtest.New("local",
			llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"hello"}`}},
			llmtest.Response{Text: "Не получилось."},
		)
		o, _, _ := newTestOrchestrator(t, provider, diary)
		o.SetKeyProvider(&stubKeyProvider{err: keyErr})
		o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

		resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
		require.NoError(t, err, "the turn itself goes on")
		require.Equal(t, "Не получилось.", resp.Reply)

		require.Empty(t, diary.Calls, "never dispatched without the key")
		require.Len(t, provider.Requests, 2)
		last := provider.Requests[1].Messages
		require.Equal(t, llm.RoleTool, last[len(last)-1].Role)
		require.Equal(t, "error: сервис авторизации недоступен", last[len(last)-1].Content)
	}
}

func TestExecuteTool_KeyLockedProceedsWithoutKey(t *testing.T) {
	diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "diary_add_entry", Arguments: `{"text":"hello","encryption_key":"model-supplied"}`}},
		llmtest.Response{Text: "Done."},
	)
	o, _, _ := newTestOrchestrator(t, provider, diary)
	o.SetKeyProvider(&stubKeyProvider{err: auth.ErrKeyLocked})
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
	require.NoError(t, err)

	require.Len(t, diary.Calls, 1)
	require.NotContains(t, diary.Calls[0].ArgumentsJSON, "encryption_key", "a model-supplied key is still stripped")
}

// Only whitelisted servers ask for a key, so an auth outage never touches
// any other tool.
func TestExecuteTool_NonWhitelistedCallNeverAsksForAKey(t *testing.T) {
	ha := mcptest.New("ha", llm.ToolDef{Name: "get_state"}).WithResult("get_state", "on")
	provider := llmtest.New("local",
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "call-1", Name: "ha_get_state", Arguments: `{"entity_id":"light.x"}`}},
		llmtest.Response{Text: "On."},
	)
	o, _, _ := newTestOrchestrator(t, provider, ha)
	keys := &stubKeyProvider{err: auth.ErrUnavailable}
	o.SetKeyProvider(keys)
	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "is the light on?"})
	require.NoError(t, err)

	require.Len(t, ha.Calls, 1)
	require.Zero(t, keys.calls.Load())
}
```

Move the existing tests to the new setter:

~~~diff
diff --git a/internal/agent_loop/agent_loop_keyring_test.go b/internal/agent_loop/agent_loop_keyring_test.go
--- a/internal/agent_loop/agent_loop_keyring_test.go
+++ b/internal/agent_loop/agent_loop_keyring_test.go
@@ -10,14 +10,16 @@ import (
 
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda-llm/llmtest"
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/keyring"
 	"github.com/archer-developer/miranda/internal/mcp/mcptest"
 )
 
 // newTestKeyringService builds a real *keyring.Service (backed by a
 // temp-dir SQLite store) with username's master key already unlocked in
-// its in-memory Cache — the shape executeTool's o.keyring.Get(userID) reads
-// from, without needing a real login/WebAuthn ceremony in these tests.
+// its in-memory Cache — what executeTool's KeyProvider reads from (via
+// authlocal.NewKeyProvider), without needing a real login/WebAuthn ceremony
+// in these tests.
 func newTestKeyringService(t *testing.T, username string, key []byte) *keyring.Service {
 	t.Helper()
 	store, err := keyring.Open(filepath.Join(t.TempDir(), "keyring.db"))
@@ -36,7 +38,7 @@ func TestExecuteTool_InjectsEncryptionKeyForWhitelistedUnlockedServer(t *testing
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyring(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32]))
+	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -72,7 +74,7 @@ func TestExecuteTool_InjectsUnderServerConfiguredArgName(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyring(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32]))
+	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "record_encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -97,7 +99,7 @@ func TestExecuteTool_NeverSendsKeyToNonWhitelistedServer(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, ha)
-	o.SetKeyring(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32]))
+	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0) // "ha" is not in this set
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "is the light on?"})
@@ -118,7 +120,7 @@ func TestExecuteTool_ProceedsWithoutKeyWhenLocked(t *testing.T) {
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
 	// Keyring configured, server whitelisted, but nobody has unlocked "alex"'s key.
-	o.SetKeyring(newTestKeyringService(t, "someone-else", []byte("01234567890123456789012345678901")[:32]))
+	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "someone-else", []byte("01234567890123456789012345678901")[:32])))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -139,7 +141,7 @@ func TestExecuteTool_NeverMutatesRecordedToolCallArguments(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, h, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyring(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32]))
+	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
diff --git a/internal/agent_loop/characterization_keys_test.go b/internal/agent_loop/characterization_keys_test.go
--- a/internal/agent_loop/characterization_keys_test.go
+++ b/internal/agent_loop/characterization_keys_test.go
@@ -13,6 +13,7 @@ import (
 
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda-llm/llmtest"
+	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/mcp/mcptest"
 )
 
@@ -26,7 +27,7 @@ func TestChar_KeyIsReadAtCallTime(t *testing.T) {
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
 	svc := newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901"))
-	o.SetKeyring(svc)
+	o.SetKeyProvider(authlocal.NewKeyProvider(svc))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "first"})
~~~

Run: `go test ./internal/agent_loop/`
Expected: FAIL to compile — `o.SetKeyProvider undefined`.

- [ ] **Step 2: Implement**

~~~diff
diff --git a/internal/agent_loop/mcp_dispatch.go b/internal/agent_loop/mcp_dispatch.go
--- a/internal/agent_loop/mcp_dispatch.go
+++ b/internal/agent_loop/mcp_dispatch.go
@@ -4,15 +4,23 @@ import (
 	"context"
 	"encoding/hex"
 	"encoding/json"
+	"errors"
 	"fmt"
 	"time"
 
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda/internal/attachments"
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/hub"
 	"github.com/archer-developer/miranda/internal/mcp"
 )
 
+// authUnavailableResult is the tool result when the key for a whitelisted
+// server can't be looked up (extraction plan §4.4): the call is never
+// dispatched without the key it may need. Russian, like the rest of the
+// model-facing text.
+const authUnavailableResult = "error: сервис авторизации недоступен"
+
 // executeMCPTool is executeTool's fallthrough path: everything that isn't
 // one of Miranda's own built-in tools or an internal/tools.Tool (see
 // o.webTools) ends up here, resolved against the MCP tool manager. Kept
@@ -43,7 +51,7 @@ func (o *Orchestrator) executeMCPTool(ctx context.Context, userID, conversationI
 	}
 
 	callArgs := tc.Arguments
-	if o.keyring != nil {
+	if o.keys != nil {
 		// key stays nil unless tc.Name targets a whitelisted server AND
 		// userID's key is currently unlocked — setEncryptionKeyArg treats a
 		// nil key as "strip", which also covers the not-whitelisted case:
@@ -53,12 +61,25 @@ func (o *Orchestrator) executeMCPTool(ctx context.Context, userID, conversationI
 		// resolution: it's only switched to the target server's own
 		// configured EncryptionKeyArg() when that server is whitelisted, so
 		// the strip path for a non-whitelisted call always falls back to
-		// the package default name below.
+		// the package default name below. Only whitelisted calls ask the
+		// KeyProvider at all, so an auth outage never touches other tools.
 		var key []byte
 		argName := defaultEncryptionKeyArgName
 		if toolExt.EncryptionKeyArg != "" {
 			argName = toolExt.EncryptionKeyArg
-			key, _ = o.keyring.Get(userID)
+			k, err := o.keys.Get(ctx, userID)
+			switch {
+			case err == nil:
+				key = k
+			case errors.Is(err, auth.ErrKeyLocked):
+				// Locked: proceed without a key, exactly as before — the
+				// server itself rejects a call that needs one.
+			default:
+				if o.logger != nil {
+					o.logger.Warn("keys: key lookup failed, tool call not dispatched", "tool", tc.Name, "server", toolServer, "user", userID, "error", err)
+				}
+				return authUnavailableResult
+			}
 		}
 		var decodeOK bool
 		callArgs, decodeOK = setEncryptionKeyArg(tc.Arguments, argName, key)
diff --git a/internal/agent_loop/orchestrator.go b/internal/agent_loop/orchestrator.go
--- a/internal/agent_loop/orchestrator.go
+++ b/internal/agent_loop/orchestrator.go
@@ -13,11 +13,11 @@ import (
 	"github.com/archer-developer/miranda-llm/llmtrace/anomaly"
 	"github.com/archer-developer/miranda-llm/router"
 	"github.com/archer-developer/miranda/internal/attachments"
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/calendar"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/hub"
-	"github.com/archer-developer/miranda/internal/keyring"
 	"github.com/archer-developer/miranda/internal/mcp"
 	"github.com/archer-developer/miranda/internal/memory"
 	"github.com/archer-developer/miranda/internal/notify"
@@ -340,10 +340,10 @@ type Orchestrator struct {
 	speakQueue   map[string][]speakJob
 	speakRunning map[string]bool
 	lastSpoke    map[string]time.Time
-	// keyring is set via SetKeyring; nil means executeTool never injects an
+	// keys is set via SetKeyProvider; nil means executeTool never injects an
 	// encryption_key argument into any MCP tool call, regardless of
 	// mcpExtensions above — see docs/encryption.md.
-	keyring *keyring.Service
+	keys auth.KeyProvider
 	// filesPublicBaseURL is set via SetFilesPublicBaseURL: the base URL
 	// other backend services (sandbox, medical-card, ...) can reach
 	// Miranda's own GET /files/{id} route through, e.g.
@@ -421,7 +421,7 @@ func (o *Orchestrator) calendarEnabled() bool {
 }
 
 // SetOAuth wires in the optional OAuth2 authorization layer (see
-// internal/oauth2, docs/adr/oauth2-layer.md), mirroring SetKeyring/
+// internal/oauth2, docs/adr/oauth2-layer.md), mirroring SetKeyProvider/
 // SetSchedule's post-construction style — call once from cmd/miranda, only
 // when config.OAuthConfig.Enabled. Leaving it uncalled (the default) means
 // the oauth_authorize tool is never offered and no MCP server can be
@@ -549,15 +549,16 @@ func (o *Orchestrator) Hub() *hub.Hub {
 	return o.hub
 }
 
-// SetKeyring wires the per-user data-encryption keyring in, mirroring
-// SetTelegram/SetSchedule's post-construction style — cmd/miranda always
-// calls this once at startup, since the keyring has no config toggle (see
-// internal/keyring). Leaving it uncalled — only ever true in tests that
-// don't need it — means executeTool never injects an encryption_key
-// argument into any MCP tool call, even for a whitelisted, https-only
-// server — see docs/encryption.md.
-func (o *Orchestrator) SetKeyring(k *keyring.Service) {
-	o.keyring = k
+// SetKeyProvider wires in where per-user data-encryption keys come from
+// (internal/auth.KeyProvider), mirroring SetTelegram/SetSchedule's
+// post-construction style — cmd/miranda always calls this once at startup,
+// since the keyring has no config toggle (see internal/keyring). Leaving it
+// uncalled — only ever true in tests that don't need it — means executeTool
+// never injects an encryption_key argument into any MCP tool call, even for
+// a whitelisted, https-only server — see docs/encryption.md. Pass untyped
+// nil, never a nil pointer, to leave it unset.
+func (o *Orchestrator) SetKeyProvider(k auth.KeyProvider) {
+	o.keys = k
 }
 
 // SetLazyMCPServers wires in the config-derived one-line descriptions for
~~~

- [ ] **Step 3: Wire `main.go`**

~~~diff
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -482,7 +482,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	if speakerResolver != nil {
 		orchestrator.SetSpeakerHA(speakerResolver)
 	}
-	orchestrator.SetKeyring(keyringService)
+	orchestrator.SetKeyProvider(authlocal.NewKeyProvider(keyringService))
 	if lazy := cfg.LazyMCPServers(); len(lazy) > 0 {
 		orchestrator.SetLazyMCPServers(lazy)
 	}
~~~

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/agent_loop/ -race -count=1`
Expected: PASS, including `TestChar_KeyIsReadAtCallTime` and every `TestExecuteTool_*` keyring test.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/agent_loop cmd/miranda/main.go
git commit -m "Inject encryption keys through auth.KeyProvider" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 14: Split `users.Registry` from password auth

**Files:**
- Modify: `internal/users/users.go`, `internal/users/users_test.go`, `cmd/hashpw/main.go`, `internal/config/config.go`, `internal/keyring/crypto.go`, `internal/webui/view.go`, `internal/webui/webui_test.go`

**Dependencies:** Tasks 7, 11 (may run in parallel with Tasks 12–13: no shared file)

`users.User.PasswordHash`, `Registry.Authenticate` and `users.HashPassword` go; the registry keeps identity only (`Get`, `All`, `Empty`, `ResolveUserID`, `ResolveByTelegramName`, `ResolveByDisplayName`). `config.UserConfig.PasswordHash` stays: `authlocal.NewPasswords(cfg.Users)` reads it (wired in Task 11). `TestAuthenticate_CorrectAndIncorrectPassword` already lives on as `authlocal.TestPasswords_Verify` (Task 7). The remaining registry tests need no real hash, so they use `"x"`.

This task only removes code, so there is no new failing test; the guard is that every remaining caller is found first and the existing tests stay green.

- [ ] **Step 1: List the callers**

Run: `grep -rn 'users\.HashPassword\|\.Authenticate(\|\.PasswordHash' --include='*.go' . | grep -v 'internal/users/'`
Expected: exactly six lines — `cmd/hashpw/main.go:21`, `internal/config/config.go:49` (comment), `internal/keyring/crypto.go:75` (comment), `internal/webui/webui_test.go:91` (`mustHash`), and `internal/authlocal/passwords.go:21,22` (they read `config.UserConfig.PasswordHash`, which stays). Step 3 changes all but the last two. The count holds whether or not Tasks 12–13 are in, since they touch none of these files. A seventh line, `internal/webui/auth.go:112` (`h.users.Authenticate(…)`), means Task 11 is not in this branch: stop, Task 14 needs it.

- [ ] **Step 2: Drop the registry tests' use of hashing**

~~~diff
diff --git a/internal/users/users_test.go b/internal/users/users_test.go
--- a/internal/users/users_test.go
+++ b/internal/users/users_test.go
@@ -8,33 +8,10 @@ import (
 	"github.com/archer-developer/miranda/internal/config"
 )
 
-func mustHash(t *testing.T, password string) string {
-	t.Helper()
-	hash, err := HashPassword(password)
-	require.NoError(t, err)
-	return hash
-}
-
-func TestAuthenticate_CorrectAndIncorrectPassword(t *testing.T) {
-	r, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555")},
-	})
-	require.NoError(t, err)
-
-	_, ok := r.Authenticate("alex", "555")
-	require.True(t, ok)
-
-	_, ok = r.Authenticate("alex", "wrong")
-	require.False(t, ok)
-
-	_, ok = r.Authenticate("nobody", "555")
-	require.False(t, ok)
-}
-
 func TestNewRegistry_RejectsDuplicateUsername(t *testing.T) {
 	_, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555")},
-		{Username: "alex", PasswordHash: mustHash(t, "other")},
+		{Username: "alex", PasswordHash: "x"},
+		{Username: "alex", PasswordHash: "x"},
 	})
 	require.Error(t, err)
 }
@@ -46,8 +23,8 @@ func TestNewRegistry_RejectsEmptyUsername(t *testing.T) {
 
 func TestResolveUserID_MapsHAUserIDToCanonicalUsername(t *testing.T) {
 	r, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), HAUserID: "ha-uuid-alex"},
-		{Username: "anna", PasswordHash: mustHash(t, "555"), HAUserID: "ha-uuid-anna"},
+		{Username: "alex", PasswordHash: "x", HAUserID: "ha-uuid-alex"},
+		{Username: "anna", PasswordHash: "x", HAUserID: "ha-uuid-anna"},
 	})
 	require.NoError(t, err)
 
@@ -57,7 +34,7 @@ func TestResolveUserID_MapsHAUserIDToCanonicalUsername(t *testing.T) {
 
 func TestResolveUserID_UnmatchedOrNonHASourcePassesThrough(t *testing.T) {
 	r, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), HAUserID: "ha-uuid-alex"},
+		{Username: "alex", PasswordHash: "x", HAUserID: "ha-uuid-alex"},
 	})
 	require.NoError(t, err)
 
@@ -71,7 +48,7 @@ func TestResolveUserID_UnmatchedOrNonHASourcePassesThrough(t *testing.T) {
 
 func TestResolveByTelegramName_MatchesRegardlessOfAtPrefixOrCase(t *testing.T) {
 	r, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), TelegramName: "@AlexTG"},
+		{Username: "alex", PasswordHash: "x", TelegramName: "@AlexTG"},
 	})
 	require.NoError(t, err)
 
@@ -105,8 +82,8 @@ func TestAll_SortedByUsernameRegardlessOfConfigOrder(t *testing.T) {
 
 func TestResolveByDisplayName_MatchesUsernameOrFullName(t *testing.T) {
 	r, err := NewRegistry([]config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex Smith"},
-		{Username: "anna", PasswordHash: mustHash(t, "555"), FullName: "Аня"},
+		{Username: "alex", PasswordHash: "x", FullName: "Alex Smith"},
+		{Username: "anna", PasswordHash: "x", FullName: "Аня"},
 	})
 	require.NoError(t, err)
 
@@ -132,7 +109,7 @@ func TestEmpty(t *testing.T) {
 	require.NoError(t, err)
 	require.True(t, r.Empty())
 
-	r2, err := NewRegistry([]config.UserConfig{{Username: "alex", PasswordHash: mustHash(t, "555")}})
+	r2, err := NewRegistry([]config.UserConfig{{Username: "alex", PasswordHash: "x"}})
 	require.NoError(t, err)
 	require.False(t, r2.Empty())
 }
~~~


- [ ] **Step 3: Remove password auth from the registry and repoint its users**

~~~diff
diff --git a/cmd/hashpw/main.go b/cmd/hashpw/main.go
--- a/cmd/hashpw/main.go
+++ b/cmd/hashpw/main.go
@@ -9,7 +9,7 @@ import (
 	"fmt"
 	"os"
 
-	"github.com/archer-developer/miranda/internal/users"
+	"github.com/archer-developer/miranda/internal/authlocal"
 )
 
 func main() {
@@ -18,7 +18,7 @@ func main() {
 		os.Exit(1)
 	}
 
-	hash, err := users.HashPassword(os.Args[1])
+	hash, err := authlocal.HashPassword(os.Args[1])
 	if err != nil {
 		fmt.Fprintln(os.Stderr, "hashpw:", err)
 		os.Exit(1)
diff --git a/internal/config/config.go b/internal/config/config.go
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -43,10 +43,11 @@ type Config struct {
 // UI session or via Home Assistant (in which case HAUserID, if set, is used
 // to map HA's speaker-recognition user id back to this Username — see
 // internal/users). Only Username and PasswordHash are required; the rest
-// are optional profile fields.
+// are optional profile fields. PasswordHash is read by the local auth
+// implementation (internal/authlocal), not by internal/users.
 type UserConfig struct {
 	Username     string `yaml:"username"`
-	PasswordHash string `yaml:"password_hash"` // bcrypt, see internal/users.HashPassword
+	PasswordHash string `yaml:"password_hash"` // bcrypt, see internal/authlocal.HashPassword
 	FullName     string `yaml:"full_name,omitempty"`
 	// Avatar is either an http(s) URL, or a bare filename that must exist in
 	// StorageConfig.AvatarsDir (served at /static/avatars/<filename>).
diff --git a/internal/keyring/crypto.go b/internal/keyring/crypto.go
--- a/internal/keyring/crypto.go
+++ b/internal/keyring/crypto.go
@@ -72,7 +72,7 @@ func GenerateMasterKey() ([]byte, error) {
 
 // newSalt returns a fresh random salt for a password slot's Argon2id
 // derivation — independent of, and never reused from, the bcrypt salt
-// embedded in users.User.PasswordHash.
+// embedded in config.UserConfig.PasswordHash.
 func newSalt() ([]byte, error) {
 	salt := make([]byte, argon2SaltSize)
 	if _, err := rand.Read(salt); err != nil {
diff --git a/internal/users/users.go b/internal/users/users.go
--- a/internal/users/users.go
+++ b/internal/users/users.go
@@ -1,8 +1,9 @@
-// Package users is the web UI login/identity registry. A User doubles as
-// the canonical identity for history/memory: the same Username is used as
-// the user_id key in internal/history and internal/memory regardless of
-// whether a turn arrives via an authenticated web UI session or via Home
-// Assistant — see Registry.ResolveUserID.
+// Package users is the identity registry. A User doubles as the canonical
+// identity for history/memory: the same Username is used as the user_id
+// key in internal/history and internal/memory regardless of whether a turn
+// arrives via an authenticated web UI session or via Home Assistant — see
+// Registry.ResolveUserID. Password verification is not here: it lives
+// behind internal/auth (locally: internal/authlocal.Passwords).
 package users
 
 import (
@@ -11,8 +12,6 @@ import (
 	"strings"
 	"time"
 
-	"golang.org/x/crypto/bcrypt"
-
 	"github.com/archer-developer/miranda/internal/config"
 )
 
@@ -34,12 +33,10 @@ const SourceTelegram = "telegram"
 // output it needs, the same as every other non-ha_assist source.
 const SourceScheduled = "scheduled"
 
-// User is one configured account, with config-file secrets already
-// unwrapped (PasswordHash stays hashed; it's never handled in plaintext
-// after config load).
+// User is one configured account's identity and profile. It carries no
+// credentials.
 type User struct {
 	Username     string
-	PasswordHash string
 	FullName     string
 	Avatar       string
 	HAUserID     string
@@ -73,7 +70,8 @@ func (u User) DisplayName() string {
 	return u.Username
 }
 
-// Registry resolves login credentials and canonical user identity.
+// Registry resolves canonical user identity: usernames, HA user ids,
+// Telegram names and display names.
 type Registry struct {
 	byUsername     map[string]User
 	byHAUserID     map[string]User
@@ -98,7 +96,6 @@ func NewRegistry(configs []config.UserConfig) (*Registry, error) {
 		}
 		u := User{
 			Username:     c.Username,
-			PasswordHash: c.PasswordHash,
 			FullName:     c.FullName,
 			Avatar:       c.Avatar,
 			HAUserID:     c.HAUserID,
@@ -152,18 +149,6 @@ func (r *Registry) All() []User {
 	return all
 }
 
-// Authenticate checks a login attempt against the configured password hash.
-func (r *Registry) Authenticate(username, password string) (User, bool) {
-	u, ok := r.byUsername[username]
-	if !ok || u.PasswordHash == "" {
-		return User{}, false
-	}
-	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
-		return User{}, false
-	}
-	return u, true
-}
-
 // ResolveUserID maps a raw InputRequest user_id to the canonical username
 // used as the history/memory key. For ha_assist, HA sends its own
 // speaker-recognition user id (typically a HA-internal UUID, not one of our
@@ -215,15 +200,3 @@ func (r *Registry) ResolveByDisplayName(name string) (User, bool) {
 	}
 	return User{}, false
 }
-
-// HashPassword bcrypt-hashes password for storage in config.yaml's
-// users[].password_hash. Not called at runtime — it's what you run once
-// (e.g. via `go run` or a short script) to generate a hash to paste into
-// config.yaml; passwords are never stored or logged in plaintext.
-func HashPassword(password string) (string, error) {
-	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
-	if err != nil {
-		return "", fmt.Errorf("users: hash password: %w", err)
-	}
-	return string(hash), nil
-}
diff --git a/internal/webui/view.go b/internal/webui/view.go
--- a/internal/webui/view.go
+++ b/internal/webui/view.go
@@ -9,8 +9,7 @@ import (
 	"github.com/archer-developer/miranda/internal/webui/i18n"
 )
 
-// currentUserView is the subset of users.User templates/JS need — never the
-// PasswordHash.
+// currentUserView is the subset of users.User templates/JS need.
 // currentUserView is both a Go template value (index.html/login.html) and,
 // via UserJSON below, a JSON value injected as window.MIRANDA_USER for the
 // SPA's profile screen — hence the json tags alongside the exported
diff --git a/internal/webui/webui_test.go b/internal/webui/webui_test.go
--- a/internal/webui/webui_test.go
+++ b/internal/webui/webui_test.go
@@ -88,7 +88,7 @@ func (f *fakeTurnTracker) TurnStatus(userID string) (bool, time.Time) {
 
 func mustHash(t *testing.T, password string) string {
 	t.Helper()
-	hash, err := users.HashPassword(password)
+	hash, err := authlocal.HashPassword(password)
 	require.NoError(t, err)
 	return hash
 }
~~~

- [ ] **Step 4: Run the tests and verify they pass**

Run: `go test ./internal/users/ ./internal/webui/ ./internal/authlocal/ ./cmd/... -race -count=1`
Expected: PASS.

Run: `go run ./cmd/hashpw example-password`
Expected: one line starting `$2a$10$`.

- [ ] **Step 5: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal/users internal/webui cmd/hashpw internal/config/config.go internal/keyring/crypto.go
git commit -m "Move password verification out of users.Registry" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 15: Configurable `Secure` on the session cookie

**Files:**
- Modify: `internal/config/config.go`, `config/config.yaml.dist`, `internal/webui/webui.go`, `internal/webui/auth.go`, `cmd/miranda/main.go`
- Test: `internal/config/config_test.go`, `internal/webui/cookie_secure_test.go` (new)

**Dependencies:** Tasks 11, 13 (`main.go` chain), 14 (both edit `internal/config/config.go`)

Owner decision C: `web_ui.cookie_secure: bool`, default `false`, so today's cookie is unchanged byte for byte (edge E10; the characterization regex keeps pinning it). `true` adds `Secure` to the session cookie (password and passkey login) and to the cookie that clears it on logout, so the browser only sends it over HTTPS. Production, where the web UI is reached through TLS, sets it `true`; the plain-HTTP listener (`server.http_addr`) used on the LAN and locally keeps working with the default. `webui.Handler.SetCookieSecure` takes the setting (called by `main.go` right after `New`, before serving), which keeps `New`'s already long parameter list unchanged. The language cookie is not a credential and is left as is.

- [ ] **Step 1: Write the failing tests**

`internal/webui/cookie_secure_test.go`:

```go
package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

func TestSessionCookie_SecureFollowsConfig(t *testing.T) {
	for _, tc := range []struct {
		secure         bool
		login, cleared string
	}{
		{
			secure:  false, // the default: today's cookie, byte for byte
			login:   "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; SameSite=Lax",
			cleared: "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax",
		},
		{
			secure:  true,
			login:   "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; Secure; SameSite=Lax",
			cleared: "miranda_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax",
		},
	} {
		stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)}}
		h := newStubHandler(t, stub)
		h.SetCookieSecure(tc.secure)

		login := postLoginForm(h, "alex", "x")
		require.Contains(t, login.Header().Values("Set-Cookie"), tc.login, "secure=%v", tc.secure)

		logout := serveStub(h, stubRequest(http.MethodPost, "/logout"))
		require.Equal(t, []string{tc.cleared}, logout.Header().Values("Set-Cookie"), "secure=%v", tc.secure)
	}
}

func TestSessionCookie_SecureCoversPasskeyLogin(t *testing.T) {
	stub := &stubAuth{
		info:  auth.Info{WebAuthnEnabled: true},
		login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)},
	}
	h := newStubHandler(t, stub)
	h.SetCookieSecure(true)

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	finish := serveStub(h, req)

	require.Equal(t, http.StatusOK, finish.Code, finish.Body.String())
	require.Contains(t, finish.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; Secure; SameSite=Lax")
}
```

`internal/config/config_test.go`:

~~~diff
diff --git a/internal/config/config_test.go b/internal/config/config_test.go
--- a/internal/config/config_test.go
+++ b/internal/config/config_test.go
@@ -38,6 +38,17 @@ tts:
 	require.Equal(t, "", cfg.LLM.DefaultProvider)
 }
 
+func TestLoad_WebUICookieSecure(t *testing.T) {
+	require.False(t, Default().WebUI.CookieSecure, "off by default: the session cookie is unchanged")
+
+	path := filepath.Join(t.TempDir(), "config.yaml")
+	require.NoError(t, os.WriteFile(path, []byte("web_ui:\n  cookie_secure: true\n"), 0o644))
+	cfg, err := Load(path)
+	require.NoError(t, err)
+	require.True(t, cfg.WebUI.CookieSecure)
+	require.True(t, cfg.WebUI.Enabled, "the other web_ui defaults stay")
+}
+
 func TestDefault_TTSToolsOnAndNoDefaultDevice(t *testing.T) {
 	cfg := Default()
 
~~~

Run: `go test ./internal/config/ ./internal/webui/ -run 'CookieSecure|SessionCookie'`
Expected: FAIL to compile — `cfg.WebUI.CookieSecure undefined`, `h.SetCookieSecure undefined`.

- [ ] **Step 2: Implement**

~~~diff
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -564,6 +564,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 		if err != nil {
 			return err
 		}
+		wh.SetCookieSecure(cfg.WebUI.CookieSecure)
 		webHandler = wh
 	}
 
diff --git a/config/config.yaml.dist b/config/config.yaml.dist
--- a/config/config.yaml.dist
+++ b/config/config.yaml.dist
@@ -545,6 +545,11 @@ web_ui:
   # log lines, so it needs more headroom than a chat-only buffer.
   log_buffer_size: 2000
   default_language: "be" # ru | be | en — used for the login page and any user without their own `language`
+  # Adds the Secure attribute to the session cookie (sent over HTTPS only).
+  # Set true in production behind TLS (a reverse proxy, or tls.enabled);
+  # leave false when logging in over plain http_addr (LAN, localhost),
+  # which a Secure cookie would break.
+  cookie_secure: false
 
 webauthn:
   # Optional passwordless/biometric ("passkey") login — off by default,
diff --git a/internal/config/config.go b/internal/config/config.go
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -1040,6 +1040,13 @@ type WebUIConfig struct {
 	// is signing in) and as the fallback for any user without their own
 	// UserConfig.Language. One of "ru", "be", "en".
 	DefaultLanguage string `yaml:"default_language"`
+	// CookieSecure adds the Secure attribute to the session cookie, so the
+	// browser only ever sends it over HTTPS. Set it to true in production,
+	// where the web UI is reached through TLS (a reverse proxy, or
+	// server.tls): there the cookie must never travel over plain HTTP. Off
+	// by default because the plain-HTTP listener (server.http_addr) is also
+	// used for LAN and local logins, which a Secure cookie would break.
+	CookieSecure bool `yaml:"cookie_secure"`
 }
 
 // AgentConfig controls high-level agent behaviour that is separate from
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -245,6 +245,7 @@ func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, user
 		// dashboard, not a multi-tenant public service.
 		SameSite: http.SameSiteLaxMode,
 		MaxAge:   cookieMaxAge(sess.ExpiresAt),
+		Secure:   h.cookieSecure,
 	})
 
 	// First login this session: adopt the account's preferred language if
@@ -256,6 +257,13 @@ func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, user
 	}
 }
 
+// SetCookieSecure sets whether the session cookie carries the Secure
+// attribute (config web_ui.cookie_secure; off by default). Call it before
+// the Handler serves its first request.
+func (h *Handler) SetCookieSecure(secure bool) {
+	h.cookieSecure = secure
+}
+
 // cookieMaxAge is the cookie lifetime in whole seconds until expiresAt,
 // rounded up: a session issued with a 30-day TTL gets exactly 30 days, as
 // it did when Max-Age was the store's TTL. A session that has already
@@ -291,6 +299,7 @@ func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
 		HttpOnly: true,
 		SameSite: http.SameSiteLaxMode,
 		MaxAge:   -1,
+		Secure:   h.cookieSecure,
 	})
 	http.Redirect(w, r, "/login", http.StatusSeeOther)
 }
diff --git a/internal/webui/webui.go b/internal/webui/webui.go
--- a/internal/webui/webui.go
+++ b/internal/webui/webui.go
@@ -102,6 +102,7 @@ type Handler struct {
 	defaultLanguage string
 	avatarsDir      string // see New's doc comment; "" disables avatar upload/serving entirely
 	assetVersion    string // see staticAssetVersion; templates embed this in /static/v<version>/ URLs
+	cookieSecure    bool   // see SetCookieSecure
 	logger          *slog.Logger
 }
 
~~~

- [ ] **Step 3: Run the tests and verify they pass**

Run: `go test ./internal/config/ ./internal/webui/ -race -count=1`
Expected: PASS, including `TestChar_PasswordLogin_SetsSessionCookieAndRedirects` and the logout characterization tests (the default writes no `Secure`).

- [ ] **Step 4: Verify**

Run: `make check`
Expected: gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck finds nothing, every `go test ./... -race` package is `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/config config/config.yaml.dist internal/webui cmd/miranda/main.go
git commit -m "Make the session cookie's Secure attribute configurable" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 16: Docs, the import boundary and final verification

**Files:**
- Modify: `docs/adr/encryption.md`, `docs/adr/medical-card-session-injection.md`, `internal/webauthn/CLAUDE.md`, `internal/keyring/CLAUDE.md`, `internal/notify/CLAUDE.md`, `internal/httpapi/telegram.go` (a comment)

**Dependencies:** all

The full ADR and package-doc rewrite is Phase 5; this task only fixes references to symbols this plan removed (`users.Registry.Authenticate`, `users.User.PasswordHash`, `KeyringService`, `WebAuthnService`, `SetKeyring`, `o.keyring`).

- [ ] **Step 1: Update the references**

~~~diff
diff --git a/docs/adr/encryption.md b/docs/adr/encryption.md
--- a/docs/adr/encryption.md
+++ b/docs/adr/encryption.md
@@ -52,7 +52,7 @@ wrapped_password = AES-256-GCM(Argon2id(password, salt), K)
 - **Fallback unlock**: a KDF (Argon2id) over the user's plaintext password,
   which is only ever available transiently during a login POST and is never
   persisted, in any form, anywhere. Critically, this **must never reuse**
-  `users.User.PasswordHash` (the bcrypt hash `internal/users.Registry.Authenticate`
+  `config.UserConfig.PasswordHash` (the bcrypt hash `internal/authlocal.Passwords.Verify`
   checks logins against, persisted in config) — if an attacker with disk
   access could use that persisted hash to also unlock encrypted data, the
   whole point of a second factor would be defeated. The Argon2id derivation
@@ -180,7 +180,8 @@ long as a user is logged in — anywhere, since the same K then becomes
 usable by HA voice/Telegram/scheduled-task turns for that same username,
 not just requests that happen to arrive through the web UI — is an
 accepted risk. Only two things ever clear an entry: explicit logout
-(`Service.Lock`, called from `../../internal/webui/auth.go`'s `handleLogout`) or a
+(`Service.Lock`, called from `../../internal/authlocal/authenticator.go`'s `Logout`,
+which `../../internal/webui/auth.go`'s `handleLogout` calls) or a
 process restart. There is deliberately no auto-lock sweep/ticker.
 
 ## WebAuthn PRF plumbing (`../../internal/webauthn`)
@@ -246,11 +247,10 @@ This is designed to **fail soft**: a probe failure (no PRF support, or the
 ceremony errors) must never be treated as the passkey registration itself
 having failed — that already succeeded before the probe ever runs. The
 routes themselves are only registered when `webauthn.enabled` is true
-(`../../internal/webui/webui.go`'s `New` — the keyring service it's handed is
-never nil outside of tests, so in practice this is the only gate that
-matters); if a caller ever does pass a nil `KeyringService`,
-`registerPasskey()`'s probe call just gets a 404 and returns `false`, same
-as any other soft failure.
+(`../../internal/webui/webui.go`'s `New`, from `auth.Info`; the local
+implementation always has a keyring). A probe that fails for any reason
+just makes `registerPasskey()`'s probe call return `false`, same as any
+other soft failure.
 
 ## MCP whitelist + HTTPS gating (`../../internal/mcp`, `../../internal/config`)
 
@@ -302,20 +302,28 @@ dispatch time.
 
 ## Injection at dispatch time (`../../internal/httpapi/agent_loop.go`)
 
-`Orchestrator.SetKeyring(*keyring.Service)` and
+`Orchestrator.SetKeyProvider(auth.KeyProvider)` (cmd/miranda passes
+`authlocal.NewKeyProvider(*keyring.Service)`) and
 `Orchestrator.SetEncryptionKeyAllowedServers(map[string]string)` wire the
 feature in, mirroring `SetTelegram`/`SetSchedule`'s post-construction,
 config-gated style. Inside `executeTool`, immediately before the MCP call:
 
 ```go
 callArgs := tc.Arguments
-if o.keyring != nil {
+if o.keys != nil {
     var key []byte
     argName := defaultEncryptionKeyArgName
     if server, ok := o.tools.ServerForTool(tc.Name); ok {
         if a, permitted := o.encryptionKeyAllowed[server]; permitted {
             argName = a
-            key, _ = o.keyring.Get(userID) // nil if not currently unlocked
+            k, err := o.keys.Get(ctx, userID)
+            switch {
+            case err == nil:
+                key = k
+            case errors.Is(err, auth.ErrKeyLocked): // proceed without a key
+            default:
+                return "error: сервис авторизации недоступен" // never dispatch without it
+            }
         }
     }
     callArgs, _ = setEncryptionKeyArg(tc.Arguments, argName, key) // nil key strips instead of sets
diff --git a/docs/adr/medical-card-session-injection.md b/docs/adr/medical-card-session-injection.md
--- a/docs/adr/medical-card-session-injection.md
+++ b/docs/adr/medical-card-session-injection.md
@@ -134,7 +134,7 @@ func (m *Manager) ServerAndTool(prefixedName string) (server, tool string, ok bo
 
 ### 2.4 Инъекция аргумента
 
-По образцу блока `if o.keyring != nil { ... }` (строки 1032-1057), добавить рядом (или сразу после) аналогичный блок, используя `ServerAndTool` из §2.3 вместо `ServerForTool` + ручного `TrimPrefix`:
+По образцу блока инъекции ключа шифрования `if o.keys != nil { ... }` в `internal/agent_loop/mcp_dispatch.go` (`executeMCPTool`), добавить рядом (или сразу после) аналогичный блок, используя `ServerAndTool` из §2.3 вместо `ServerForTool` + ручного `TrimPrefix`:
 
 ```go
 if server, tool, ok := o.tools.ServerAndTool(tc.Name); ok {
diff --git a/internal/httpapi/telegram.go b/internal/httpapi/telegram.go
--- a/internal/httpapi/telegram.go
+++ b/internal/httpapi/telegram.go
@@ -16,7 +16,7 @@ import (
 // Telegram Bot API webhook calls. Pass it to Server.SetTelegramWebhook once
 // built (see cmd/miranda) — leaving it unset (nil, the default) means the
 // route is never registered, the same nil-disables-the-feature convention
-// webui.New uses for its WebAuthnService parameter.
+// webui.New uses for its Notify parameter.
 type TelegramWebhook struct {
 	// Path is where Telegram POSTs updates, e.g. "/telegram/webhook" (see
 	// config.TelegramConfig.WebhookPath).
diff --git a/internal/keyring/CLAUDE.md b/internal/keyring/CLAUDE.md
--- a/internal/keyring/CLAUDE.md
+++ b/internal/keyring/CLAUDE.md
@@ -12,7 +12,7 @@ One random 32-byte master key per user, wrapped independently under:
 - A password-derived Argon2id key as a fallback.
 
 The Argon2id key is deliberately **not** the same bcrypt hash
-`users.Registry.Authenticate` checks logins against — an attacker with
+`internal/authlocal.Passwords` checks logins against — an attacker with
 disk access must not be able to use the persisted login hash to also
 unlock encrypted data.
 
diff --git a/internal/notify/CLAUDE.md b/internal/notify/CLAUDE.md
--- a/internal/notify/CLAUDE.md
+++ b/internal/notify/CLAUDE.md
@@ -71,8 +71,7 @@ two tools' zones of responsibility don't overlap.
 
 `internal/webui`'s `Notify` interface (`webui.go`) is the subset of
 `*notify.Service` the dashboard needs — a nil `Notify` disables every
-`/api/notifications*`/`/api/push/*` route (mirrors `WebAuthnService`'s
-nil-disables convention). Watch the classic Go footgun here:
+`/api/notifications*`/`/api/push/*` route. Watch the classic Go footgun here:
 `cmd/miranda`'s `notifyForWebUI` must stay a true nil interface, not a
 nil `*notify.Service` wrapped in one — see that variable's doc comment in
 `main.go`, same reasoning `webauthnSvc`'s already documents.
diff --git a/internal/webauthn/CLAUDE.md b/internal/webauthn/CLAUDE.md
--- a/internal/webauthn/CLAUDE.md
+++ b/internal/webauthn/CLAUDE.md
@@ -13,7 +13,9 @@ default, requires `rp_id` and `rp_origins`).
 - `CeremonyStore` — holds transient challenge state between a ceremony's
   begin/finish calls.
 
-`internal/webui` only talks to `Service`: registration from the profile
+Only `internal/authlocal` calls `Service`, behind `internal/auth`'s
+`Authenticator` and `PasskeyService`, which `internal/webui` uses:
+registration from the profile
 screen (`POST /api/webauthn/register/{begin,finish}`), and login from
 `/login`'s biometric button. Login is *discoverable/usernameless*
 (`BeginDiscoverableLogin`/`FinishDiscoverableLogin`): the browser's
~~~

The check skips test files (test fakes keep names like `fakeKeyringService`), matches whole words only, and drops the one intended historical reference, the `passwords.go` doc comment that says the check behaves "exactly as users.Registry.Authenticate did":

```bash
grep -rnwE '(KeyringService|WebAuthnService|SetKeyring|Registry\.Authenticate|users\.User\.PasswordHash|users\.HashPassword|o\.keyring)' \
  --include='*.md' --include='*.go' --exclude='*_test.go' . \
  | grep -v 'internal/authlocal/passwords\.go:[0-9]*:.*exactly as users\.Registry\.Authenticate did'
```
Expected: no output (exit status 1).

- [ ] **Step 2: Check the import boundary**

The callers must depend on the interfaces only; `internal/session`, `internal/keyring`, `internal/webauthn` and `internal/authlocal` are imported (outside tests) only by `cmd/miranda`, `internal/authlocal` and each other.

```bash
go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./internal/webui ./internal/httpapi ./internal/agent_loop \
  | tr ' ' '\n' | grep -E 'internal/(session|keyring|webauthn|authlocal)$'
```
Expected: no output (exit status 1).

- [ ] **Step 3: Full verification**

Run: `make check`
Expected: green, as in every task.

Run: `go mod tidy -diff`
Expected: no output.

Run: `git diff --stat master -- go.mod go.sum`
Expected: no output.

- [ ] **Step 4: Manual smoke run (local only, no host)**

```bash
make build && ./miranda
```
With a local `config/config.yaml` that lists one user (a hash from `go run ./cmd/hashpw <password>`) and leaves `webauthn` disabled and `web_ui.cookie_secure` false (the defaults), open `http://localhost:8787/login` (the default `server.http_addr`) and check: a wrong password returns to `/login?error=1`; the right one lands on `/` with a `miranda_session` cookie (`HttpOnly`, `SameSite=Lax`, `Max-Age=2592000`, i.e. 30 days, no `Secure`); no passkey button is shown; `POST /api/webauthn/login/begin` answers `404 WEBAUTHN_DISABLED`; logout returns to `/login`; `logs/miranda.log` contains neither the password nor the cookie value. Stop the process.

- [ ] **Step 5: Commit**

```bash
git add docs/adr/encryption.md docs/adr/medical-card-session-injection.md internal/webauthn/CLAUDE.md internal/keyring/CLAUDE.md internal/notify/CLAUDE.md internal/httpapi/telegram.go
git commit -m "Update auth docs for the auth interfaces" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

## Decisions taken (owner, 2026-12-10)

- **B. Outage behaviour is decided in Plan B** and pinned with stubs. A session check that fails with anything but `ErrInvalidSession` (`ErrUnavailable`, `ErrInternal`, `ErrRateLimited`) answers `502` and never logs anyone out (T11 `TestSessionCheckFailure_Is502NeverALogout`; T12 `TestAuthorize_SessionCheckFailureIs502`). A logout the backend couldn't complete keeps the cookie and answers `502` (T11 `TestLogout_BackendFailureKeepsTheCookie`). A login during an outage shows "Сервис авторизации недоступен" via `/login?error=unavailable` (rendered by the login template like `?error=1`) and a `502` from passkey `login/finish` (T11 `TestPasswordLogin_UnavailableShowsTheServiceMessage`, `TestPasskeyLogin_UnavailableIs502`). In `httpapi` a cookie that couldn't be checked answers `502` on all five guarded routes, even with a valid bearer token or an empty `auth_token` (T12 `TestAuthorize_SessionCheckFailureWinsOverTheBearerToken`, `…WinsOverOpenDevMode`). This settles former questions 4 (login during an outage) and 6 (empty `auth_token`).
- **C. Cookie `Secure` is configurable**: `web_ui.cookie_secure`, default `false` (today's cookie), `true` in production behind TLS (Task 15; former question 1).
- **C. Browser sibling fields pass through** to the implementation unchanged; Plan C's relay strips them (Task 5 package doc; former question 7).
- **C. Task 0 stays its own commit** inside this plan (former question 8).
- **C. The extraction plan's §4.3 sentence is corrected**: today any explicit logout locks the key and expiry never does; it no longer says miranda-auth's rule "matches today".
- **A. Decided: today's key behaviour is kept** via miranda-auth `keys.lock_on_expiry: false` (miranda-auth `f1c2cba..abc9bb7`, deployed). Voice, Telegram, HA and scheduled channels keep key access until logout or restart. With that setting expiry never locks and `/v1/keys` has no live-session check (edges E2, E3). The only remaining difference from today is E1: logout locks only when it ends the user's last live key-bearing session. Plan B needs no code for this.
- **Lazy `Info`** (review): `webui` asks `Info` per request, never in `New` (Task 11; former question 3).
- **`httpapi.authorize` scope**: all five routes it guards follow the same rule, including `POST /api/upload` and `GET /api/files/{file_id}` (former question 10).

## Open questions (for the product owner; none is decided silently here)

1. **Statuses for codes with no local counterpart.** Plan B's handlers map only what the local implementation can return, plus the outage rules above; everything else falls into each endpoint's existing default. So `LAST_KEY_SLOT` would currently surface as `500 "internal error"`, `UNKNOWN_CREDENTIAL` as `500`, `ORIGIN_NOT_ALLOWED` and `INVALID_CEREMONY` as `401 "login failed: …"`, and a `RATE_LIMITED` password login as `?error=1`. §5.2 asks for `409` with a profile-screen message for `LAST_KEY_SLOT`, `403` for `ORIGIN_NOT_ALLOWED` and a "too many attempts" text for `RATE_LIMITED`; Plan C adds these.
2. **Test-only nil-keyring mode removed (E12).** `authlocal` requires a keyring; production always had one. Confirm nothing outside tests relied on the probe routes being absent.
3. **Disabled passkey routes (E14).** They now exist and answer `404 WEBAUTHN_DISABLED` (was the mux's `404 page not found`); a wrong method now gets `405`. The browser never calls them while the UI is hidden. Acceptable?

---

## Self-review

**Contract coverage:**

| Contract | Tasks / tests |
|---|---|
| B-1 | T5 (`auth.go`; compile-time `var _ auth.X = (*T)(nil)` in T8–T10); T16 import-boundary check |
| B-2 | T5 (`TestCredentialInfo_JSONShapeIsTheBrowsers`), T8 (`TestBeginPasskeyLogin`, `TestLoginPassword_ReturnsSessionAndUnlocksKey`), T9 (`TestValidate_LiveSession`) |
| B-3 | T5 (`TestFromCode_EveryContractCodeHasItsOwnSentinel`, `TestRateLimitedError_*`, `TestWrap_*`) |
| B-4 | T7–T10 (all `authlocal` tests), edge table rows E1–E13 with their pinning tests (E14: T11) |
| B-5 | T1–T3 (`TestChar_*`), T11 Step 7 (no assertion line changed), T11 `TestWithCeremonyID`, T15 (default writes no `Secure`) |
| B-6 | T1 (`TestChar_PasswordLogin_UnlocksKey`, `TestChar_Logout_*` incl. `TestChar_Logout_WithoutLiveSessionLeavesKeyUnlocked`), T2 (`TestChar_PasskeyLogin_WithPRFUnlocksKey`), T8 (`TestLoginPassword_UnlockFailureStillLogsIn`, `TestFinishPasskeyLogin_*`, `TestLogout_*`), T9 (`TestKeyProvider_*`) |
| B-7 | T11 (`TestNew_NeverCallsInfo`, `TestPasskeyRoutes_FollowInfoPerRequest`, `TestPages_InfoFailureIs502`, `TestPages_PasskeyUIFollowsInfoPerRequest`, `TestChar_PasskeysDisabled_HidesUIAndRoutes`, `TestChar_PasskeysEnabled_ShowsUI`) |
| B-8 | T3 (`TestChar_Authorize_*`, `TestChar_WSLogs_SessionCookieAuthorizes`), T12 (existing `TestServer_*` session tests) |
| B-9 | T4 (`TestChar_KeyIsReadAtCallTime`), T13 (`TestExecuteTool_KeyServiceUnavailableFailsTheCall`, `TestExecuteTool_KeyLockedProceedsWithoutKey`, `TestExecuteTool_NonWhitelistedCallNeverAsksForAKey`) |
| B-10 | T11 (`TestSessionCheckFailure_Is502NeverALogout`, `TestSessionCheck_InvalidSessionIsStillALogout`, `TestLogout_BackendFailureKeepsTheCookie`, `TestLogout_InvalidSessionClearsTheCookie`, `TestAuthUnavailable_PasskeyEndpointsAre502`), T12 (`TestAuthorize_SessionCheckFailureIs502`, `…WinsOverTheBearerToken` incl. cookie + backend down + valid bearer on `/ws/chat`, `…WinsOverOpenDevMode`, `TestAuthorize_BackendDownWithoutCookieIs401`, `…StillAcceptsTheBearerTokenWithoutACookie`, `TestAuthorize_InvalidSessionFallsBackToTheBearerToken`) |
| B-11 | T11 (`TestLogin_SessionForUserMissingFromRegistryIsDropped`, `TestPasskeyLogin_SessionForUserMissingFromRegistryIsDropped`) |
| B-12 | T7 (`TestPasswords_Verify`), T14 |
| B-13 | T11–T13 and T15 `main.go` hunks; the only config change is `web_ui.cookie_secure` |
| B-14 | T5 (`TestSession_LogValueOmitsToken`), T8 (`TestLoginPassword_UnlockFailureStillLogsIn` checks the log for `testPassword` and the token), T16 smoke step |
| B-15 | the gate step of every task; T16 `go mod tidy -diff` |
| B-16 | T11 (`TestPasswordLogin_UnavailableShowsTheServiceMessage`, `TestPasswordLogin_WrongPasswordIsStillError1`, `TestPasskeyLogin_UnavailableIs502`; `login.js` 502 branch, checked with `node --check`) |
| B-17 | T15 (`TestSessionCookie_SecureFollowsConfig`, `TestSessionCookie_SecureCoversPasskeyLogin`, `TestLoad_WebUICookieSecure`) |
| B-18 | T5 (interface), T8 (`TestUsers_ListsTheRegistry`) |
| B-19 | T5 package doc, T11 `main.go` comment (documentation only; Plan C implements) |

**Placeholders:** none. Every new file is given whole; every modified file is given as an exact diff taken from the verified scratch run; the two `perl` edits and the T12 `localSessions` greps state their expected counts.

**Flake check:** the "never logged" checks use `testPassword` (`Zq7-correct-horse-battery`), which can't occur in a timestamp, duration or port; `ExpiresAt` is bracketed by readings taken before and after the call; `cookieMaxAge`'s round-up uses 500 ms; the T9 concurrency test requires `hits >= 500` and its Step 5 mutation failed 20 of 20 runs; T9's test passed 50 of 50 unmutated runs under `-race`.

**Type consistency, checked across tasks:**
- `auth.{Authenticator (Info, Users, LoginPassword, BeginPasskeyLogin, FinishPasskeyLogin, Logout), SessionValidator, PasskeyService, KeyProvider, Session, User, Info, Ceremony, CredentialInfo, Error, RateLimitedError, Wrap, FromCode, CookieName}` and the 21 `Err*` sentinels;
- `authlocal.{Deps, WebAuthn, Keyring, KeyGetter, Passwords, NewPasswords, HashPassword, Authenticator, NewAuthenticator, SessionValidator, NewSessionValidator, Passkeys, NewPasskeys, KeyProvider, NewKeyProvider}`; unexported `keyUnlocked`, `userOf`, `Deps.logger`, `marshalOptions`, `credentialInfoOf`; test-only `testPassword`;
- `session.Store.{Lookup, Validate}`, `session.CookieName = auth.CookieName`;
- `webui.New(h, mem, turns, notifySvc, authn, sessions, passkeys, usersRegistry, defaultLanguage, avatarsDir, logger)`, `Handler.SetCookieSecure`, `sessionCheckFailed`, `authUnavailable`, `errAuthUnavailableText`, `passkeysEnabled`, `requirePasskeys`, `passkeyAuthError`, `cookieToken`, `writeRawJSON`, `withCeremonyID`, `cookieMaxAge`, `setSessionCookie`, `dropOrphanSession`, `loginPageData.Unavailable`; test-only `stubAuth`, `newStubHandler`, `postLoginForm`, `backendErrors`;
- `config.WebUIConfig.CookieSecure` (`web_ui.cookie_secure`);
- `httpapi.NewServer(…, usersRegistry *users.Registry, sessions auth.SessionValidator)`, `authorize(r) (string, error)`, `writeAuthError`, `errUnauthorized`; test-only `failingSessions`, `sessionCheckErrors`, `authorizedRoutes`;
- `agentloop.Orchestrator.SetKeyProvider(auth.KeyProvider)`, `authUnavailableResult`.

**Ordering:** characterization (T1–T4) before any production change; interfaces (T5) and the session addition (T6) before the local implementations (T7–T10); callers switched one at a time (T11 webui, T12 httpapi, T13 agent_loop), each keeping the earlier characterization assertions unchanged; the registry split (T14) only after its last caller (`webui`'s password login) moved; the cookie setting (T15) after the web UI owns the cookie; docs last. T11 → T12 → T13 → T15 is a chain on `main.go`; T9 ∥ T10 and T14 ∥ T12/T13 touch disjoint files.

**Hygiene:** no `go.mod`/`go.sum` change; deferred closes use `defer func() { _ = x.Close() }()` (errcheck); `bodyclose` is satisfied in the new httpapi tests (`postInput` and `statusOf` close and return only the status); every task's commit was gofmt/goimports-clean and lint-clean in the scratch run.

**Size:** 17 tasks (T0–T16), under the ~25 limit; no split proposed. T11 is the largest (~1,270 changed lines across 16 files, most of them tests and the two rewritten handler files) because `webui.New`'s signature change is atomic.
