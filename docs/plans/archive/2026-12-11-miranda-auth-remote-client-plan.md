> **ARCHIVED (2026-12-12).** Moved from `miranda-baby-terminal/docs/plans/`. Plan C EXECUTED: remote client, cutover and Part 2 cleanup merged and deployed (`770c0d1`). **Still pending: the owner sign-off on the retention cleanup of Task 18 Step 7.** Decisions extracted to [ADR 001](../../adr/001-delegate-auth-to-miranda-auth.md). The execution records and the cutover/rollback runbook below remain authoritative; relative links in the body are historical.

# Miranda Talks to miranda-auth Implementation Plan (Plan C)

> **Status: EXECUTED.** Part 1 merged at `b468ab2` on 2026-12-12; cutover to remote mode on 2026-12-12 (Task 12, Task 13a, Task 13b); Part 2 merged and deployed at `770c0d1` on 2026-12-12. Still **pending** the owner's sign-off: the retention cleanup of Task 18 Step 7. See "Execution record (Part 2)" before the Review log.
>
> **Source of truth:** where this plan's Part 2 code blocks (Tasks 14–18) differ from the Miranda commits, the commits listed in the Execution record (Part 2) are the source of truth, not the code blocks below.

> **Spec:** docs/plans/2026-12-09-miranda-auth-extraction-plan.md (§3 call sites, §4.1–§4.4 contract and client behaviour, §5 Phases 3, 4 and 5, §5.2 relay shapes). This plan covers Phase 3 (remote client), Phase 4 (cutover) and Phase 5 (removing the local implementation).
> **Builds on:** Plan B, docs/plans/2026-12-11-miranda-auth-interfaces-plan.md (merged at `9d8fa5d`; Miranda `master` is now `f831f67`, which adds only a dependency and toolchain bump so that `make check`, govulncheck included, passes); Plan A, docs/plans/2026-12-10-miranda-auth-service-plan.md (miranda-auth `master` at `abc9bb7`, deployed).
> **PRD:** docs/prd/index.md
> **For agents:** Use team-dev (parallel) or sdd (sequential) to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking. Follow the `tdd` skill: red, green, refactor. Task 15 (tests only) and Task 9's relay rows pass on first run (Task 9's login-cap test fails first); each has a mutation or a with/without-binary step that proves it can fail.
>
> **GATE (historical: opened and passed on 2026-12-12; the gate text is kept as it was written).** The plan has two parts. **Part 1** (Tasks 1–12) adds the remote client, ships it with `auth.mode: local` (no behaviour change), and ends with the cutover runbook (Task 12, done by the owner on the host). **Part 2** (Tasks 13a–18) deletes the local implementation. **Executing agents stop after Task 11** (Task 12 is the owner's; done). Part 2 starts only after the owner has tested remote mode on the server and **explicitly confirmed** it in writing; there is no soak period (owner decision, 2026-12-11). Done: the owner confirmed and Part 2 was executed on 2026-12-12. After Part 2, flipping `auth.mode` back to `local` is impossible: rollback means redeploying the release tagged in Task 13a.

**Goal:** Miranda delegates passwords, passkeys, login sessions and key release to miranda-auth over pinned HTTPS (`auth.mode: remote`), the household's data moves over in a scripted cutover with a tested rollback, and, once the owner confirms, Miranda's in-process implementation is deleted.

**Architecture:**
- **`internal/authclient`** (new): one `*Client` implements `auth.Authenticator`, `SessionValidator`, `PasskeyService` and `KeyProvider` over miranda-auth's HTTP API (§4.2), so there is exactly one HTTP client and one introspection cache, and `Logout` evicts the token from it (B-19), before and after its call; a generation counter keeps a racing introspection from caching it again, and an `INVALID_SESSION` answer to any token-bearing call evicts the token too. TLS trusts only `auth.ca_cert` (miranda-auth's self-signed `cert.pem`), optionally pinned by `auth.cert_sha256`. Every error code maps to its `internal/auth` sentinel.
- **`internal/authclient/authtest`** (new): an in-memory, TLS fake of the HTTP contract that decodes the top-level request body strictly, as miranda-auth does, for unit and relay tests; plus `StartBinary`, which runs the **real** miranda-auth built from the sibling repo for integration and (after Part 2) characterization tests.
- **`internal/webui`, `internal/httpapi`**: Plan B's outage answers get their log lines (never the token); the login page renders the "auth service unavailable" banner during an outage; the codes with no local counterpart (`RATE_LIMITED`, `LAST_KEY_SLOT`, `ORIGIN_NOT_ALLOWED`, `UNKNOWN_CREDENTIAL`, …) get their statuses and texts; an oversized login form is refused in Miranda before it reaches miranda-auth.
- **`cmd/miranda`**: `auth.mode: local|remote` (default `local`) picks the implementation; start-up lists miranda-auth's users and warns about Miranda users it lacks, and (remote mode) about a storage path for the backup that names no file or one Miranda cannot read.
- **Part 2**: the AES-GCM helpers move into `internal/oauth2`; the characterization suites move onto the remote implementation; `internal/{authlocal,session,keyring,webauthn}` and `cmd/hashpw` are deleted; `auth.mode` accepts only `remote`.

**Tech Stack:** Go 1.26 (module `go 1.26.0`, `toolchain go1.27.5`, as on `master` `f831f67`), verified with Go 1.27.5 and golangci-lint v2.16.0. Standard library only for the client (`net/http`, `crypto/tls`, `crypto/x509`); tests use the existing `testify`, `virtualwebauthn`, `coder/websocket` and `golang.org/x/crypto/bcrypt`. **No `go.mod`/`go.sum` change in Part 1.** Part 2's Task 17 runs `go mod tidy`: only the `github.com/go-webauthn/webauthn` lines and the indirect modules only it needed leave `go.mod`/`go.sum`; nothing is added or bumped.

**Gate (every task):** `make check` (`fmt lint vulncheck test`; it passes on `master` `f831f67`) plus `go mod tidy -diff` (empty). Task 10 makes `check` run `test-integration` in place of `test` (owner decision 2): from then on `make check` builds miranda-auth from `../miranda-auth` (override with `MIRANDA_AUTH_SRC=<path>`), prints the miranda-auth commit it built, and runs the whole suite with the real-service tests; without the sibling repository it **fails** with a message naming `MIRANDA_AUTH_SRC`, it never quietly skips them. Plain `make test` still runs without it. The real-service tests run against whatever commit is checked out in the sibling repository, so the commit line in the output is the record of what was tested.

**Out of this plan:**
- Changes to miranda-auth itself (Plan A, deployed). Its only change here is a config value the owner sets in the cutover (`login_rate_limit.per_client_global_max: 10`, Task 12 Step 6; owner decision 8). miranda-auth gets no backup of its own: Miranda's backup keeps covering its databases (decision D8, owner decision 1).
- The baby terminal's client (Phase 6, its own spec).
- A password-change flow, persisting sessions or keys across miranda-auth restarts (extraction plan §7, still TBD).

**Repository:** every path is relative to the Miranda repository (branch off `master`); every command runs from its root. miranda-auth is expected at `../miranda-auth` for `make test-integration` (override with `MIRANDA_AUTH_SRC=<path>`).

**Host facts:** none are recorded here. The runbook uses placeholders only: `<MIRANDA_HOST>` (Miranda's public host name, its WebAuthn `rp_id`), `<SSH_LOGIN>` (the SSH login for that host), `<AUTH_HOST>` (the loopback address miranda-auth listens on, `127.0.0.1` by default), `<MIRANDA_DIR>` and `<MIRANDA_AUTH_DIR>` (the two services' directories on the host, `~/miranda` and `~/miranda-auth` by the deploy scripts' defaults), `<BACKUP_DIR>` (Miranda's `backup.dir`), `<SAFE_COPY_DIR>` (the owner's encrypted storage off the server), `<USERNAME>`.

**Verified:** **Part 1 was executed** (2026-12-12) on Miranda's branch `auth-remote-client`: 19 commits on `master` `f831f67`, tip `b468ab2`, each task implemented and then given a spec review and a code-quality review, the branch then a final review (verdict **READY**). Tasks 1–11 below show that branch: each task's code is the task's commit **plus its review follow-ups** (named in the task and in the Review log), and where the executed review found the plan's prediction wrong (a mutation result, a test count, a missing mutation step) the text says what really happens. The scratch replay (a clone, branch `planc`) has one commit per task: T1–T11 rebuilt from the executed commits with the follow-ups folded in (the trees after T1–T3 equal the executed commits `0d55236`, `2abdf83`, `a417f18`; T4–T8 differ from `65a8da9` … `6cecd14` only by `df27f4d`'s three-line change to `passkeys_test.go`, folded into T4 where that test lives; T9 and T10 take their halves of `b468ab2`; T11's tree equals `b468ab2`), then Part 2 (T14–T18), first developed on an earlier replay, re-applied on top (one conflict, in T17; one stale comment fixed). Every commit, in numeric order: gofmt and goimports clean, `golangci-lint` v2.16.0 `0 issues.`, `go test ./... -race -count=1` with `MIRANDA_AUTH_BIN` set (miranda-auth `abc9bb7`, so the real-service tests ran) all `ok` (except `internal/oauth2`'s `TestService_StartRefresher_RefreshesDueTokens`, a pre-existing 1 s timing flake that failed twice under the full parallel load, at T1 and at T16, and passes re-run, there and on `master` `f831f67`; see Flake check), `go mod tidy -diff` empty; Part 1 and T14–T16 leave `go.mod`/`go.sum` untouched and T17 only removes lines from them. The 21 web UI characterization and 9 `TestMirandaAuth_*` tests `PASS` against the real binary; `make test-integration MIRANDA_AUTH_SRC=/nonexistent` fails with the message given in Task 10 (exit status 2); the full `make check` (fmt, lint, govulncheck, test-integration) with `MIRANDA_AUTH_SRC` pointing at the sibling miranda-auth repository **exits 0** at the final commit, printing `test-integration: miranda-auth from <path> at abc9bb7`, `0 issues.` and `Your code is affected by 0 vulnerabilities.`, and leaves `git status` clean. The mutation steps of T3, T4, T7, T9 and T10 were run on the replay and fail as stated (the expected lines are the observed ones). Task 7's `auth-fetch.js` check script was run against the new and the previous file. The code blocks are copied from the replay's commits. The repositories themselves were not touched (the replay fetched the executed branch read-only).

**Commit trailer:** every commit message ends with:
```
Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>
```

---

## Contract (from the extraction plan and the owner's brief)

The extraction plan has no `[ ]` checklist; this is the implicit contract for Phases 3–5:

- **C-1** [LOGIC] `internal/authclient` implements `auth.Authenticator`, `SessionValidator`, `PasskeyService` and `KeyProvider` over HTTPS with Miranda's per-client bearer token. One `*Client` is all four: one HTTP client, one introspection cache; `Logout` evicts the token before calling the service and again after it (B-19), and an introspection that raced the logout never re-caches it. `cmd/miranda` uses that one value for all four.
- **C-2** [LOGIC] TLS trust is explicit: only the PEM in `auth.ca_cert` is trusted (never the system roots, never `InsecureSkipVerify`); `auth.cert_sha256`, when set, also pins the leaf certificate; the URL must be `https`; no proxy.
- **C-3** [LOGIC] Error mapping: every §4.2 code maps to its sentinel; `RATE_LIMITED` is `*auth.RateLimitedError` with `Retry-After`; a transport failure, a non-contract body, an unknown code and the misconfiguration codes (`UNAUTHORIZED_CLIENT`, `FORBIDDEN`, `BAD_REQUEST`, `NOT_FOUND`) are `ErrUnavailable` (the specific sentinel stays in the chain; misconfiguration is logged at Error). A wrong client token never reads as a wrong password.
- **C-4** [LOGIC] Caching (§4.4): positive introspections for `min(60 s, expires_at)`, keyed by the token's SHA-256 and stored without the token; a login primes it; failures and inactive answers are never cached; an answer is stored only if no evict happened while it was in flight (generation counter); `INVALID_SESSION` from any token-bearing call evicts the token; `Info` is cached 60 s; there is no key cache (`GET /v1/keys` on every tool call).
- **C-5** [API] The relays send exactly the §4.2 fields for every §5.2 row (browser sibling fields stripped, `credential_id` base64url, `public_key_options` unwrapped, the list a bare array, `null` for none), verified by exact-body assertions against a fake that decodes the top-level body strictly (the credential inside is a raw JSON value there, as in miranda-auth).
- **C-6** [LOGIC] Config `auth: {mode, url, token_env, ca_cert, cert_sha256}`; `mode` defaults to `local`; remote mode validates its fields at load and fails start-up on an empty token or an unreadable certificate; `New` makes no network call.
- **C-7** [LOGIC] Start-up `Users()` check: a `Warn` for every `users.yaml` user miranda-auth lacks; a failed call is one `Warn`; never fatal. In remote mode a `Warn` lists users whose ignored `password_hash` is still set, and a `Warn` names `storage.keyring_sqlite_path`/`storage.webauthn_sqlite_path` when it is set but names no file or one Miranda cannot stat (the backup would skip it silently).
- **C-8** [UI] A password login shows "wrong password" only for `INVALID_CREDENTIALS`; any other failure is "auth service unavailable". Statuses and texts for codes with no local counterpart: `RATE_LIMITED` → login page "too many attempts, try again in N min" (ru/be/en); `LAST_KEY_SLOT` → `409` and a profile-screen message; `ORIGIN_NOT_ALLOWED` → `403`; `UNKNOWN_CREDENTIAL` → `404`; `BAD_CREDENTIAL` at login → `400`; `WEBAUTHN_DISABLED` → `404 WEBAUTHN_DISABLED` on every passkey route; a passkey `403` never logs the profile screen out (`auth-fetch.js`), which names the origin refusal (`profile_passkey_origin_not_allowed`). A login form over 16 KB, a username over 256 bytes or a password over 4096 bytes is the wrong-password answer (`?error=1`) decided in Miranda, without a request.
- **C-9** [LOGIC] Logging: the 502 branches of webui `sessionCheckFailed` and httpapi `writeAuthError` log `Warn("auth: session check failed", "error", err)`; passwords, session tokens, the client token and keys never appear in a log line or an error (tests grep for them).
- **C-10** [UI] The login page during an outage (a session check that failed with anything but `ErrInvalidSession`, or a failed `Info`) renders the form with status 502, the "auth service unavailable" banner, no passkey button, and keeps the cookie.
- **C-11** [TEST] Integration tests run Miranda against the real miranda-auth binary (password login, PRF login, `KEY_LOCKED`, key lookup escaping, rate limit, origin refusal, the certificate pin, WebSocket auth, outage with an explicit tool failure, no secret in either service's log); stubbed outages are covered without the binary. `make check` runs them (`test-integration`) and fails, never skips, when the sibling repository is missing.
- **C-12** [OPS] A cutover runbook with placeholders only: fresh, checked re-copy of `keyring.db`/`webauthn.db`, the config switch (Miranda's and miranda-auth's, including `allowed_origins` and `per_client_global_max: 10`), an off-server copy of miranda-auth's config and `.env`, what the restarts do to unlocked keys, start-up log checks scoped to the current run with a failure → log line table, smoke checks (every origin, with where an origin refusal shows; the backup archive compared with miranda-auth's live files), an abort path, an exact rollback, the point of no return and what is kept until sign-off.
- **C-13** [GATE] Part 2 runs only after the owner's explicit confirmation; the last local-capable commit is tagged first (Task 13a); after Part 2 the rollback is redeploying that tag plus the config backup.
- **C-14** [LOGIC] Part 2 deletes exactly what is dead (`internal/authlocal`, `internal/session`, `internal/keyring`, `internal/webauthn`, `cmd/hashpw`, the local wiring, `password_hash`, the `webauthn:` config) after moving the one live use (`keyring.Wrap/Unwrap` in `internal/oauth2`); what stays is listed with its reason. The removed keys also leave the shipped `config.yaml.dist` and the docs, and the owner deletes them from the production config (Task 13b, backup first; Task 18 Step 5 checks it before deploying); the config loads with or without them (tests in Task 17).
- **C-15** [TEST] Plan B's characterization suites keep passing against the remote implementation (the web UI suites against the real miranda-auth, httpapi and agent_loop against the fake); every changed assertion and every removed test is listed with its reason.
- **C-16** [LOGIC] Gate per task: `make check` (fmt, lint, govulncheck, test with `-race`; from Task 10 test-integration) and `go mod tidy -diff`; stdlib only; no `go.mod` change in Part 1; in Part 2 only the go-webauthn lines (and the indirect modules only it needed) leave `go.mod`/`go.sum`, no other change.

---

## Behaviour after cutover: what changes for a user

Plan B's edge table compared today's local semantics with miranda-auth's. Once `auth.mode: remote` is on (Task 12), these apply; Task 15 pins them against the real service.

| # | Local (until cutover) | Remote (miranda-auth) | Pinned by |
|---|---|---|---|
| E1 | Any logout locks the user's key. | Only the logout that ends the user's last live key-bearing session locks it. | `TestChar_Logout_LocksKeyOnlyWithTheLastSession` (T15) |
| E2 | Expiry never locks; logging out an expired session doesn't either. | Expiry never locks (`keys.lock_on_expiry: false`). Logging out an expired session that the reaper (every minute) hasn't removed yet **does** lock the key when it was the user's last key-bearing session; only a session the reaper has already removed locks nothing (miranda-auth no longer knows the token, so the logout is a no-op). | `TestChar_Logout_AfterExpiryLocksTheKey` (T15) |
| R1 | No login rate limit. | 5 wrong passwords per user → that user's password login is refused for 15 min. 10 failed password logins across all users (unknown usernames included) → every Miranda password login is refused until the oldest of those 10 is 15 min old (sliding window; `per_client_global_max: 10`, Task 12 Step 6). Any failure through Miranda counts and the login page is reachable from outside, so ten requests per 15 min from anyone keep every household password login refused; recovery is a miranda-auth restart (which locks every key). Passkey login is never rate-limited. The page says "try again in N min". | `TestMirandaAuth_WrongPasswordAndRateLimit` (T10), `TestPasswordLogin_RateLimitedRedirectsWithTheMinutes` (T7); the global cap is miranda-auth's (Plan A) |
| R2 | A Miranda restart locks every key. | A Miranda restart locks nothing; a **miranda-auth** restart locks every key and ends every session. | §4.5; runbook Task 12 Step 12, Task 18 Step 6 |
| R3 | A session check can't fail. | During an outage: cookie checked in the last 60 s works; others get `502`, keep the cookie; login says "unavailable"; encrypted tool calls fail with "сервис авторизации недоступен". | `TestMirandaAuth_Outage` (T10) |
| R4 | A session ended elsewhere is gone at once. | A session ended by a miranda-auth restart keeps validating in Miranda for up to 60 s (cache), unless a passkey call hears `INVALID_SESSION` first (it evicts); a logout through Miranda is immediate (B-19), also when an introspection races it. Keys are always checked live. | `TestValidate_*`, `TestLogout_EvictsTheCachedSession`, `TestLogout_RacingIntrospectionIsNotCached` (T3), `TestPasskeys_InvalidSessionEvictsTheCachedSession` (T4) |
| E5 | Passkey delete never refuses. | `409 LAST_KEY_SLOT` if the passkey holds the last key slot (not reachable in normal operation: the password slot always exists). | `TestDeleteCredential_LastKeySlotIs409` (T7), `TestRelay_ListAndDelete` (T9) |
| E6 | Every failed passkey login is `401`. | `401` for an unknown/reused ceremony or a bad assertion; `400` for a body that is no assertion; `403` for a foreign origin. | `TestChar_PasskeyLogin_Failures` (T15), `TestMirandaAuth_PasskeyLoginFromAnotherOriginIs403` (T10) |
| E7 | Unknown credential in probe-begin → `500`. | `404`. | `TestChar_PasskeyProbe` (T15) |
| E9 | — | A login for a user miranda-auth knows and Miranda doesn't is logged out again and refused (Plan B, `dropOrphanSession`). | `TestLogin_SessionForUserMissingFromRegistryIsDropped` (Plan B) |
| L1 | Any length reaches the local password check. | A login form over 16 KB, a username over 256 bytes or a password over 4096 bytes is answered `?error=1` (wrong password) by Miranda without a request, so it is neither an "unavailable" (`400 BAD_REQUEST` over miranda-auth's 64 KB limit) nor a failure counted by the rate limits. | `TestRelay_PasswordLogin_OversizedNeverReachesTheService` (T9) |

Unchanged: the cookie (`miranda_session`, `HttpOnly`, `SameSite=Lax`, `Secure` per `web_ui.cookie_secure`, `Max-Age` from `expires_at`: production `session_ttl: 720h` equals today's 30 days), the redirects, the JSON shapes, the texts of every existing message.

---

## File Structure

| File | Action | Task | Responsibility |
|------|--------|------|---------------|
| `internal/config/config.go`, `auth_config_test.go`, `config/config.yaml.dist` | Modify/Create | 1, 17 | `auth:` section; Part 2: remote only, `password_hash`/`webauthn:` removed (from the structs, the dist file and its comments), storage paths re-documented; tests that a config directory loads with and without the removed keys |
| `internal/authclient/authtest/authtest.go`, `routes.go`, `authtest_test.go` | Create; modify | 2; 15 (`authtest.go`, `routes.go`), 16 (`authtest.go`) | In-memory TLS fake of the HTTP contract |
| `internal/authclient/client.go`, `cache.go`, `authenticator.go`, `sessions.go`, `client_test.go`, `authenticator_test.go` | Create; modify (comments) | 3; 17 | Transport, pinning, errors, cache (generation guard), login, introspection |
| `internal/authclient/passkeys.go`, `keys.go`, `passkeys_test.go`, `keys_test.go` | Create | 4 | Passkey management, key lookup |
| `internal/webui/auth.go`, `auth_seam_test.go`, `auth_outage_test.go` | Modify/Create | 5 | Session-check log; login page during an outage |
| `internal/httpapi/server.go`, `upload.go`, `auth_seam_test.go` | Modify | 6 | `writeAuthError` log |
| `internal/webui/{auth,webauthn,view}.go`, `templates/login.html`, `i18n/locales/*.json`, `static/js/webauthn.js`, `static/js/screens/profile.js`, `static/js/auth-fetch.js`, `auth_codes_test.go` | Modify/Create | 7 | Error-code statuses and texts; a passkey `403` stays on the profile screen |
| `cmd/miranda/auth_wiring.go`, `auth_wiring_test.go`, `main.go` | Create/Modify | 8, 17 | `auth.mode` wiring, users check, missing or unreadable backup-source warning |
| `internal/webui/relay_test.go`, `internal/webui/auth.go` | Create/Modify | 9 | §5.2 relay rows end to end; login length caps |
| `internal/authclient/authtest/binary.go`, `binary_test.go`, `test/integration/miranda_auth_test.go`, `Makefile` | Create/Modify | 10; 15 (`binary.go`: `SessionTTL`) | Real-binary helper (retries a taken port), integration tests, `make test-integration` (prints the miranda-auth commit); `make check` runs it |
| `README.md` | Modify | 11, 18 | T11: auth mode remote, what `make check` now runs; T18: local-auth docs dropped, "Restoring from a backup" rewritten for miranda-auth's databases and config, the 60 s cached session during an outage and both login rate limits |
| `internal/auth/auth.go`, `internal/authlocal/authlocal.go`, `internal/webui/auth.go` (comments) | Modify | 11; 17 (`internal/auth`, other comments) | Doc comments |
| — (host) | — | 12 | Cutover runbook |
| — (git tag, host binary copy, rollback notes) | — | 13a | Rollback anchor |
| — (production config) | — | 13b | The owner deletes `password_hash` and `webauthn:` from the production config |
| `internal/oauth2/crypto.go`, `crypto_test.go`, `crypto_compat_test.go`, `store.go` | Create/Modify | 14 | AES-GCM helpers copied from `internal/keyring` |
| `internal/webui/characterization*_test.go`, `internal/httpapi/*_test.go`, `internal/agent_loop/{characterization_keys,agent_loop_keyring}_test.go` | Modify | 15 | Characterization onto the remote implementation |
| `internal/webui/webui_test.go`, `notifications_test.go`, `webauthn_test.go` | Modify/Delete | 16 | Unit tests onto authtest |
| `internal/{authlocal,session,keyring,webauthn}/`, `cmd/hashpw/`, `go.mod`, `go.sum` | Delete/Modify | 17 | Removal |
| `docs/adr/auth-service.md`, `docs/adr/{encryption,oauth2-layer}.md`, `internal/{mcp,notify}/CLAUDE.md` | Create/Modify | 18 | ADR and docs (`webauthn.*` named as miranda-auth's settings) |
| — (host) | — | 18 Steps 5–7 | Pre-deploy grep, deploy, post-deploy and backup checks, sign-off and retention cleanup |

**Dependencies (blockedBy):**
- T1, T2, T5, T6 need nothing and are independent by file disjointness (they may run in parallel; the verified replay ran them in numeric order).
- T3 needs T2; T4 needs T3.
- T7 needs T5 (same files).
- T8 needs T1 and T4.
- T9 needs T4 and T7 (it also changes `internal/webui/auth.go`, after T7). T10 needs T8 and T9. T11 needs T1–T10.
- T12 (owner, on the host) needs T1–T11 merged to `master`; its Step 2 deploys them.
- **Gate: owner's explicit confirmation after T12.**
- T13a (tag, host binary copy, rollback notes) needs the gate. T13b (the owner, on the host: delete `password_hash` and `webauthn:` from the production config, with the Part 1 binary) needs T13a and blocks T18 Step 5 (the Part 2 deploy).
- T14 and T15 need T13a (they add no deletions) and may run in parallel. T16 needs T15. T17 needs T13a, T14, T15, T16. T18 needs T17; its Step 5 also needs T13b.

**Test time:** `make test` ~1 min (unchanged). `make test-integration` ~1 min: building miranda-auth ~10 s, then the whole suite with the real-service tests (each starts its own miranda-auth, ~0.1 s; the web UI characterization tests run Argon2id). `make check` runs `test-integration` instead of `test`, so it takes about as long as before plus the build (govulncheck adds well under a minute).

---

# Part 1 — Phase 3: remote client (Tasks 1–11) and the cutover runbook (Task 12)

### Task 1: `auth` config section

**Files:**
- Modify: `internal/config/config.go`, `config/config.yaml.dist`
- Create: `internal/config/auth_config_test.go`

**Dependencies:** none

`auth.mode` defaults to `local`, so nothing changes until an operator sets `remote`. Remote mode is validated at start-up: an `https` URL with a host, a `token_env`, a `ca_cert`. `cert_sha256` is optional. The token's environment variable is `MIRANDA_AUTH_CLIENT_TOKEN` by default, deliberately not `MIRANDA_AUTH_TOKEN`: that name is already Miranda's own bearer token for `/api/v1/input` (`server.auth_token_env`).

- [ ] **Step 1: Write the failing test**

`internal/config/auth_config_test.go`:

```go
package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func loadYAML(t *testing.T, content string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return Load(path)
}

func TestDefault_AuthModeIsLocal(t *testing.T) {
	cfg := Default()
	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
	require.Equal(t, "MIRANDA_AUTH_CLIENT_TOKEN", cfg.Auth.TokenEnv)
}

func TestLoad_AuthRemote(t *testing.T) {
	cfg, err := loadYAML(t, `
auth:
  mode: remote
  url: "https://127.0.0.1:8795"
  ca_cert: "data/miranda-auth-cert.pem"
  cert_sha256: "ab:cd"
`)
	require.NoError(t, err)
	require.Equal(t, AuthConfig{
		Mode:       AuthModeRemote,
		URL:        "https://127.0.0.1:8795",
		TokenEnv:   "MIRANDA_AUTH_CLIENT_TOKEN",
		CACert:     "data/miranda-auth-cert.pem",
		CertSHA256: "ab:cd",
	}, cfg.Auth)
}

func TestLoad_AuthRejectsBadConfig(t *testing.T) {
	for name, yaml := range map[string]string{
		"unknown mode": "auth: {mode: ldap}",
		"no url":       "auth: {mode: remote, ca_cert: c.pem}",
		"plain http":   `auth: {mode: remote, url: "http://127.0.0.1:8795", ca_cert: c.pem}`,
		"no host":      `auth: {mode: remote, url: "https://", ca_cert: c.pem}`,
		"no token_env": `auth: {mode: remote, url: "https://127.0.0.1:8795", ca_cert: c.pem, token_env: ""}`,
		"no ca_cert":   `auth: {mode: remote, url: "https://127.0.0.1:8795"}`,
	} {
		_, err := loadYAML(t, yaml)
		require.Error(t, err, name)
		require.Contains(t, err.Error(), "auth.", name)
	}
}

func TestLoad_AuthLocalIgnoresRemoteFields(t *testing.T) {
	cfg, err := loadYAML(t, `auth: {mode: local, url: "not a url"}`)
	require.NoError(t, err)
	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
}
```

- [ ] **Step 2: Run it and watch it fail**

Run: `go test ./internal/config/ -run Auth`
Expected: the build fails: `undefined: AuthModeLocal`, `cfg.Auth undefined`, `undefined: AuthConfig`.

- [ ] **Step 3: Implement**

~~~diff
diff --git a/config/config.yaml.dist b/config/config.yaml.dist
--- a/config/config.yaml.dist
+++ b/config/config.yaml.dist
@@ -696,6 +696,25 @@ redact:
   extra_patterns: []
   # - 'ACME-(\d{6})'
 
+# Who verifies logins, validates sessions, manages passkeys and releases
+# encryption keys.
+#   local  — in-process: users[].password_hash below, Miranda's own session
+#            store, data/keyring.db and data/webauthn.db (the default).
+#   remote — miranda-auth over HTTPS (a separate service on the same host).
+#            users[].password_hash and the webauthn section are then unused:
+#            the hashes, passkeys and keys live in miranda-auth.
+auth:
+  mode: local
+  # remote only:
+  url: "https://127.0.0.1:8795"         # miranda-auth's http_addr, https only
+  token_env: MIRANDA_AUTH_CLIENT_TOKEN  # env var holding Miranda's client token
+  # miranda-auth's self-signed data/tls/cert.pem, copied here. Its SANs must
+  # include the host in url (127.0.0.1 and localhost by default).
+  ca_cert: "data/tls/miranda-auth-cert.pem"
+  # Optional second pin: SHA-256 of the certificate's DER bytes, hex
+  # (`openssl x509 -in cert.pem -outform DER | sha256sum`). Empty = off.
+  cert_sha256: ""
+
 # Web UI login is mandatory — with no users listed here, the dashboard is
 # unreachable (fails closed by design, not a bug). Generate a password hash
 # with `go run ./cmd/hashpw <password>`; plaintext passwords are never
diff --git a/internal/config/config.go b/internal/config/config.go
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -5,6 +5,7 @@ package config
 
 import (
 	"fmt"
+	"net/url"
 	"os"
 	"strings"
 
@@ -34,9 +35,43 @@ type Config struct {
 	OAuth      OAuthConfig      `yaml:"oauth"`
 	Backup     BackupConfig     `yaml:"backup"`
 	Redact     RedactConfig     `yaml:"redact"`
+	Auth       AuthConfig       `yaml:"auth"`
 	Users      []UserConfig     `yaml:"users"`
 }
 
+// Auth modes (AuthConfig.Mode).
+const (
+	// AuthModeLocal verifies logins in-process: password_hash from
+	// users.yaml, Miranda's own session store, keyring and passkeys
+	// (internal/authlocal).
+	AuthModeLocal = "local"
+	// AuthModeRemote delegates them to miranda-auth over HTTPS
+	// (internal/authclient).
+	AuthModeRemote = "remote"
+)
+
+// AuthConfig selects who verifies logins, validates sessions, manages
+// passkeys and releases encryption keys (docs: the miranda-auth extraction
+// plan, Phase 3). Only Mode matters in local mode.
+type AuthConfig struct {
+	// Mode is "local" (default) or "remote".
+	Mode string `yaml:"mode"`
+	// URL is miranda-auth's base URL, e.g. "https://127.0.0.1:8795".
+	// Must be https: passwords, PRF outputs and master keys cross it.
+	URL string `yaml:"url"`
+	// TokenEnv names the environment variable holding Miranda's client
+	// token for miranda-auth — never the token itself.
+	TokenEnv string `yaml:"token_env"`
+	// CACert is the PEM file miranda-auth's certificate is verified
+	// against: its self-signed data/tls/cert.pem, copied to Miranda's host
+	// directory. The certificate must name the host in URL.
+	CACert string `yaml:"ca_cert"`
+	// CertSHA256 optionally pins miranda-auth's certificate by the SHA-256
+	// of its DER bytes, as hex (colons allowed): `openssl x509 -in
+	// cert.pem -outform DER | sha256sum`. Checked in addition to CACert.
+	CertSHA256 string `yaml:"cert_sha256"`
+}
+
 // UserConfig is one login account for the web UI, and doubles as the
 // canonical identity for history/memory: the same Username is used as the
 // user_id key regardless of whether a turn arrives via an authenticated web
@@ -1319,6 +1354,10 @@ func Default() Config {
 			},
 			ExtraPatterns: nil,
 		},
+		Auth: AuthConfig{
+			Mode:     AuthModeLocal,
+			TokenEnv: "MIRANDA_AUTH_CLIENT_TOKEN",
+		},
 		// No default Users: web UI login is mandatory and fails closed until
 		// config.yaml lists at least one account (see internal/users).
 		Users: nil,
@@ -1429,9 +1468,35 @@ func Load(paths ...string) (Config, error) {
 	if err := validateOrchestrator(cfg.Agent); err != nil {
 		return cfg, err
 	}
+	if err := validateAuth(cfg.Auth); err != nil {
+		return cfg, err
+	}
 	return cfg, nil
 }
 
+// validateAuth rejects an unknown auth.mode and an incomplete remote
+// config at startup, instead of failing every login later.
+func validateAuth(a AuthConfig) error {
+	switch a.Mode {
+	case AuthModeLocal:
+		return nil
+	case AuthModeRemote:
+	default:
+		return fmt.Errorf("config: auth.mode %q is not one of %q, %q", a.Mode, AuthModeLocal, AuthModeRemote)
+	}
+	u, err := url.Parse(a.URL)
+	if err != nil || u.Scheme != "https" || u.Host == "" {
+		return fmt.Errorf("config: auth.mode remote needs auth.url as https://host:port, got %q", a.URL)
+	}
+	if a.TokenEnv == "" {
+		return fmt.Errorf("config: auth.mode remote needs auth.token_env")
+	}
+	if a.CACert == "" {
+		return fmt.Errorf("config: auth.mode remote needs auth.ca_cert (miranda-auth's data/tls/cert.pem)")
+	}
+	return nil
+}
+
 // validateOrchestrator rejects an unknown agent.orchestrator value — a typo
 // must fail at startup instead of silently falling back to the miranda
 // orchestrator and leaving the operator wondering why nothing changed.
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/config/ -race`
Expected: `ok` (including `TestLoad_OrchestratorDefaultsToMiranda`, which loads `config/config.yaml.dist`).

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/config/config.go internal/config/auth_config_test.go config/config.yaml.dist
git commit -m "Add the auth config section (mode local|remote)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 2: `authtest` — an in-memory fake of miranda-auth's HTTP API

**Files:**
- Create: `internal/authclient/authtest/authtest.go`, `internal/authclient/authtest/routes.go`, `internal/authclient/authtest/authtest_test.go`

**Dependencies:** none (parallel with Task 1)

The client's tests, the relay tests (Task 9) and, after Phase 5, every web UI and httpapi test need a miranda-auth that runs in-process. `authtest` serves the §4.2 contract over `httptest.NewTLSServer`. It is not a second miranda-auth: passwords are compared in plain text, keys are fixed per user, passkey ceremonies are canned. It does reproduce what a relay can get wrong: the bearer check, **strict decoding of the top-level body** (`DisallowUnknownFields`, as miranda-auth's `decodeJSON`: an unknown top-level field is `400 BAD_REQUEST`; the `credential` inside is a `json.RawMessage` there as in miranda-auth, which ignores unknown fields in it, so a browser field left in the credential is caught by the tests' exact-body `JSONEq` assertions on `Requests`, not by the fake), the response shapes and codes, and production's key lifecycle (`keys.lock_on_expiry: false`: a password login unlocks, logout of the last key-bearing session locks). `Requests` records bodies, `Respond` replaces any answer, `SetDown` closes every connection unanswered. It imports nothing from Miranda, so `internal/authclient`'s own (in-package) tests can use it without an import cycle. Its package doc lists where it differs from the real service on purpose (passkey login always key-bearing, `Create` never, `login/begin` refuses any body, the body decoded before the passkeys-enabled check, no origin or credential checks, logout of a long-expired key-bearing session always locks, no login rate limiter and no `key_release` check, `GET /v1/keys/a/b` a prefix match where the real service answers `404`, `credential_id` not validated as base64url); the web UI characterization tests and `test/integration` run those flows against the real binary. Like miranda-auth's `decodeJSON`, nothing but whitespace may follow the body (`{"username":"alex"}}` is `400`), and the bearer check refuses a missing header and a lower-case `bearer` scheme. (Those three points came from the Task 2 review: follow-up commit `2abdf83` in the executed branch, folded in here.)

- [ ] **Step 1: Write the failing test**

`internal/authclient/authtest/authtest_test.go`:

```go
package authtest

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type caller struct {
	t    *testing.T
	s    *Server
	http *http.Client
}

func newCaller(t *testing.T) *caller {
	s := New(t)
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(s.CertPEM))
	return &caller{t: t, s: s, http: &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}}
}

// call sends body (may be "") and returns the status and response body.
func (c *caller) call(method, path, body, token string) (int, string) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.s.URL+path, strings.NewReader(body))
	require.NoError(c.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func TestServer_ChecksTheClientToken(t *testing.T) {
	c := newCaller(t)
	status, body := c.call(http.MethodGet, "/v1/info", "", "wrong")
	require.Equal(t, http.StatusUnauthorized, status)
	require.Contains(t, body, `"UNAUTHORIZED_CLIENT"`)

	for _, header := range []string{"", "bearer " + c.s.Token} {
		req, err := http.NewRequest(http.MethodGet, c.s.URL+"/v1/info", nil)
		require.NoError(t, err)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		resp, err := c.http.Do(req)
		require.NoError(t, err)
		out, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, "header %q", header)
		require.Contains(t, string(out), `"UNAUTHORIZED_CLIENT"`)
	}
}

func TestServer_DecodesStrictly(t *testing.T) {
	c := newCaller(t)
	c.s.AddUser("alex", "Alex", "pw")
	status, body := c.call(http.MethodPost, "/v1/login/password", `{"username":"alex","password":"pw","ceremonyId":"x"}`, c.s.Token)
	require.Equal(t, http.StatusBadRequest, status)
	require.Contains(t, body, `"BAD_REQUEST"`)
	for _, trailing := range []string{`{"username":"alex"}}`, `{"username":"alex"}]`} {
		status, _ = c.call(http.MethodPost, "/v1/login/password", trailing, c.s.Token)
		require.Equal(t, http.StatusBadRequest, status, trailing)
	}
	status, _ = c.call(http.MethodPost, "/v1/webauthn/login/begin", `{}`, c.s.Token)
	require.Equal(t, http.StatusBadRequest, status, "login/begin takes no body")
}

func TestServer_SessionAndKeyLifecycle(t *testing.T) {
	c := newCaller(t)
	c.s.AddUser("alex", "Alex", "pw")

	status, body := c.call(http.MethodPost, "/v1/login/password", `{"username":"alex","password":"pw"}`, c.s.Token)
	require.Equal(t, http.StatusOK, status)
	var login struct {
		SessionToken string `json:"session_token"`
		KeyBearing   bool   `json:"key_bearing"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &login))
	require.True(t, login.KeyBearing)
	require.True(t, c.s.KeyUnlocked("alex"))

	_, body = c.call(http.MethodPost, "/v1/sessions/introspect", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.Contains(t, body, `"active":true`)
	status, _ = c.call(http.MethodGet, "/v1/keys/alex", "", c.s.Token)
	require.Equal(t, http.StatusOK, status)

	_, body = c.call(http.MethodPost, "/v1/logout", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.JSONEq(t, `{}`, body)
	require.False(t, c.s.KeyUnlocked("alex"), "the last key-bearing session ended")
	status, body = c.call(http.MethodGet, "/v1/keys/alex", "", c.s.Token)
	require.Equal(t, http.StatusConflict, status)
	require.Contains(t, body, `"KEY_LOCKED"`)
	_, body = c.call(http.MethodPost, "/v1/sessions/introspect", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.JSONEq(t, `{"active":false}`, body)
}

func TestServer_RespondDownAndWebAuthnSwitch(t *testing.T) {
	c := newCaller(t)
	c.s.Respond(http.MethodGet, "/v1/info", Response{Status: 500, Body: `{"error":{"code":"INTERNAL","message":"m"}}`})
	status, _ := c.call(http.MethodGet, "/v1/info", "", c.s.Token)
	require.Equal(t, 500, status)
	require.Equal(t, 1, c.s.Calls(http.MethodGet, "/v1/info"))

	c.s.SetWebAuthn(false)
	status, body := c.call(http.MethodPost, "/v1/webauthn/login/begin", "", c.s.Token)
	require.Equal(t, http.StatusNotFound, status)
	require.Contains(t, body, `"WEBAUTHN_DISABLED"`)

	c.s.SetDown(true)
	req, err := http.NewRequest(http.MethodGet, c.s.URL+"/v1/info", nil)
	require.NoError(t, err)
	resp, err := c.http.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err, "down: the connection closes without an answer")
}
```

- [ ] **Step 2: Run it and watch it fail**

Run: `go test ./internal/authclient/authtest/`
Expected: the build fails: `undefined: Server`, `undefined: New`, `undefined: Response`.

- [ ] **Step 3: Implement**

`internal/authclient/authtest/authtest.go`:

```go
// Package authtest is an in-memory stand-in for miranda-auth's HTTP API
// (extraction plan §4.2), served over TLS by httptest, for Miranda's tests.
// It is not a second implementation of miranda-auth: passwords are compared
// in plain text, keys are fixed per user and passkey ceremonies are not
// verified (their answers are canned). What it does reproduce exactly is
// what Miranda's client and relays depend on:
//   - the bearer-token check (401 UNAUTHORIZED_CLIENT);
//   - strict decoding of the top-level request body: an unknown field or
//     a body that is not one JSON object is 400 BAD_REQUEST, as
//     miranda-auth answers. The credential itself is a json.RawMessage
//     here and in miranda-auth, which ignores unknown fields inside it, so
//     a browser field left inside the credential is not refused: tests pin
//     the exact bodies sent instead (JSONEq on Requests);
//   - the response shapes, status codes and error codes;
//   - session introspection, logout and the key lifecycle of production's
//     keys.lock_on_expiry: false (a password login unlocks the key; logout
//     of the user's last live key-bearing session locks it).
//
// Where it differs from the real service, on purpose: a passkey login
// (login/finish, after SetPasskeyUser) is always key-bearing, as a PRF
// login; Create is never key-bearing; login/begin refuses any body; the
// body is decoded before the passkeys-enabled check; nothing checks an
// origin, a challenge or a credential. Also: logout of a long-expired
// key-bearing session always locks the key (the fake has no reaper; the real
// service locks nothing once the reaper or a later login removed the
// session; pinned against the real binary in Task 15); there is no login
// rate limiter and no key_release check (429/403 only through Respond); a
// body of null is accepted by both; GET /v1/keys/a/b is a prefix match here
// (409 KEY_LOCKED) but 404 NOT_FOUND in the real service; credential_id is
// not validated as base64url (the real service answers 400 BAD_REQUEST; the
// relays' exact-body assertions and the real-binary tests cover it). The web UI characterization tests
// and test/integration run the same flows against the real binary
// (StartBinary), which covers those paths.
//
// Every request body is recorded (Requests), any endpoint's answer can be
// replaced (Respond), and SetDown makes every call a transport failure.
// Tests against the real service live in test/integration. This package
// imports nothing from Miranda, so internal/authclient's own tests can use
// it: build the client from URL, Token and CertPEM.
package authtest

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Request is one call the server received.
type Request struct {
	Method string
	Path   string
	Body   []byte
}

// Response is a canned answer for Respond.
type Response struct {
	Status int
	Body   string            // JSON; empty for none
	Header map[string]string // e.g. {"Retry-After": "120"}
}

type user struct {
	fullName string
	password string
	key      []byte
}

type session struct {
	username   string
	expiresAt  time.Time
	keyBearing bool
}

// Server is the fake. Methods are safe for concurrent use.
type Server struct {
	// URL is the https base URL.
	URL string
	// CertPEM is the server certificate, for authclient.Options.CACertPEM.
	CertPEM []byte
	// Token is the client token the server accepts.
	Token string

	srv *httptest.Server

	mu          sync.Mutex
	order       []string
	users       map[string]*user
	sessions    map[string]*session
	unlocked    map[string]bool
	webauthn    bool
	ttl         time.Duration
	passkeyUser string
	canned      map[string]Response
	requests    []Request
	down        bool
}

// New starts a server with passkeys enabled, a 1 h session TTL and no
// users; it stops when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		Token:    randomString(),
		users:    make(map[string]*user),
		sessions: make(map[string]*session),
		unlocked: make(map[string]bool),
		webauthn: true,
		ttl:      time.Hour,
		canned:   make(map[string]Response),
	}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	s.URL = s.srv.URL
	s.CertPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.srv.Certificate().Raw})
	return s
}

// AddUser configures a user with a password and a fixed random key.
func (s *Server) AddUser(username, fullName, password string) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[username]; !ok {
		s.order = append(s.order, username)
	}
	s.users[username] = &user{fullName: fullName, password: password, key: key}
}

// SetWebAuthn switches passkeys on or off (GET /v1/info, and every
// /v1/webauthn/* call answers 404 WEBAUTHN_DISABLED while off).
func (s *Server) SetWebAuthn(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.webauthn = enabled
}

// SetSessionTTL sets the lifetime of sessions created from now on.
func (s *Server) SetSessionTTL(ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ttl = ttl
}

// SetPasskeyUser makes POST /v1/webauthn/login/finish succeed as username
// (a key-bearing session, as a PRF login), whatever the credential.
// Empty (the default) answers 401 INVALID_ASSERTION.
func (s *Server) SetPasskeyUser(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passkeyUser = username
}

// Respond replaces the answer for method and path (e.g. "POST",
// "/v1/login/password") after the token check and strict decoding.
func (s *Server) Respond(method, path string, r Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canned[method+" "+path] = r
}

// SetDown makes every call fail at the transport (the connection is
// closed without an answer) until SetDown(false).
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Requests returns the bodies received for method and path, oldest first.
func (s *Server) Requests(method, path string) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out [][]byte
	for _, r := range s.requests {
		if r.Method == method && r.Path == path {
			out = append(out, r.Body)
		}
	}
	return out
}

// Calls counts the requests received for method and path.
func (s *Server) Calls(method, path string) int {
	return len(s.Requests(method, path))
}

// Create starts a session for username directly, without a login and
// without unlocking anything (like internal/session.Store.Create).
func (s *Server) Create(username string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[username]; !ok {
		return "", errors.New("authtest: unknown user " + username)
	}
	return s.createLocked(username, false), nil
}

// Expire makes token's session expired now.
func (s *Server) Expire(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[token]; ok {
		sess.expiresAt = time.Now().Add(-time.Second)
	}
}

// KeyUnlocked reports whether username's key is unlocked.
func (s *Server) KeyUnlocked(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unlocked[username]
}

// Key returns username's master key (to compare with what a client got).
func (s *Server) Key(username string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[username]; ok {
		return bytes.Clone(u.key)
	}
	return nil
}

func (s *Server) createLocked(username string, keyBearing bool) string {
	token := randomString()
	s.sessions[token] = &session{username: username, expiresAt: time.Now().Add(s.ttl), keyBearing: keyBearing}
	if keyBearing {
		s.unlocked[username] = true
	}
	return token
}

// liveLocked returns token's live session.
func (s *Server) liveLocked(token string) (*session, bool) {
	sess, ok := s.sessions[token]
	if !ok || !time.Now().Before(sess.expiresAt) {
		return nil, false
	}
	return sess, true
}

func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// serve is the whole API.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	down := s.down
	s.mu.Unlock()
	if down {
		hijackAndClose(w)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		_, _ = io.WriteString(w, "ok\n")
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.Token {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED_CLIENT", "invalid client token")
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))

	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Body: body})

	route, ok := routes[r.Method+" "+routeKey(r.URL.Path)]
	if !ok {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such endpoint")
		return
	}
	var req any
	if route.newRequest != nil {
		req = route.newRequest()
	}
	if req != nil && !decodeStrict(body, req) {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body")
		return
	}
	if req == nil && len(bytes.TrimSpace(body)) > 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "this endpoint takes no body")
		return
	}
	if c, ok := s.canned[r.Method+" "+r.URL.Path]; ok {
		for k, v := range c.Header {
			w.Header().Set(k, v)
		}
		if c.Body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(c.Status)
		_, _ = io.WriteString(w, c.Body)
		return
	}
	route.handle(s, w, r, req)
}

// routeKey folds /v1/keys/{username} into one route.
func routeKey(path string) string {
	if strings.HasPrefix(path, "/v1/keys/") {
		return "/v1/keys/"
	}
	return path
}

func hijackAndClose(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
			return
		}
	}
	panic(http.ErrAbortHandler)
}

func decodeStrict(body []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return false
	}
	// As miranda-auth's decodeJSON: nothing but whitespace may follow.
	return errors.Is(dec.Decode(&struct{}{}), io.EOF)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
```

`internal/authclient/authtest/routes.go`:

```go
package authtest

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Request bodies, decoded strictly: exactly the §4.2 fields.
type (
	passwordLogin struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	loginFinish struct {
		ChallengeID string          `json:"challenge_id"`
		Credential  json.RawMessage `json:"credential"`
	}
	tokenOnly struct {
		SessionToken string `json:"session_token"`
	}
	registerFinish struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
		Nickname     string          `json:"nickname"`
	}
	credentialRef struct {
		SessionToken string `json:"session_token"`
		CredentialID string `json:"credential_id"`
	}
	probeFinish struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
	}
)

type route struct {
	newRequest func() any // nil: the endpoint takes no body
	handle     func(s *Server, w http.ResponseWriter, r *http.Request, req any)
}

type userView struct {
	Username string `json:"username"`
	FullName string `json:"full_name,omitempty"`
}

// passkeyRoute wraps a /v1/webauthn/* handler: 404 WEBAUTHN_DISABLED while
// passkeys are off, then (when session is set) 401 INVALID_SESSION for a
// dead session_token.
func passkeyRoute(newRequest func() any, session func(any) string, h func(s *Server, w http.ResponseWriter, req any)) route {
	return route{newRequest: newRequest, handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
		if !s.webauthn {
			writeError(w, http.StatusNotFound, "WEBAUTHN_DISABLED", "passkeys are disabled")
			return
		}
		if session != nil {
			if _, ok := s.liveLocked(session(req)); !ok {
				writeError(w, http.StatusUnauthorized, "INVALID_SESSION", "session is not active")
				return
			}
		}
		h(s, w, req)
	}}
}

func tokenOf(req any) string {
	switch v := req.(type) {
	case *tokenOnly:
		return v.SessionToken
	case *registerFinish:
		return v.SessionToken
	case *credentialRef:
		return v.SessionToken
	case *probeFinish:
		return v.SessionToken
	}
	return ""
}

var routes = map[string]route{
	"GET /v1/info": {handle: func(s *Server, w http.ResponseWriter, _ *http.Request, _ any) {
		writeJSON(w, http.StatusOK, map[string]bool{"webauthn_enabled": s.webauthn})
	}},
	"GET /v1/users": {handle: func(s *Server, w http.ResponseWriter, _ *http.Request, _ any) {
		list := make([]userView, 0, len(s.order))
		for _, name := range s.order {
			list = append(list, userView{Username: name, FullName: s.users[name].fullName})
		}
		writeJSON(w, http.StatusOK, map[string]any{"users": list})
	}},
	"POST /v1/login/password": {
		newRequest: func() any { return &passwordLogin{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			in := req.(*passwordLogin)
			u, ok := s.users[in.Username]
			if !ok || u.password != in.Password {
				writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
				return
			}
			s.writeSession(w, in.Username, s.createLocked(in.Username, true))
		},
	},
	"POST /v1/webauthn/login/begin": passkeyRoute(nil, nil, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{
			"challenge_id":       "ceremony-1",
			"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "Y2hhbGxlbmdl"}},
		})
	}),
	"POST /v1/webauthn/login/finish": passkeyRoute(func() any { return &loginFinish{} }, nil, func(s *Server, w http.ResponseWriter, _ any) {
		if s.passkeyUser == "" {
			writeError(w, http.StatusUnauthorized, "INVALID_ASSERTION", "passkey login failed")
			return
		}
		s.writeSession(w, s.passkeyUser, s.createLocked(s.passkeyUser, true))
	}),
	"POST /v1/sessions/introspect": {
		newRequest: func() any { return &tokenOnly{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			sess, ok := s.liveLocked(req.(*tokenOnly).SessionToken)
			if !ok {
				writeJSON(w, http.StatusOK, map[string]bool{"active": false})
				return
			}
			out := map[string]any{
				"active":     true,
				"user":       userView{Username: sess.username, FullName: s.users[sess.username].fullName},
				"expires_at": sess.expiresAt.UTC().Format(time.RFC3339Nano),
			}
			if sess.keyBearing {
				out["key_bearing"] = true
			}
			writeJSON(w, http.StatusOK, out)
		},
	},
	"POST /v1/logout": {
		newRequest: func() any { return &tokenOnly{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			token := req.(*tokenOnly).SessionToken
			if sess, ok := s.sessions[token]; ok {
				delete(s.sessions, token)
				if sess.keyBearing && !s.hasLiveKeyBearingLocked(sess.username) {
					s.unlocked[sess.username] = false
				}
			}
			writeJSON(w, http.StatusOK, struct{}{})
		},
	},
	"GET /v1/keys/": {handle: func(s *Server, w http.ResponseWriter, r *http.Request, _ any) {
		name := strings.TrimPrefix(r.URL.Path, "/v1/keys/")
		u, ok := s.users[name]
		if !ok || !s.unlocked[name] {
			writeError(w, http.StatusConflict, "KEY_LOCKED", "the user's key is not unlocked")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"key_hex": hex.EncodeToString(u.key)})
	}},
	"POST /v1/webauthn/register/begin": passkeyRoute(func() any { return &tokenOnly{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "cmVn"}}})
	}),
	"POST /v1/webauthn/register/finish": passkeyRoute(func() any { return &registerFinish{} }, tokenOf, func(_ *Server, w http.ResponseWriter, req any) {
		writeJSON(w, http.StatusOK, map[string]string{
			"id": "Y3JlZC0x", "nickname": req.(*registerFinish).Nickname, "transports": "internal", "created_at": "2026-12-11T10:00:00Z",
		})
	}),
	"POST /v1/webauthn/register/probe-begin": passkeyRoute(func() any { return &credentialRef{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "cHJvYmU"}}})
	}),
	"POST /v1/webauthn/register/probe-finish": passkeyRoute(func() any { return &probeFinish{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		w.WriteHeader(http.StatusNoContent)
	}),
	"POST /v1/webauthn/credentials/list": passkeyRoute(func() any { return &tokenOnly{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"credentials": []any{}})
	}),
	"POST /v1/webauthn/credentials/delete": passkeyRoute(func() any { return &credentialRef{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		w.WriteHeader(http.StatusNoContent)
	}),
}

func (s *Server) writeSession(w http.ResponseWriter, username, token string) {
	sess := s.sessions[token]
	writeJSON(w, http.StatusOK, map[string]any{
		"session_token": token,
		"expires_at":    sess.expiresAt.UTC().Format(time.RFC3339Nano),
		"key_bearing":   sess.keyBearing,
		"user":          userView{Username: username, FullName: s.users[username].fullName},
	})
}

func (s *Server) hasLiveKeyBearingLocked(username string) bool {
	now := time.Now()
	for _, sess := range s.sessions {
		if sess.username == username && sess.keyBearing && now.Before(sess.expiresAt) {
			return true
		}
	}
	return false
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/authclient/authtest/ -race`
Expected: `ok`.

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/authclient/authtest
git commit -m "Add authtest, an in-memory fake of miranda-auth's HTTP API" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 3: `authclient` — transport, pinning, error mapping, `Authenticator` and `SessionValidator`

**Files:**
- Create: `internal/authclient/client.go`, `cache.go`, `authenticator.go`, `sessions.go`, `client_test.go`, `authenticator_test.go`

**Dependencies:** Task 2

One `*Client` implements the interfaces (this task: `Authenticator` and `SessionValidator`; Task 4 adds the other two), so B-19 holds by construction: there is exactly one HTTP client and one introspection cache, and `Logout` evicts the token from it **before** calling `POST /v1/logout` (a failed logout then re-checks on the next request instead of serving the stale entry).

- **TLS:** only the PEM in `auth.ca_cert` is trusted (`RootCAs`, never the system roots); `cert_sha256`, when set, also pins the leaf's SHA-256 in `VerifyConnection`. `Proxy` is off (a loopback service). `New` re-checks its own inputs (an `https` URL with a host, a non-empty token, a PEM certificate, a well-formed `cert_sha256`), since a hand-built config skips `config.Load`'s validation.
- **No redirects (review finding):** `CheckRedirect` returns `http.ErrUseLastResponse`: miranda-auth never redirects, and following one would carry the bearer token elsewhere; a `3xx` is a non-contract answer (`ErrUnavailable`). A `Timeout` of 0 **or less** means `DefaultTimeout`; an error body with an empty `message` still gives an error whose text is the sentinel's.
- **Errors:** `auth.FromCode` maps every code. Transport failures, non-contract bodies (an HTML 502), unknown codes and the four misconfiguration codes (`UNAUTHORIZED_CLIENT`, `FORBIDDEN`, `BAD_REQUEST`, `NOT_FOUND`) are `ErrUnavailable` with the specific sentinel still in the chain; the misconfiguration codes are also logged at `Error` (method, path, status, code; never a body or a token). So a wrong client token reads as "auth service unavailable", never as "wrong password". `RATE_LIMITED` is `*auth.RateLimitedError` with `Retry-After` (seconds; missing or garbage: 1 min).
- **Cache:** positive introspections only, keyed by SHA-256 of the token, value without the token, for `min(60 s, expires_at)`. A login primes it. `Info` is cached 60 s; failures are never cached.
- **Races with a logout (review finding):** every `evict` starts a new cache generation. `Validate` reads the generation before calling the service and stores the answer with `putIfCurrent`, which drops it if any evict happened meanwhile, so an "active" answered before a logout but returned after it is not cached. `Logout` evicts before **and after** its call (a `defer`, so also when the call fails), which drops an "active" a `Validate` cached while the logout was in flight. An inactive answer evicts too.
- **`INVALID_SESSION` evicts (review finding):** every call that carries a session token goes through `doSession`, which evicts the token when miranda-auth answers `INVALID_SESSION`; Task 4's passkey calls use it, so the page guard and the API agree at once (no `/login` ↔ `/` bounce for up to a minute).

The race tests hold one request at a fixed point with the test helper `pause(t, c, path, before)`: it wraps the client's transport, closes `arrived` when the request is held, and lets it go on `p.unblock()` (a `sync.OnceFunc` that is also registered with `t.Cleanup`, so a failed assertion never leaves a goroutine blocked). `TestLogout_EvictsBeforeTheCall` holds the logout call and checks that a `Validate` in that window goes to the service; it is the only test the first evict has, since the `defer` evict covers the others.

Executed as: `68912cd` plus the review follow-up `a417f18` (no redirects, empty messages, the timeout floor, `pause(t, …)`/`unblock`, `TestLogout_EvictsBeforeTheCall`), folded in here.

- [ ] **Step 1: Write the failing tests**

`internal/authclient/client_test.go`:

```go
package authclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

const testToken = "client-token-Zq7-not-a-real-one"

// tlsServer starts an httptest TLS server running h and returns it with
// its certificate as PEM.
func tlsServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

func newTestClient(t *testing.T, srv *httptest.Server, certPEM []byte, logger *slog.Logger) *Client {
	t.Helper()
	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, Logger: logger})
	require.NoError(t, err)
	return c
}

// answer replies with status, the JSON body and optional header pairs.
func answer(status int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestNew_ValidatesOptions(t *testing.T) {
	_, certPEM := tlsServer(t, answer(200, "{}"))
	for name, o := range map[string]Options{
		"http url":      {URL: "http://127.0.0.1:8795", Token: "t", CACertPEM: certPEM},
		"no token":      {URL: "https://127.0.0.1:8795", CACertPEM: certPEM},
		"no cert":       {URL: "https://127.0.0.1:8795", Token: "t"},
		"bad pin":       {URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: certPEM, CertSHA256: "abc"},
		"not a pem pin": {URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: []byte("junk")},
	} {
		_, err := New(o)
		require.Error(t, err, name)
	}
}

func TestDo_SendsBearerTokenAndJSON(t *testing.T) {
	var got *http.Request
	var body []byte
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"users":[]}`)
	})
	c := newTestClient(t, srv, certPEM, nil)

	_, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.Error(t, err, "the canned body is not a login response")
	require.Equal(t, "Bearer "+testToken, got.Header.Get("Authorization"))
	require.Equal(t, "application/json", got.Header.Get("Content-Type"))
	require.Equal(t, "/v1/login/password", got.URL.Path)
	require.JSONEq(t, `{"username":"alex","password":"pw"}`, string(body))
}

// otherCertPEM is a self-signed certificate for 127.0.0.1 that is not the
// test server's (every httptest server shares one certificate).
func otherCertPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestTLS_UntrustedCertificateIsUnavailable(t *testing.T) {
	srv, _ := tlsServer(t, answer(200, `{"webauthn_enabled":true}`))
	c := newTestClient(t, srv, otherCertPEM(t), nil)

	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)
}

func TestTLS_FingerprintPin(t *testing.T) {
	srv, certPEM := tlsServer(t, answer(200, `{"webauthn_enabled":true}`))
	sum := sha256.Sum256(srv.Certificate().Raw)
	right := strings.ToUpper(hex.EncodeToString(sum[:]))
	wrong := strings.Repeat("00", sha256.Size)

	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, CertSHA256: right[:2] + ":" + right[2:]})
	require.NoError(t, err)
	info, err := c.Info(context.Background())
	require.NoError(t, err)
	require.True(t, info.WebAuthnEnabled)

	c, err = New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, CertSHA256: wrong})
	require.NoError(t, err)
	_, err = c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable, "the CA matches but the pin doesn't")
}

// Every contract code maps to its own sentinel; the misconfiguration codes
// are ErrUnavailable as well.
func TestErrors_EveryCodeMapsToItsSentinel(t *testing.T) {
	codes := map[string]error{
		"UNAUTHORIZED_CLIENT": auth.ErrUnauthorizedClient, "FORBIDDEN": auth.ErrForbidden,
		"BAD_REQUEST": auth.ErrBadRequest, "INVALID_CREDENTIALS": auth.ErrInvalidCredentials,
		"RATE_LIMITED": auth.ErrRateLimited, "INVALID_SESSION": auth.ErrInvalidSession,
		"KEY_LOCKED": auth.ErrKeyLocked, "WEBAUTHN_DISABLED": auth.ErrWebAuthnDisabled,
		"BAD_CREDENTIAL": auth.ErrBadCredential, "ORIGIN_NOT_ALLOWED": auth.ErrOriginNotAllowed,
		"INVALID_CEREMONY": auth.ErrInvalidCeremony, "INVALID_ASSERTION": auth.ErrInvalidAssertion,
		"REGISTRATION_FAILED": auth.ErrRegistrationFailed, "UNKNOWN_CREDENTIAL": auth.ErrUnknownCredential,
		"PROBE_FAILED": auth.ErrProbeFailed, "NO_PRF": auth.ErrNoPRF, "SLOT_FAILED": auth.ErrSlotFailed,
		"LAST_KEY_SLOT": auth.ErrLastKeySlot, "NOT_FOUND": auth.ErrNotFound, "INTERNAL": auth.ErrInternal,
	}
	for code, sentinel := range codes {
		srv, certPEM := tlsServer(t, answer(418, `{"error":{"code":"`+code+`","message":"msg for `+code+`"}}`))
		c := newTestClient(t, srv, certPEM, nil)

		err := c.do(context.Background(), http.MethodGet, "/v1/x", nil, nil)
		require.ErrorIs(t, err, sentinel, code)
		require.Equal(t, configCodes[code], errors.Is(err, auth.ErrUnavailable), "%s: ErrUnavailable only for misconfiguration codes", code)
		if !configCodes[code] && code != "RATE_LIMITED" {
			require.Equal(t, "msg for "+code, err.Error(), "the service's message is kept")
		}
	}
}

func TestErrors_MisconfigurationIsLoggedWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	srv, certPEM := tlsServer(t, answer(401, `{"error":{"code":"UNAUTHORIZED_CLIENT","message":"invalid client token"}}`))
	c := newTestClient(t, srv, certPEM, logger)

	_, err := c.LoginPassword(context.Background(), "alex", "Zq7-correct-horse-battery")
	require.ErrorIs(t, err, auth.ErrUnavailable, "a wrong client token must never read as a wrong password")
	require.ErrorIs(t, err, auth.ErrUnauthorizedClient)
	require.Contains(t, logs.String(), "code=UNAUTHORIZED_CLIENT")
	require.NotContains(t, logs.String(), testToken)
	require.NotContains(t, logs.String(), "Zq7-correct-horse-battery")
	require.NotContains(t, err.Error(), testToken)
}

func TestErrors_RateLimitedCarriesRetryAfter(t *testing.T) {
	for header, want := range map[string]time.Duration{"120": 2 * time.Minute, "": time.Minute, "soon": time.Minute} {
		srv, certPEM := tlsServer(t, answer(429, `{"error":{"code":"RATE_LIMITED","message":"m"}}`, "Retry-After", header))
		c := newTestClient(t, srv, certPEM, nil)

		_, err := c.LoginPassword(context.Background(), "alex", "pw")
		var rl *auth.RateLimitedError
		require.ErrorAs(t, err, &rl, header)
		require.Equal(t, want, rl.RetryAfter, header)
		require.ErrorIs(t, err, auth.ErrRateLimited)
	}
}

func TestErrors_UnusableResponsesAreUnavailable(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"html 502":     answer(502, "<html>Bad Gateway</html>"),
		"unknown code": answer(500, `{"error":{"code":"SOMETHING_NEW","message":"m"}}`),
		"bad 200 JSON": answer(200, `{"webauthn_enabled":`),
		"empty 503":    answer(503, ""),
	} {
		srv, certPEM := tlsServer(t, h)
		c := newTestClient(t, srv, certPEM, nil)
		_, err := c.Info(context.Background())
		require.ErrorIs(t, err, auth.ErrUnavailable, name)
	}
}

func TestErrors_ConnectionRefusedIsUnavailable(t *testing.T) {
	srv, certPEM := tlsServer(t, answer(200, "{}"))
	c := newTestClient(t, srv, certPEM, nil)
	srv.Close()

	_, err := c.Validate(context.Background(), "tok")
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrInvalidSession, "an outage is never a logout")
}

func TestErrors_TimeoutIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, Timeout: 100 * time.Millisecond})
	require.NoError(t, err)

	_, err = c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)
}

// The client never follows a redirect: it would carry the bearer token to
// another location, and miranda-auth never redirects.
func TestDo_RedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Int32
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Add(1)
			_, _ = io.WriteString(w, `{"webauthn_enabled":true}`)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	c := newTestClient(t, srv, certPEM, nil)

	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable, "a 302 is not a contract answer")
	require.Zero(t, followed.Load(), "the redirect target got no request")
}

func TestErrors_EmptyMessageKeepsANonEmptyError(t *testing.T) {
	s := authtest.New(t)
	s.Respond(http.MethodPost, "/v1/login/password",
		authtest.Response{Status: 401, Body: `{"error":{"code":"INVALID_CREDENTIALS","message":""}}`})
	c, err := New(Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)

	_, err = c.LoginPassword(context.Background(), "alex", "pw")
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	require.NotEmpty(t, err.Error())
}

func TestNew_NonPositiveTimeoutIsTheDefault(t *testing.T) {
	_, certPEM := tlsServer(t, answer(200, "{}"))
	for _, timeout := range []time.Duration{0, -time.Second} {
		c, err := New(Options{URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: certPEM, Timeout: timeout})
		require.NoError(t, err)
		require.Equal(t, DefaultTimeout, c.http.Timeout, timeout)
	}
}
```

`internal/authclient/authenticator_test.go`:

```go
package authclient

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

// fake starts an authtest server with one user, alex/"pw", and a client
// for it.
func fake(t *testing.T) (*authtest.Server, *Client) {
	t.Helper()
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	c, err := New(Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)
	return s, c
}

func TestLoginPassword_ReturnsTheSession(t *testing.T) {
	s, c := fake(t)
	before := time.Now()

	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	require.NotEmpty(t, sess.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.True(t, sess.KeyBearing)
	require.WithinDuration(t, before.Add(time.Hour), sess.ExpiresAt, time.Minute)
	require.True(t, s.KeyUnlocked("alex"))
}

func TestLoginPassword_WrongPassword(t *testing.T) {
	_, c := fake(t)
	_, err := c.LoginPassword(context.Background(), "alex", "nope")
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	require.NotErrorIs(t, err, auth.ErrUnavailable)
}

func TestInfo_IsCachedAndFailuresAreNot(t *testing.T) {
	s, c := fake(t)
	s.Respond(http.MethodGet, "/v1/info", authtest.Response{Status: 503})
	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)

	s.Respond(http.MethodGet, "/v1/info", authtest.Response{Status: 200, Body: `{"webauthn_enabled":true}`})
	for range 3 {
		info, err := c.Info(context.Background())
		require.NoError(t, err)
		require.True(t, info.WebAuthnEnabled)
	}
	require.Equal(t, 2, s.Calls(http.MethodGet, "/v1/info"), "one failed call, then one cached answer")

	now := time.Now()
	c.now = func() time.Time { return now.Add(InfoCacheTTL + time.Second) }
	_, err = c.Info(context.Background())
	require.NoError(t, err)
	require.Equal(t, 3, s.Calls(http.MethodGet, "/v1/info"), "asked again after the TTL")
}

func TestUsers_ListsTheServiceUsers(t *testing.T) {
	s, c := fake(t)
	s.AddUser("anna", "", "pw2")
	list, err := c.Users(context.Background())
	require.NoError(t, err)
	require.Equal(t, []auth.User{{Username: "alex", FullName: "Alex"}, {Username: "anna"}}, list)
}

func TestValidate_IntrospectsOnceThenUsesTheCache(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)

	for range 3 {
		sess, err := c.Validate(context.Background(), token)
		require.NoError(t, err)
		require.Equal(t, token, sess.Token)
		require.Equal(t, "alex", sess.User.Username)
		require.False(t, sess.KeyBearing, "Create makes a session that unlocked nothing")
	}
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"))
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/sessions/introspect")[0]))
}

func TestValidate_CacheExpiresAfterTheTTL(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), token)
	require.NoError(t, err)

	s.Expire(token)
	now := time.Now()
	c.now = func() time.Time { return now.Add(SessionCacheTTL + time.Second) }
	_, err = c.Validate(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
}

func TestValidate_InactiveAndEmptyAreInvalidSession(t *testing.T) {
	s, c := fake(t)
	_, err := c.Validate(context.Background(), "unknown")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	_, err = c.Validate(context.Background(), "")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "an empty token is never sent")
}

func TestValidate_OutageIsUnavailableButTheCacheStillAnswers(t *testing.T) {
	s, c := fake(t)
	cached, err := s.Create("alex")
	require.NoError(t, err)
	uncached, err := s.Create("alex")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), cached)
	require.NoError(t, err)

	s.SetDown(true)
	_, err = c.Validate(context.Background(), cached)
	require.NoError(t, err, "within the cache TTL a session still validates (§4.4)")
	_, err = c.Validate(context.Background(), uncached)
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrInvalidSession)
}

// B-19: Logout evicts the token from the one cache Validate reads, so a
// logged-out cookie stops validating at once, not after the TTL.
func TestLogout_EvictsTheCachedSession(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), sess.Token)
	require.NoError(t, err)
	require.Equal(t, 0, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "the login primed the cache")

	require.NoError(t, c.Logout(context.Background(), sess.Token))
	require.JSONEq(t, `{"session_token":"`+sess.Token+`"}`, string(s.Requests(http.MethodPost, "/v1/logout")[0]))
	_, err = c.Validate(context.Background(), sess.Token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.False(t, s.KeyUnlocked("alex"))
}

func TestLogout_FailureStillEvicts(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)

	s.SetDown(true)
	require.ErrorIs(t, c.Logout(context.Background(), sess.Token), auth.ErrUnavailable)
	_, err = c.Validate(context.Background(), sess.Token)
	require.ErrorIs(t, err, auth.ErrUnavailable, "re-checked with the service, not served from the cache")
}

// B-19, the first evict: while the logout call is in flight the cached
// session is already gone, so a request in that window re-checks with the
// service instead of being served from the cache.
func TestLogout_EvictsBeforeTheCall(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	p := pause(t, c, "/v1/logout", true)

	loggedOut := make(chan error, 1)
	go func() { loggedOut <- c.Logout(context.Background(), sess.Token) }()
	<-p.arrived
	_, err = c.Validate(context.Background(), sess.Token)
	require.NoError(t, err, "still active at miranda-auth")
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "re-checked, not served from the cache the login primed")
	p.unblock()
	require.NoError(t, <-loggedOut)
}

// pausing wraps the client's transport and holds the first request to
// path until unblock is called: before it is sent (before) or after it
// was answered, before the caller sees the answer. arrived is closed when
// that request is held; later requests pass straight through.
type pausing struct {
	base    http.RoundTripper
	path    string
	before  bool
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
	unblock func() // closes release; safe to call more than once
}

func (p *pausing) RoundTrip(req *http.Request) (*http.Response, error) {
	hold := false
	if req.URL.Path == p.path {
		p.once.Do(func() { hold = true })
	}
	if !hold {
		return p.base.RoundTrip(req)
	}
	if p.before {
		close(p.arrived)
		<-p.release
		return p.base.RoundTrip(req)
	}
	resp, err := p.base.RoundTrip(req)
	close(p.arrived)
	<-p.release
	return resp, err
}

// pause installs a pausing transport on c. The held request is released
// at the end of the test at the latest, so a failed assertion never leaves
// a goroutine blocked on it.
func pause(t *testing.T, c *Client, path string, before bool) *pausing {
	t.Helper()
	p := &pausing{base: c.http.Transport, path: path, before: before, arrived: make(chan struct{}), release: make(chan struct{})}
	p.unblock = sync.OnceFunc(func() { close(p.release) })
	t.Cleanup(p.unblock)
	c.http.Transport = p
	return p
}

// A Validate racing a Logout must not leave the logged-out token cached
// as active: the cookie would keep validating for the cache TTL.
func TestLogout_RacingIntrospectionIsNotCached(t *testing.T) {
	t.Run("answered active before the logout, returned after it", func(t *testing.T) {
		s, c := fake(t)
		token, err := s.Create("alex")
		require.NoError(t, err)
		p := pause(t, c, "/v1/sessions/introspect", false)

		validated := make(chan error, 1)
		go func() {
			_, err := c.Validate(context.Background(), token)
			validated <- err
		}()
		<-p.arrived // miranda-auth has answered "active"
		require.NoError(t, c.Logout(context.Background(), token))
		p.unblock()
		require.NoError(t, <-validated, "that Validate began before the logout")

		_, err = c.Validate(context.Background(), token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
		require.Equal(t, 2, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "re-checked, not served from the cache")
	})
	t.Run("run while the logout call is in flight", func(t *testing.T) {
		s, c := fake(t)
		token, err := s.Create("alex")
		require.NoError(t, err)
		p := pause(t, c, "/v1/logout", true)

		loggedOut := make(chan error, 1)
		go func() { loggedOut <- c.Logout(context.Background(), token) }()
		<-p.arrived // Logout has evicted; miranda-auth hasn't seen the logout yet
		_, err = c.Validate(context.Background(), token)
		require.NoError(t, err, "still active at miranda-auth")
		p.unblock()
		require.NoError(t, <-loggedOut)

		_, err = c.Validate(context.Background(), token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
	})
}

func TestCache_ConcurrentUseIsSafe(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, _ = c.Validate(context.Background(), token)
			c.sessions.evict(token)
		})
	}
	wg.Wait()
}

// §5.2 rows 2 and 3: login begin returns the id and options unwrapped;
// finish strips the browser's ceremonyId and sends it as challenge_id.
func TestPasskeyLogin_RelayShapes(t *testing.T) {
	s, c := fake(t)
	s.SetPasskeyUser("alex")

	ceremony, err := c.BeginPasskeyLogin(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ceremony-1", ceremony.ID)
	require.JSONEq(t, `{"publicKey":{"challenge":"Y2hhbGxlbmdl"}}`, string(ceremony.Options))
	require.Empty(t, s.Requests(http.MethodPost, "/v1/webauthn/login/begin")[0], "begin has no body")

	browser := json.RawMessage(`{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"},"ceremonyId":"ceremony-1"}`)
	sess, err := c.FinishPasskeyLogin(context.Background(), "ceremony-1", browser)
	require.NoError(t, err)
	require.Equal(t, "alex", sess.User.Username)
	require.JSONEq(t,
		`{"challenge_id":"ceremony-1","credential":{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"}}}`,
		string(s.Requests(http.MethodPost, "/v1/webauthn/login/finish")[0]))
}

func TestPasskeyLogin_Errors(t *testing.T) {
	s, c := fake(t)
	_, err := c.FinishPasskeyLogin(context.Background(), "c", json.RawMessage(`{"ceremonyId":"c"}`))
	require.ErrorIs(t, err, auth.ErrInvalidAssertion)

	_, err = c.FinishPasskeyLogin(context.Background(), "c", json.RawMessage(`[1]`))
	require.ErrorIs(t, err, auth.ErrBadCredential)
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/webauthn/login/finish"), "a non-object credential is never sent")

	s.SetWebAuthn(false)
	_, err = c.BeginPasskeyLogin(context.Background())
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/authclient/`
Expected: the build fails: `undefined: New`, `undefined: Options`, `undefined: Client`, `undefined: SessionCacheTTL`, `undefined: InfoCacheTTL`.

- [ ] **Step 3: Implement**

`internal/authclient/client.go`:

```go
// Package authclient is the remote implementation of internal/auth's four
// interfaces: miranda-auth's HTTP API (extraction plan §4.2) over HTTPS,
// with Miranda's per-client bearer token and miranda-auth's self-signed
// certificate pinned.
//
// One *Client implements Authenticator, SessionValidator, PasskeyService
// and KeyProvider, so cmd/miranda can't build them from two clients: they
// share one HTTP client and one introspection cache, and Logout evicts the
// token from that cache (requirement B-19 in internal/auth's package doc).
//
// Error mapping: every contract error code becomes its internal/auth
// sentinel (auth.FromCode). A transport failure, a body that isn't the
// contract's JSON, an unknown code, and the codes that mean Miranda itself
// is misconfigured or out of date (UNAUTHORIZED_CLIENT, FORBIDDEN,
// BAD_REQUEST, NOT_FOUND) are auth.ErrUnavailable for the callers — "the
// auth service can't answer this" — with the specific sentinel still in
// the chain; the misconfiguration codes are also logged at Error.
// RATE_LIMITED is an *auth.RateLimitedError carrying Retry-After.
//
// Never logged or put into an error: the client token, session tokens,
// passwords, credentials and keys. Request bodies carry all of them; only
// method, path, status and code appear in errors and logs.
package authclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

const (
	// DefaultTimeout bounds one call to miranda-auth. A password login
	// runs bcrypt and, for Miranda, an Argon2id unlock: well under a
	// second on the host, so 10 s only trips on a hung service.
	DefaultTimeout = 10 * time.Second
	// SessionCacheTTL is how long a positive introspection is reused
	// (extraction plan §4.4). Logout evicts the entry at once.
	SessionCacheTTL = 60 * time.Second
	// InfoCacheTTL is how long GET /v1/info is reused; the web UI asks for
	// it on every login page and passkey request.
	InfoCacheTTL = 60 * time.Second
	// maxResponseBytes bounds a response body. The largest is a list of
	// passkeys or WebAuthn options: a few KB.
	maxResponseBytes = 1 << 20
	// defaultRetryAfter is used when a 429 carries no usable Retry-After.
	defaultRetryAfter = time.Minute
)

// Options configures a Client.
type Options struct {
	// URL is miranda-auth's base URL; it must be https.
	URL string
	// Token is Miranda's client token (config auth.token_env).
	Token string
	// CACertPEM is the PEM certificate(s) miranda-auth's certificate must
	// chain to: its self-signed cert.pem (config auth.ca_cert).
	CACertPEM []byte
	// CertSHA256 optionally pins the server certificate's SHA-256 (hex of
	// the DER bytes; colons and case ignored), in addition to CACertPEM.
	CertSHA256 string
	// Timeout bounds each call; 0 or less means DefaultTimeout.
	Timeout time.Duration
	// Logger receives misconfiguration errors; nil discards them.
	Logger *slog.Logger
}

// Client talks to miranda-auth. Safe for concurrent use.
type Client struct {
	baseURL string // no trailing slash
	token   string
	http    *http.Client
	logger  *slog.Logger
	now     func() time.Time

	sessions *sessionCache
	info     infoCache
}

// New validates o and builds a Client. It makes no network call, so
// Miranda starts even while miranda-auth is down.
func New(o Options) (*Client, error) {
	base, err := url.Parse(o.URL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, fmt.Errorf("authclient: url must be https://host:port, got %q", o.URL)
	}
	if o.Token == "" {
		return nil, errors.New("authclient: empty client token")
	}
	tlsConfig, err := pinnedTLS(o.CACertPEM, o.CertSHA256)
	if err != nil {
		return nil, err
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("authclient: http.DefaultTransport is not an *http.Transport")
	}
	transport = transport.Clone()
	transport.TLSClientConfig = tlsConfig
	transport.Proxy = nil // a loopback service; never through HTTPS_PROXY

	timeout := o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Client{
		baseURL: strings.TrimRight(base.String(), "/"),
		token:   o.Token,
		http: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			// miranda-auth never redirects; following one would carry the
			// bearer token elsewhere. A 3xx is a non-contract answer.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		logger:   logger,
		now:      time.Now,
		sessions: newSessionCache(SessionCacheTTL),
	}, nil
}

// pinnedTLS trusts exactly caPEM's certificates (never the system roots)
// and, when fingerprint is set, also requires the server's leaf
// certificate to have that SHA-256.
func pinnedTLS(caPEM []byte, fingerprint string) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("authclient: ca_cert holds no PEM certificate")
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if fingerprint == "" {
		return cfg, nil
	}
	want, err := hex.DecodeString(strings.ToLower(strings.ReplaceAll(fingerprint, ":", "")))
	if err != nil || len(want) != sha256.Size {
		return nil, fmt.Errorf("authclient: cert_sha256 must be 64 hex digits, got %q", fingerprint)
	}
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("authclient: server sent no certificate")
		}
		got := sha256.Sum256(cs.PeerCertificates[0].Raw)
		if subtle.ConstantTimeCompare(got[:], want) != 1 {
			return errors.New("authclient: server certificate does not match cert_sha256")
		}
		return nil
	}
	return cfg, nil
}

// errorBody is the contract's error shape.
type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// configCodes mean Miranda's own config or version is wrong, not that the
// request failed on its merits: callers see ErrUnavailable.
var configCodes = map[string]bool{
	"UNAUTHORIZED_CLIENT": true,
	"FORBIDDEN":           true,
	"BAD_REQUEST":         true,
	"NOT_FOUND":           true,
}

// do sends one request. path is already escaped ("/v1/keys/" +
// url.PathEscape(username)). in (may be nil) is the JSON body; out (may be
// nil) receives a 2xx JSON response.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("authclient: encode %s %s: %w", method, path, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("authclient: %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: %w", method, path, err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: read response: %w", method, path, err))
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: decode %d response: %w", method, path, resp.StatusCode, err))
		}
		return nil
	}
	return c.responseError(method, path, resp, data)
}

// responseError maps a non-2xx response to an internal/auth error.
func (c *Client) responseError(method, path string, resp *http.Response, data []byte) error {
	var eb errorBody
	_ = json.Unmarshal(data, &eb)
	code := eb.Error.Code
	kind := auth.FromCode(code)
	if kind == nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: status %d without a known error code", method, path, resp.StatusCode))
	}
	if code == "RATE_LIMITED" {
		return &auth.RateLimitedError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if configCodes[code] {
		c.logger.Error("authclient: miranda-auth refused Miranda's request; check auth.token_env, the miranda client's key_release and both versions",
			"method", method, "path", path, "status", resp.StatusCode, "code", code)
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: %w: %s", method, path, kind, eb.Error.Message))
	}
	if eb.Error.Message == "" {
		return auth.Wrap(kind, nil) // Error() is the sentinel's text
	}
	return auth.Wrap(kind, errors.New(eb.Error.Message))
}

// retryAfter parses Retry-After in seconds (miranda-auth always sends
// whole seconds); anything else is defaultRetryAfter.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return defaultRetryAfter
	}
	return time.Duration(n) * time.Second
}
```

`internal/authclient/cache.go`:

```go
package authclient

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

// sessionCache holds positive introspections (extraction plan §4.4: 60 s).
// Keys are the SHA-256 of the token, and cached sessions carry no token,
// so the cache never holds a raw session token. Negative answers are not
// cached: a dead token never comes back to life, and not caching them
// keeps garbage cookies from growing the map.
//
// generation guards against a stale positive answer outliving a logout: an
// introspection that was in flight while evict ran must not put its
// "active" back afterwards. Validate reads the generation before it calls
// the service and stores the answer with putIfCurrent, which drops it when
// any evict happened in between.
type sessionCache struct {
	ttl time.Duration

	mu         sync.Mutex
	entries    map[[sha256.Size]byte]cacheEntry
	generation uint64
}

type cacheEntry struct {
	session auth.Session // Token cleared
	until   time.Time
}

// pruneThreshold is the size above which put drops expired entries.
const pruneThreshold = 256

func newSessionCache(ttl time.Duration) *sessionCache {
	return &sessionCache{ttl: ttl, entries: make(map[[sha256.Size]byte]cacheEntry)}
}

// get returns token's session if it was cached and is still fresh.
func (c *sessionCache) get(token string, now time.Time) (auth.Session, bool) {
	key := sha256.Sum256([]byte(token))
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return auth.Session{}, false
	}
	if !now.Before(e.until) {
		delete(c.entries, key)
		return auth.Session{}, false
	}
	s := e.session
	s.Token = token
	return s, true
}

// current returns the eviction generation, to pass to putIfCurrent.
func (c *sessionCache) current() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// put caches s until the TTL or the session's own expiry, whichever is
// first. Only for a session that was just created (a login): nothing can
// have evicted its token yet.
func (c *sessionCache) put(s auth.Session, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putLocked(s, now)
}

// putIfCurrent caches s like put, unless an evict happened since
// generation was read: the answer may predate a logout.
func (c *sessionCache) putIfCurrent(s auth.Session, now time.Time, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return
	}
	c.putLocked(s, now)
}

func (c *sessionCache) putLocked(s auth.Session, now time.Time) {
	until := now.Add(c.ttl)
	if !s.ExpiresAt.IsZero() && s.ExpiresAt.Before(until) {
		until = s.ExpiresAt
	}
	key := sha256.Sum256([]byte(s.Token))
	s.Token = ""
	if len(c.entries) >= pruneThreshold {
		for k, e := range c.entries {
			if !now.Before(e.until) {
				delete(c.entries, k)
			}
		}
	}
	c.entries[key] = cacheEntry{session: s, until: until}
}

// evict forgets token at once (logout, or the service called it dead) and
// starts a new generation, so an introspection already in flight can't
// cache it again.
func (c *sessionCache) evict(token string) {
	key := sha256.Sum256([]byte(token))
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
	c.generation++
}

// infoCache holds the last successful GET /v1/info.
type infoCache struct {
	mu    sync.Mutex
	info  auth.Info
	until time.Time
}

func (c *infoCache) get(now time.Time) (auth.Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info, now.Before(c.until)
}

func (c *infoCache) put(info auth.Info, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.info, c.until = info, until
}
```

`internal/authclient/authenticator.go`:

```go
package authclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.Authenticator = (*Client)(nil)

type userJSON struct {
	Username string `json:"username"`
	FullName string `json:"full_name,omitempty"`
}

func (u userJSON) user() auth.User {
	return auth.User{Username: u.Username, FullName: u.FullName}
}

// loginResponse is every login endpoint's success body.
type loginResponse struct {
	SessionToken string    `json:"session_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	KeyBearing   bool      `json:"key_bearing"`
	User         userJSON  `json:"user"`
}

// session turns a login response into a Session and primes the cache, so
// the redirect that follows a login doesn't introspect again.
func (c *Client) session(r loginResponse) (auth.Session, error) {
	if r.SessionToken == "" || r.User.Username == "" {
		return auth.Session{}, auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: login response without session_token or user"))
	}
	s := auth.Session{Token: r.SessionToken, User: r.User.user(), ExpiresAt: r.ExpiresAt, KeyBearing: r.KeyBearing}
	c.sessions.put(s, c.now())
	return s, nil
}

// Info implements auth.Authenticator: GET /v1/info, cached InfoCacheTTL.
// Failures are not cached.
func (c *Client) Info(ctx context.Context) (auth.Info, error) {
	now := c.now()
	if info, ok := c.info.get(now); ok {
		return info, nil
	}
	var out struct {
		WebAuthnEnabled bool `json:"webauthn_enabled"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/info", nil, &out); err != nil {
		return auth.Info{}, err
	}
	info := auth.Info{WebAuthnEnabled: out.WebAuthnEnabled}
	c.info.put(info, now.Add(InfoCacheTTL))
	return info, nil
}

// Users implements auth.Authenticator: GET /v1/users.
func (c *Client) Users(ctx context.Context) ([]auth.User, error) {
	var out struct {
		Users []userJSON `json:"users"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/users", nil, &out); err != nil {
		return nil, err
	}
	list := make([]auth.User, 0, len(out.Users))
	for _, u := range out.Users {
		list = append(list, u.user())
	}
	return list, nil
}

// LoginPassword implements auth.Authenticator: POST /v1/login/password.
func (c *Client) LoginPassword(ctx context.Context, username, password string) (auth.Session, error) {
	in := struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{username, password}
	var out loginResponse
	if err := c.do(ctx, http.MethodPost, "/v1/login/password", in, &out); err != nil {
		return auth.Session{}, err
	}
	return c.session(out)
}

// BeginPasskeyLogin implements auth.Authenticator: POST
// /v1/webauthn/login/begin (no body).
func (c *Client) BeginPasskeyLogin(ctx context.Context) (auth.Ceremony, error) {
	var out struct {
		ChallengeID      string          `json:"challenge_id"`
		PublicKeyOptions json.RawMessage `json:"public_key_options"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/webauthn/login/begin", nil, &out); err != nil {
		return auth.Ceremony{}, err
	}
	return auth.Ceremony{ID: out.ChallengeID, Options: out.PublicKeyOptions}, nil
}

// FinishPasskeyLogin implements auth.Authenticator: POST
// /v1/webauthn/login/finish. The browser's sibling ceremonyId is removed
// from the credential; ceremonyID travels as challenge_id.
func (c *Client) FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (auth.Session, error) {
	cred, err := withoutField(credential, "ceremonyId")
	if err != nil {
		return auth.Session{}, err
	}
	in := struct {
		ChallengeID string          `json:"challenge_id"`
		Credential  json.RawMessage `json:"credential"`
	}{ceremonyID, cred}
	var out loginResponse
	if err := c.do(ctx, http.MethodPost, "/v1/webauthn/login/finish", in, &out); err != nil {
		return auth.Session{}, err
	}
	return c.session(out)
}

// Logout implements auth.Authenticator: evicts token from the
// introspection cache first (B-19), then POST /v1/logout, then evicts
// again, whether the call worked or not. The first evict means even a
// failed logout re-checks the session on its next use; the second drops
// what a Validate running during the call cached ("active", answered
// before the service processed the logout), and the new generation it
// starts keeps an introspection still in flight from caching it later.
func (c *Client) Logout(ctx context.Context, token string) error {
	c.sessions.evict(token)
	defer c.sessions.evict(token)
	return c.do(ctx, http.MethodPost, "/v1/logout", tokenRequest{token}, nil)
}

// tokenRequest is the {session_token} body.
type tokenRequest struct {
	SessionToken string `json:"session_token"`
}

// withoutField removes Miranda's own sibling field from the browser's
// credential JSON, which miranda-auth would reject. A credential that is
// not a JSON object is ErrBadCredential and is never sent.
func withoutField(credential json.RawMessage, field string) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(credential, &obj); err != nil || obj == nil {
		return nil, auth.Wrap(auth.ErrBadCredential, fmt.Errorf("authclient: credential is not a JSON object"))
	}
	delete(obj, field)
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, auth.Wrap(auth.ErrBadCredential, err)
	}
	return out, nil
}
```

`internal/authclient/sessions.go`:

```go
package authclient

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.SessionValidator = (*Client)(nil)

// Validate implements auth.SessionValidator: a cached positive answer, or
// POST /v1/sessions/introspect. Inactive is ErrInvalidSession; a failed
// call is the call's error (ErrUnavailable for an outage), never
// ErrInvalidSession, so the caller answers 502 instead of logging the
// user out.
func (c *Client) Validate(ctx context.Context, token string) (auth.Session, error) {
	if token == "" {
		return auth.Session{}, auth.ErrInvalidSession
	}
	if s, ok := c.sessions.get(token, c.now()); ok {
		return s, nil
	}
	generation := c.sessions.current()
	var out struct {
		Active     bool      `json:"active"`
		User       *userJSON `json:"user"`
		ExpiresAt  time.Time `json:"expires_at"`
		KeyBearing bool      `json:"key_bearing"`
	}
	if err := c.doSession(ctx, http.MethodPost, "/v1/sessions/introspect", token, tokenRequest{token}, &out); err != nil {
		return auth.Session{}, err
	}
	if !out.Active || out.User == nil || out.User.Username == "" {
		c.sessions.evict(token)
		return auth.Session{}, auth.ErrInvalidSession
	}
	s := auth.Session{Token: token, User: out.User.user(), ExpiresAt: out.ExpiresAt, KeyBearing: out.KeyBearing}
	// Not cached when a logout (or any evict) ran while the call was in
	// flight: the answer may predate it.
	c.sessions.putIfCurrent(s, c.now(), generation)
	return s, nil
}

// doSession is do for a call that carries token: when miranda-auth says
// the session is dead (INVALID_SESSION), token leaves the introspection
// cache too, so the page guard (Validate) and the API agree at once
// instead of after the cache TTL.
func (c *Client) doSession(ctx context.Context, method, path, token string, in, out any) error {
	err := c.do(ctx, method, path, in, out)
	if errors.Is(err, auth.ErrInvalidSession) {
		c.sessions.evict(token)
	}
	return err
}
```


- [ ] **Step 4: Run the tests**

Run: `go test ./internal/authclient/... -race`
Expected: `ok` for both packages. (`http: TLS handshake error ... bad certificate` lines on stderr come from `TestTLS_UntrustedCertificateIsUnavailable` and are expected.)

- [ ] **Step 5: Mutation checks (B-19 and the races)**

Each one alone, restoring the line afterwards (`git checkout internal/authclient/`):
1. Comment out the first `c.sessions.evict(token)` in `Logout`. Run: `go test ./internal/authclient/ -run 'Logout'`
   Expected: only `--- FAIL: TestLogout_EvictsBeforeTheCall` (`re-checked, not served from the cache the login primed`). `TestLogout_EvictsTheCachedSession` and `TestLogout_FailureStillEvicts` still pass: the `defer` evict runs after the call either way.
2. In `cache.go` `putIfCurrent`, delete the `if c.generation != generation { return }` check. Run: `go test ./internal/authclient/ -run Racing`
   Expected: `TestLogout_RacingIntrospectionIsNotCached/answered_active_before_the_logout,_returned_after_it` fails (`Expected error with "auth: invalid session" in chain but got nil`).
3. Delete `defer c.sessions.evict(token)` in `Logout`. Run: `go test ./internal/authclient/ -run Racing`
   Expected: `TestLogout_RacingIntrospectionIsNotCached/run_while_the_logout_call_is_in_flight` fails.
4. In `client.go` delete the `CheckRedirect: …` line. Run: `go test ./internal/authclient/ -run Redirect`
   Expected: `--- FAIL: TestDo_RedirectIsNotFollowed` (`a 302 is not a contract answer`: the redirect was followed and answered).

- [ ] **Step 6: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 7: Commit**

```bash
git add internal/authclient/client.go internal/authclient/cache.go internal/authclient/authenticator.go internal/authclient/sessions.go internal/authclient/client_test.go internal/authclient/authenticator_test.go
git commit -m "Add authclient: miranda-auth over pinned HTTPS, login and sessions" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 4: `authclient` — `PasskeyService` and `KeyProvider`

**Files:**
- Create: `internal/authclient/passkeys.go`, `keys.go`, `passkeys_test.go`, `keys_test.go`

**Dependencies:** Task 3

The relay translations of §5.2 at the client level: the browser's sibling fields (`nickname`, `credentialId`) are removed from the credential (miranda-auth would answer `400 BAD_REQUEST` to them); `nickname` travels as its own field; credential ids become base64url `credential_id`; `public_key_options` is unwrapped; `{credentials:[…]}` becomes a slice (none is `nil`, which the web UI writes as `null`, exactly as before). `Get` calls `GET /v1/keys/{url.PathEscape(username)}` on every call (no key cache, §4.4) and refuses anything but 32 hex-decoded bytes (`ErrUnavailable`: a malformed key is never injected). An empty username is `ErrKeyLocked` without a request, as it was locally (`GET /v1/keys/` would be a `404`, which reads as a misconfiguration and fails the tool call).

Two test details came from the Task 4 and Task 9 reviews (follow-ups `65a8da9` and `df27f4d` in the executed branch, folded in here): authtest records the **decoded** path, so `TestGet_EscapesTheUsername` checks the escaped path on the wire through a recording transport (`recording`/`record`) with a username holding `/`, a space and `?` (unescaped, the `?` would start a query string); and the credential id in the probe test is the bytes `fb ff`, which are `-_8` in base64url and `+/8=` in standard base64 (the earlier `01 02 03` is `AQID` in both, so a `StdEncoding` mistake went unnoticed).

Every passkey call carries the session token and goes through Task 3's `doSession`: an `INVALID_SESSION` answer evicts the token from the introspection cache (a session miranda-auth ended, still cached by `Validate`, stops validating at once). `Get` is by username and carries no token, so it evicts nothing.

- [ ] **Step 1: Write the failing tests**

`internal/authclient/passkeys_test.go`:

```go
package authclient

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

// login returns a live session token for alex.
func login(t *testing.T, c *Client) string {
	t.Helper()
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	return sess.Token
}

// §5.2 row 4: register/begin sends the cookie's token and unwraps
// public_key_options.
func TestBeginRegistration_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	options, err := c.BeginRegistration(context.Background(), token)
	require.NoError(t, err)
	require.JSONEq(t, `{"publicKey":{"challenge":"cmVn"}}`, string(options))
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/begin")[0]))
}

// §5.2 row 5: register/finish moves the browser's sibling nickname into
// its own field.
func TestFinishRegistration_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	browser := json.RawMessage(`{"id":"cred","response":{"attestationObject":"o"},"nickname":"iPhone"}`)
	info, err := c.FinishRegistration(context.Background(), token, browser, "iPhone")
	require.NoError(t, err)
	require.Equal(t, auth.CredentialInfo{ID: "Y3JlZC0x", Nickname: "iPhone", Transports: "internal", CreatedAt: "2026-12-11T10:00:00Z"}, info)
	require.JSONEq(t,
		`{"session_token":"`+token+`","credential":{"id":"cred","response":{"attestationObject":"o"}},"nickname":"iPhone"}`,
		string(s.Requests(http.MethodPost, "/v1/webauthn/register/finish")[0]))
}

// §5.2 rows 6 and 7: probe-begin sends credential_id (base64url);
// probe-finish drops the browser's sibling credentialId.
func TestProbe_RelayShapes(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	options, err := c.BeginProbe(context.Background(), token, []byte{0xfb, 0xff})
	require.NoError(t, err)
	require.JSONEq(t, `{"publicKey":{"challenge":"cHJvYmU"}}`, string(options))
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/probe-begin")[0]))

	require.NoError(t, c.FinishProbe(context.Background(), token, json.RawMessage(`{"id":"cred","credentialId":"-_8"}`)))
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred"}}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/probe-finish")[0]))
}

func TestFinishProbe_ErrorsKeepTheirSentinels(t *testing.T) {
	for code, sentinel := range map[string]error{"NO_PRF": auth.ErrNoPRF, "SLOT_FAILED": auth.ErrSlotFailed, "PROBE_FAILED": auth.ErrProbeFailed, "ORIGIN_NOT_ALLOWED": auth.ErrOriginNotAllowed} {
		s, c := fake(t)
		token := login(t, c)
		s.Respond(http.MethodPost, "/v1/webauthn/register/probe-finish", authtest.Response{Status: 409, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		require.ErrorIs(t, c.FinishProbe(context.Background(), token, json.RawMessage(`{"id":"cred"}`)), sentinel, code)
	}
}

// §5.2 row 8: the list is unwrapped; none is nil (the browser saw null
// before and still does).
func TestListCredentials_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	list, err := c.ListCredentials(context.Background(), token)
	require.NoError(t, err)
	require.Nil(t, list)

	s.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 200,
		Body: `{"credentials":[{"id":"a","nickname":"n","transports":"usb","created_at":"c","last_used_at":"l"}]}`})
	list, err = c.ListCredentials(context.Background(), token)
	require.NoError(t, err)
	require.Equal(t, []auth.CredentialInfo{{ID: "a", Nickname: "n", Transports: "usb", CreatedAt: "c", LastUsedAt: "l"}}, list)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/credentials/list")[0]))
}

// §5.2 row 9: the path id becomes credential_id; LAST_KEY_SLOT is
// ErrLastKeySlot.
func TestDeleteCredential_RelayShapeAndLastKeySlot(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	require.NoError(t, c.DeleteCredential(context.Background(), token, []byte{0xfb, 0xff}))
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/credentials/delete")[0]))

	s.Respond(http.MethodPost, "/v1/webauthn/credentials/delete", authtest.Response{Status: 409, Body: `{"error":{"code":"LAST_KEY_SLOT","message":"m"}}`})
	require.ErrorIs(t, c.DeleteCredential(context.Background(), token, []byte{1}), auth.ErrLastKeySlot)
}

func TestPasskeys_DeadSessionAndDisabled(t *testing.T) {
	s, c := fake(t)
	_, err := c.BeginRegistration(context.Background(), "dead")
	require.ErrorIs(t, err, auth.ErrInvalidSession)

	s.SetWebAuthn(false)
	_, err = c.ListCredentials(context.Background(), login(t, c))
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}

// A session miranda-auth has ended (a restart, the reaper) but Validate
// still has cached: the first passkey call that hears INVALID_SESSION
// evicts it, so the page guard agrees with the API at once.
func TestPasskeys_InvalidSessionEvictsTheCachedSession(t *testing.T) {
	s, c := fake(t)
	token := login(t, c) // primes the cache
	_, err := c.Validate(context.Background(), token)
	require.NoError(t, err)

	s.Expire(token)
	s.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 401, Body: `{"error":{"code":"INVALID_SESSION","message":"m"}}`})
	_, err = c.ListCredentials(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)

	_, err = c.Validate(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession, "not served from the cache")
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"))
}
```

`internal/authclient/keys_test.go`:

```go
package authclient

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

func TestGet_ReturnsTheUnlockedKeyOnEveryCall(t *testing.T) {
	s, c := fake(t)
	_, err := c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	login(t, c)
	for range 2 {
		key, err := c.Get(context.Background(), "alex")
		require.NoError(t, err)
		require.Equal(t, s.Key("alex"), key)
	}
	require.Equal(t, 3, s.Calls(http.MethodGet, "/v1/keys/alex"), "no client-side key cache")
}

// recording wraps the client's transport and keeps every request's URL as
// it went on the wire.
type recording struct {
	base http.RoundTripper
	mu   sync.Mutex
	urls []*url.URL
}

func (r *recording) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.URL)
	r.mu.Unlock()
	return r.base.RoundTrip(req)
}

func record(c *Client) *recording {
	r := &recording{base: c.http.Transport}
	c.http.Transport = r
	return r
}

// The username is one escaped path segment: a "/" doesn't split it and a
// "?" doesn't start a query string.
func TestGet_EscapesTheUsername(t *testing.T) {
	s, c := fake(t)
	rec := record(c)
	_, err := c.Get(context.Background(), "a/b c?d")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	require.Len(t, rec.urls, 1)
	require.Equal(t, "/v1/keys/a%2Fb%20c%3Fd", rec.urls[0].EscapedPath())
	require.Empty(t, rec.urls[0].RawQuery, "no query string")
	require.Equal(t, 1, s.Calls(http.MethodGet, "/v1/keys/a/b c?d"), "one request, the whole username in the path")
}

// An empty username reads as a locked key, as it did locally, without a
// call: GET /v1/keys/ is a 404, which would read as a misconfiguration and
// fail the tool call.
func TestGet_EmptyUsernameIsLockedWithoutACall(t *testing.T) {
	s, c := fake(t)
	rec := record(c)
	_, err := c.Get(context.Background(), "")
	require.ErrorIs(t, err, auth.ErrKeyLocked)
	require.Empty(t, rec.urls, "no request sent")
	require.Zero(t, s.Calls(http.MethodGet, "/v1/keys/"))
}

func TestGet_OutageAndGarbageAreUnavailable(t *testing.T) {
	s, c := fake(t)
	s.Respond(http.MethodGet, "/v1/keys/alex", authtest.Response{Status: 200, Body: `{"key_hex":"abcd"}`})
	_, err := c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrUnavailable, "a short key is never injected")

	s.SetDown(true)
	_, err = c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrKeyLocked, "an outage must fail the tool call, not run it without a key")
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/authclient/`
Expected: the build fails: `c.BeginRegistration undefined`, `c.Get undefined` (and the other `PasskeyService` methods).

- [ ] **Step 3: Implement**

`internal/authclient/passkeys.go`:

```go
package authclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.PasskeyService = (*Client)(nil)

// Every call here carries the user's session token, so each goes through
// doSession: an INVALID_SESSION answer also evicts the token from the
// introspection cache, and the next page load sends the user to /login
// instead of bouncing between / and the login page for up to a minute.

// optionsResponse is the {public_key_options} body of the begin calls.
type optionsResponse struct {
	PublicKeyOptions json.RawMessage `json:"public_key_options"`
}

// credentialRequest is the {session_token, credential_id} body.
type credentialRequest struct {
	SessionToken string `json:"session_token"`
	CredentialID string `json:"credential_id"` // base64url, no padding
}

// BeginRegistration implements auth.PasskeyService: POST
// /v1/webauthn/register/begin; returns public_key_options unwrapped.
func (c *Client) BeginRegistration(ctx context.Context, token string) (json.RawMessage, error) {
	var out optionsResponse
	if err := c.doSession(ctx, http.MethodPost, "/v1/webauthn/register/begin", token, tokenRequest{token}, &out); err != nil {
		return nil, err
	}
	return out.PublicKeyOptions, nil
}

// FinishRegistration implements auth.PasskeyService: POST
// /v1/webauthn/register/finish. The browser's sibling nickname is removed
// from the credential and sent as its own field.
func (c *Client) FinishRegistration(ctx context.Context, token string, credential json.RawMessage, nickname string) (auth.CredentialInfo, error) {
	cred, err := withoutField(credential, "nickname")
	if err != nil {
		return auth.CredentialInfo{}, err
	}
	in := struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
		Nickname     string          `json:"nickname"`
	}{token, cred, nickname}
	var out auth.CredentialInfo
	if err := c.doSession(ctx, http.MethodPost, "/v1/webauthn/register/finish", token, in, &out); err != nil {
		return auth.CredentialInfo{}, err
	}
	return out, nil
}

// BeginProbe implements auth.PasskeyService: POST
// /v1/webauthn/register/probe-begin.
func (c *Client) BeginProbe(ctx context.Context, token string, credentialID []byte) (json.RawMessage, error) {
	in := credentialRequest{token, base64.RawURLEncoding.EncodeToString(credentialID)}
	var out optionsResponse
	if err := c.doSession(ctx, http.MethodPost, "/v1/webauthn/register/probe-begin", token, in, &out); err != nil {
		return nil, err
	}
	return out.PublicKeyOptions, nil
}

// FinishProbe implements auth.PasskeyService: POST
// /v1/webauthn/register/probe-finish. The browser's sibling credentialId
// is dropped: the assertion itself names the credential.
func (c *Client) FinishProbe(ctx context.Context, token string, credential json.RawMessage) error {
	cred, err := withoutField(credential, "credentialId")
	if err != nil {
		return err
	}
	in := struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
	}{token, cred}
	return c.doSession(ctx, http.MethodPost, "/v1/webauthn/register/probe-finish", token, in, nil)
}

// ListCredentials implements auth.PasskeyService: POST
// /v1/webauthn/credentials/list. No passkeys is a nil slice, which the web
// UI writes as null, as before.
func (c *Client) ListCredentials(ctx context.Context, token string) ([]auth.CredentialInfo, error) {
	var out struct {
		Credentials []auth.CredentialInfo `json:"credentials"`
	}
	if err := c.doSession(ctx, http.MethodPost, "/v1/webauthn/credentials/list", token, tokenRequest{token}, &out); err != nil {
		return nil, err
	}
	if len(out.Credentials) == 0 {
		return nil, nil
	}
	return out.Credentials, nil
}

// DeleteCredential implements auth.PasskeyService: POST
// /v1/webauthn/credentials/delete. ErrLastKeySlot when the passkey holds
// the user's only key slot.
func (c *Client) DeleteCredential(ctx context.Context, token string, credentialID []byte) error {
	in := credentialRequest{token, base64.RawURLEncoding.EncodeToString(credentialID)}
	return c.doSession(ctx, http.MethodPost, "/v1/webauthn/credentials/delete", token, in, nil)
}
```

`internal/authclient/keys.go`:

```go
package authclient

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.KeyProvider = (*Client)(nil)

// keySize is a master key's length (internal/keyring: AES-256).
const keySize = 32

// Get implements auth.KeyProvider: GET /v1/keys/{username}, on every call
// (no client-side key cache). ErrKeyLocked when the key isn't unlocked;
// anything else, ErrUnavailable included, fails the tool call. The call
// is by username and carries no session token, so nothing is evicted.
// An empty username is ErrKeyLocked without a call, as it was locally
// (GET /v1/keys/ would be a 404, which reads as a misconfiguration).
func (c *Client) Get(ctx context.Context, username string) ([]byte, error) {
	if username == "" {
		return nil, auth.ErrKeyLocked
	}
	var out struct {
		KeyHex string `json:"key_hex"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/keys/"+url.PathEscape(username), nil, &out); err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(out.KeyHex)
	if err != nil || len(key) != keySize {
		clear(key)
		return nil, auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: key response is not %d hex-encoded bytes", keySize))
	}
	return key, nil
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/authclient/... -race`
Expected: `ok`.

Mutations, each alone, restoring the file afterwards (`git checkout internal/authclient/`):
1. In `sessions.go` `doSession`, turn the evict off: `if errors.Is(err, auth.ErrInvalidSession) {` → `if false && errors.Is(err, auth.ErrInvalidSession) {` (deleting the block would leave `errors` unused and fail the build instead). Run: `go test ./internal/authclient/ -run InvalidSessionEvicts`
   Expected: `--- FAIL: TestPasskeys_InvalidSessionEvictsTheCachedSession` (`not served from the cache`).
2. In `keys.go` send the username unescaped: `url.PathEscape(username)` → `(&url.URL{Path: username}).Path` (the raw string; written so that `net/url` stays imported). Run: `go test ./internal/authclient/ -run TestGet_`
   Expected: `--- FAIL: TestGet_EscapesTheUsername` (expected `/v1/keys/a%2Fb%20c%3Fd`, actual `/v1/keys/a/b%20c`: the `?d` became a query string).
3. In `keys.go` delete the `if username == "" { return nil, auth.ErrKeyLocked }` check. Run: `go test ./internal/authclient/ -run TestGet_`
   Expected: `--- FAIL: TestGet_EmptyUsernameIsLockedWithoutACall`.
4. In `passkeys.go` replace `base64.RawURLEncoding` with `base64.StdEncoding`. Run: `go test ./internal/authclient/ -run 'Probe|Delete'`
   Expected: `--- FAIL: TestProbe_RelayShapes` (`"credential_id":"+/8="` where `"-_8"` was expected).

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/authclient/passkeys.go internal/authclient/keys.go internal/authclient/passkeys_test.go internal/authclient/keys_test.go
git commit -m "Add authclient passkey management and key lookup" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 5: Web UI — log failed session checks; the login page during an outage

**Files:**
- Modify: `internal/webui/auth.go`, `internal/webui/auth_seam_test.go`
- Create: `internal/webui/auth_outage_test.go`

**Dependencies:** none (parallel with Tasks 1–4)

Plan B follow-ups:
- `sessionCheckFailed` becomes a `Handler` method and logs `Warn("auth: session check failed", "error", err)` on its 502 branch. No auth error carries the token (the client never puts a request body into an error), so the line can't leak it; the test checks.
- **`handleLoginPage` during an outage (revisited, decision D3).** Plan B rendered the ordinary login form for a cookie whose check failed, and a bare-text 502 when `Info` failed. Now both cases render the login template **with status 502**, the existing "Сервис авторизации недоступен" banner (never the wrong-password or expired banner, whatever the query says), no passkey button, and the cookie kept. A dead cookie (`ErrInvalidSession`) is an ordinary 200 login page, as before.

**Changed assertion (deliberate):** `TestSessionCheckFailure_Is502NeverALogout`'s last check (`/login` with a cookie whose check failed) was `200`, "the login page still renders"; it is now `502` with the banner. Because every translation is also inlined into the page as `window.MIRANDA_I18N`, the tests match the banner's rendered `<span>`.

- [ ] **Step 1: Write the failing tests**

`internal/webui/auth_outage_test.go`:

```go
package webui

// Plan C: what the web UI logs and shows while the auth backend can't
// answer.

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

// The login page's alert texts as rendered (ru). Every translation is also
// inlined as window.MIRANDA_I18N, so tests match the alert's <span>.
const (
	bannerUnavailable   = "<span>Сервис авторизации недоступен. Попробуйте позже.</span>"
	bannerWrongPassword = "<span>Неверное имя пользователя или пароль.</span>"
)

// withLogs points h's logger at a buffer.
func withLogs(h *Handler) *bytes.Buffer {
	var buf bytes.Buffer
	h.logger = slog.New(slog.NewTextHandler(&buf, nil))
	return &buf
}

func TestSessionCheckFailure_LogsTheErrorNeverTheToken(t *testing.T) {
	for _, backendErr := range backendErrors {
		h := newStubHandler(t, &stubAuth{validateErr: backendErr})
		logs := withLogs(h)

		for _, path := range []string{"/", "/api/session"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "secret-token-Zq7"})
			require.Equal(t, http.StatusBadGateway, serveStub(h, req).Code)
		}

		require.Contains(t, logs.String(), `level=WARN msg="auth: session check failed"`, "%v", backendErr)
		require.Contains(t, logs.String(), "error=", "%v", backendErr)
		require.NotContains(t, logs.String(), "secret-token-Zq7")
	}
}

func TestSessionCheck_InvalidSessionIsNotLogged(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	logs := withLogs(h)
	serveStub(h, stubRequest(http.MethodGet, "/"))
	require.NotContains(t, logs.String(), "session check failed", "a dead cookie is routine, not a warning")
}

func TestLoginPage_OutageShowsTheUnavailableBanner(t *testing.T) {
	cases := map[string]*stubAuth{
		"session check failed": {validateErr: auth.ErrUnavailable, info: auth.Info{WebAuthnEnabled: true}},
		"info failed":          {validateErr: auth.ErrInvalidSession, infoErr: auth.ErrUnavailable},
	}
	for name, stub := range cases {
		h := newStubHandler(t, stub)
		logs := withLogs(h)

		rec := serveStub(h, stubRequest(http.MethodGet, "/login?error=1&expired=1"))

		require.Equal(t, http.StatusBadGateway, rec.Code, name)
		require.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"), name)
		body := rec.Body.String()
		require.Contains(t, body, bannerUnavailable, name)
		require.NotContains(t, body, bannerWrongPassword, "%s: never the wrong-password text", name)
		require.NotContains(t, body, "<span>Сессия истекла", name)
		require.NotContains(t, body, `id="password-divider"`, "%s: no passkey button while the backend can't answer", name)
		require.Contains(t, body, `name="password"`, "%s: the form is still there", name)
		require.Empty(t, rec.Header().Values("Set-Cookie"), name)
		require.Contains(t, logs.String(), "level=WARN", name)
	}
}

func TestLoginPage_DeadCookieIsAnOrdinaryLoginPage(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	rec := serveStub(h, stubRequest(http.MethodGet, "/login?error=1"))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), bannerWrongPassword)
	require.NotContains(t, rec.Body.String(), bannerUnavailable)
}
```

~~~diff
diff --git a/internal/webui/auth_seam_test.go b/internal/webui/auth_seam_test.go
--- a/internal/webui/auth_seam_test.go
+++ b/internal/webui/auth_seam_test.go
@@ -117,7 +117,9 @@ func TestSessionCheckFailure_Is502NeverALogout(t *testing.T) {
 		require.Empty(t, api.Header().Values("Set-Cookie"))
 
 		login := serveStub(h, stubRequest(http.MethodGet, "/login"))
-		require.Equal(t, http.StatusOK, login.Code, "the login page still renders")
+		require.Equal(t, http.StatusBadGateway, login.Code, "the login page renders, as a 502 (Plan C)")
+		require.Contains(t, login.Body.String(), bannerUnavailable)
+		require.Empty(t, login.Header().Values("Set-Cookie"))
 	}
 }
 
~~~

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/webui/ -run 'SessionCheck|LoginPage'`
Expected: FAIL: `TestSessionCheckFailure_LogsTheErrorNeverTheToken` (no log line), `TestLoginPage_OutageShowsTheUnavailableBanner` (200 or bare text), `TestSessionCheckFailure_Is502NeverALogout` (200).

- [ ] **Step 3: Implement**

~~~diff
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -21,7 +21,7 @@ func (h *Handler) requireAuth(next http.Handler) http.Handler {
 	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
 		user, err := h.authenticatedUser(r)
 		if err != nil {
-			if sessionCheckFailed(w, err) {
+			if h.sessionCheckFailed(w, err) {
 				return
 			}
 			http.Redirect(w, r, "/login", http.StatusSeeOther)
@@ -38,7 +38,7 @@ func (h *Handler) requireAuthAPI(next http.Handler) http.Handler {
 	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
 		user, err := h.authenticatedUser(r)
 		if err != nil {
-			if sessionCheckFailed(w, err) {
+			if h.sessionCheckFailed(w, err) {
 				return
 			}
 			http.Error(w, "unauthorized", http.StatusUnauthorized)
@@ -57,11 +57,13 @@ const errAuthUnavailableText = "auth service unavailable"
 // ErrRateLimited or any other error means the session's state is unknown
 // (extraction plan §4.4). Never a 401 or a redirect, which auth-fetch.js
 // treats as "logged out", so an outage doesn't throw every user back to the
-// login page. The local implementation only ever returns ErrInvalidSession.
-func sessionCheckFailed(w http.ResponseWriter, err error) bool {
+// login page. It logs the error (never the token: no auth error carries
+// it). The local implementation only ever returns ErrInvalidSession.
+func (h *Handler) sessionCheckFailed(w http.ResponseWriter, err error) bool {
 	if errors.Is(err, auth.ErrInvalidSession) {
 		return false
 	}
+	h.logger.Warn("auth: session check failed", "error", err)
 	http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
 	return true
 }
@@ -150,27 +152,41 @@ func currentUser(r *http.Request) *users.User {
 	return &u
 }
 
+// handleLoginPage renders the login form. While the auth backend can't
+// answer — the cookie's session check failed with anything but
+// ErrInvalidSession, or Info failed — it still renders the form, but with
+// status 502, the "auth service unavailable" banner (never the
+// wrong-password or expired one) and no passkey button: the user sees why
+// nothing works instead of a bare error page, and a cookie whose state is
+// unknown is kept (§4.4), so the session resumes once the service is back.
 func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
-	if _, err := h.authenticatedUser(r); err == nil {
+	_, err := h.authenticatedUser(r)
+	if err == nil {
 		http.Redirect(w, r, "/", http.StatusSeeOther)
 		return
 	}
+	outage := false
+	if !errors.Is(err, auth.ErrInvalidSession) {
+		h.logger.Warn("auth: session check failed", "error", err)
+		outage = true
+	}
 	passkeys, err := h.passkeysEnabled(r.Context())
 	if err != nil {
 		h.logger.Warn("auth: info failed", "error", err)
-		http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
-		return
+		outage = true
 	}
+	passkeys = passkeys && !outage
 
 	lang := h.resolveLanguage(r, nil)
 	strings := localizedStrings(lang)
+	query := r.URL.Query()
 	data := loginPageData{
 		Lang:            lang,
 		Strings:         strings,
 		StringsJSON:     stringsJSON(strings),
-		Error:           r.URL.Query().Get("error") == "1",
-		Unavailable:     r.URL.Query().Get("error") == "unavailable",
-		Expired:         r.URL.Query().Get("expired") == "1",
+		Error:           !outage && query.Get("error") == "1",
+		Unavailable:     outage || query.Get("error") == "unavailable",
+		Expired:         !outage && query.Get("expired") == "1",
 		Languages:       languageOptions(lang),
 		WebAuthnEnabled: passkeys,
 		AssetVersion:    h.assetVersion,
@@ -181,6 +197,9 @@ func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
 	// never be served stale from cache either.
 	w.Header().Set("Cache-Control", "no-store")
 	w.Header().Set("Content-Type", "text/html; charset=utf-8")
+	if outage {
+		w.WriteHeader(http.StatusBadGateway)
+	}
 	_ = h.loginTmpl.Execute(w, data)
 }
 
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/webui/ -race`
Expected: `ok` (the characterization tests are unchanged and pass).

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/webui/auth.go internal/webui/auth_seam_test.go internal/webui/auth_outage_test.go
git commit -m "Log failed session checks; show the outage banner on the login page" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 6: httpapi — log the 502 branch of `writeAuthError`

**Files:**
- Modify: `internal/httpapi/server.go`, `internal/httpapi/upload.go`, `internal/httpapi/auth_seam_test.go`

**Dependencies:** none (parallel with Tasks 1–5)

`writeAuthError` becomes a `Server` method so it can log `Warn("auth: session check failed", "error", err)` on the 502 branch only; a plain 401 (no credentials) logs nothing. Five call sites change from `writeAuthError(w, err)` to `s.writeAuthError(w, err)`.

- [ ] **Step 1: Write the failing test**

~~~diff
diff --git a/internal/httpapi/auth_seam_test.go b/internal/httpapi/auth_seam_test.go
--- a/internal/httpapi/auth_seam_test.go
+++ b/internal/httpapi/auth_seam_test.go
@@ -5,8 +5,10 @@ package httpapi
 // implementation never reports and Plan C's remote client will.
 
 import (
+	"bytes"
 	"context"
 	"errors"
+	"log/slog"
 	"net/http"
 	"net/http/httptest"
 	"strings"
@@ -128,3 +130,23 @@ func TestAuthorize_InvalidSessionFallsBackToTheBearerToken(t *testing.T) {
 	require.Equal(t, http.StatusOK, postInput(t, ts.URL, "tok", "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}))
 	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, "tok", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
 }
+
+// Plan C: the 502 branch logs the session-check error, never the cookie;
+// a plain 401 logs nothing.
+func TestAuthorize_SessionCheckFailureIsLoggedWithoutTheToken(t *testing.T) {
+	var logs bytes.Buffer
+	o, _, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
+	server := NewServer(o, o.Hub(), "bearer-secret", nil, slog.New(slog.NewTextHandler(&logs, nil)), nil,
+		failingSessions{err: auth.Wrap(auth.ErrUnavailable, errors.New("dial tcp: connection refused"))})
+	ts := httptest.NewServer(server)
+	t.Cleanup(ts.Close)
+
+	require.Equal(t, http.StatusUnauthorized, statusOf(t, http.MethodPost, ts.URL+"/api/v1/input", "", ""))
+	require.NotContains(t, logs.String(), "level=WARN", "a request without credentials is not an auth-service problem")
+
+	require.Equal(t, http.StatusBadGateway, statusOf(t, http.MethodPost, ts.URL+"/api/v1/input", "cookie-secret-Zq7", ""))
+	require.Contains(t, logs.String(), `level=WARN msg="auth: session check failed"`)
+	require.Contains(t, logs.String(), "connection refused")
+	require.NotContains(t, logs.String(), "cookie-secret-Zq7")
+	require.NotContains(t, logs.String(), "bearer-secret")
+}
~~~

- [ ] **Step 2: Run it and watch it fail**

Run: `go test ./internal/httpapi/ -run SessionCheckFailureIsLogged`
Expected: FAIL: the log has no `auth: session check failed` line.

- [ ] **Step 3: Implement**

~~~diff
diff --git a/internal/httpapi/server.go b/internal/httpapi/server.go
--- a/internal/httpapi/server.go
+++ b/internal/httpapi/server.go
@@ -172,7 +172,7 @@ func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
 
 	sessionUser, err := s.authorize(r)
 	if err != nil {
-		writeAuthError(w, err)
+		s.writeAuthError(w, err)
 		return
 	}
 
@@ -256,13 +256,15 @@ var errUnauthorized = errors.New("httpapi: unauthorized")
 
 // writeAuthError answers an authorize failure: 401 for errUnauthorized,
 // 502 for a failed session check (extraction plan §4.4: an outage must not
-// look like a logout to the browser). The local implementation only ever
+// look like a logout to the browser), logged with its error — never the
+// token, which no auth error carries. The local implementation only ever
 // fails a session check with auth.ErrInvalidSession.
-func writeAuthError(w http.ResponseWriter, err error) {
+func (s *Server) writeAuthError(w http.ResponseWriter, err error) {
 	if errors.Is(err, errUnauthorized) {
 		http.Error(w, "unauthorized", http.StatusUnauthorized)
 		return
 	}
+	s.logger.Warn("auth: session check failed", "error", err)
 	http.Error(w, "auth service unavailable", http.StatusBadGateway)
 }
 
@@ -280,7 +282,7 @@ func (s *Server) bearerAuthorized(r *http.Request) bool {
 // not something to leave open to anyone who finds the URL.
 func (s *Server) handleWSLogs(w http.ResponseWriter, r *http.Request) {
 	if _, err := s.authorize(r); err != nil {
-		writeAuthError(w, err)
+		s.writeAuthError(w, err)
 		return
 	}
 
@@ -348,7 +350,7 @@ func (s *Server) handleWSLogs(w http.ResponseWriter, r *http.Request) {
 func (s *Server) handleWSChat(w http.ResponseWriter, r *http.Request) {
 	sessionUser, err := s.authorize(r)
 	if err != nil {
-		writeAuthError(w, err)
+		s.writeAuthError(w, err)
 		return
 	}
 	if sessionUser == "" || sessionUser != r.PathValue("username") {
diff --git a/internal/httpapi/upload.go b/internal/httpapi/upload.go
--- a/internal/httpapi/upload.go
+++ b/internal/httpapi/upload.go
@@ -55,7 +55,7 @@ type UploadResponse struct {
 func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
 	sessionUser, err := s.authorize(r)
 	if err != nil {
-		writeAuthError(w, err)
+		s.writeAuthError(w, err)
 		return
 	}
 	if s.upload == nil {
@@ -247,7 +247,7 @@ func (s *Server) handleFilesServe(w http.ResponseWriter, r *http.Request) {
 func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
 	sessionUser, err := s.authorize(r)
 	if err != nil {
-		writeAuthError(w, err)
+		s.writeAuthError(w, err)
 		return
 	}
 	if s.upload == nil {
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/httpapi/ -race`
Expected: `ok`.

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/httpapi/server.go internal/httpapi/upload.go internal/httpapi/auth_seam_test.go
git commit -m "Log failed session checks in httpapi" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 7: Web UI — statuses and messages for miranda-auth's error codes

**Files:**
- Modify: `internal/webui/auth.go`, `webauthn.go`, `view.go`, `templates/login.html`, `i18n/locales/{ru,be,en}.json`, `static/js/webauthn.js`, `static/js/screens/profile.js`, `static/js/auth-fetch.js`, `auth_seam_test.go`
- Create: `internal/webui/auth_codes_test.go`

**Dependencies:** Task 5 (same files; `bannerWrongPassword`)

The codes with no local counterpart (Plan B open question 1, extraction plan §5.2):

| Code | Where | Browser sees |
|---|---|---|
| anything but `INVALID_CREDENTIALS` and `RATE_LIMITED` (`UNAVAILABLE`, `INTERNAL`, an unexpected code, a transport error) | `POST /login` | `303 /login?error=unavailable` (logged at Warn): a service fault never reads as "wrong password", so nobody retries a right password into the rate limiter. Only `ErrInvalidCredentials` is `?error=1`. |
| `RATE_LIMITED` | `POST /login` | `303 /login?error=rate_limited&retry=N`, N = `Retry-After` in minutes rounded up, 1–1440; the page shows `login_rate_limited` ("Слишком много неудачных попыток входа. Попробуйте снова через N мин."; be, en translated). Logged at Info with the delay only, never the (unverified) username. |
| `ORIGIN_NOT_ALLOWED` | every ceremony finish | `403` (body `… origin not allowed: <message>`, at login `login failed: <message>`). `auth-fetch.js` no longer treats a `403` from `/api/webauthn/…` as an expired session (every other `401`/`403` still sends the page to `/login?expired=1`), so the profile screen stays put; `registerPasskey` rejects with `.status` and `profile.js` shows `profile_passkey_origin_not_allowed` ("С этого адреса нельзя добавить ключ доступа."; be, en translated) for a `403`. The login page keeps its one generic passkey error (`login_biometric_error`). |
| `BAD_CREDENTIAL` | `login/finish` | `400` (register/probe finish: 400 as before) |
| `WEBAUTHN_DISABLED` | every passkey route (passkeys switched off while `Info` was cached) | `404 WEBAUTHN_DISABLED`, the body `requirePasskeys` answers |
| `UNKNOWN_CREDENTIAL` | `probe-begin` | `404` (was 500) |
| `LAST_KEY_SLOT` | `DELETE /api/webauthn/credentials/{id}` | `409` "this passkey holds your only key slot"; `profile.js` shows `profile_passkey_last_slot` for a 409 (`deleteCredential` now rejects with `.status`, as `loginWithPasskey` already did) |
| `INVALID_CEREMONY`, `INVALID_ASSERTION` | `login/finish` | `401`, as before |

**Changed test (deliberate):** `TestPasskeyRoutes_FollowInfoPerRequest` used `ErrWebAuthnDisabled` as "some passkey error" to prove a route reached its handler (a 500). That error is now itself a 404, so the stub returns a plain error instead; no assertion changes.

`handleLoginSubmit` reads the rate-limit error with `limited, isLimited := errors.AsType[*auth.RateLimitedError](err)` (Go 1.26's generic `errors.AsType`, the module's idiom; same result as `errors.As` with a variable). Executed as `6207e4d` plus the review follow-up `a6c17dc` (the `auth-fetch.js`/`webauthn.js`/`profile.js` 403 handling, the new string, and `handleLoginSubmit`'s doc comment, which still described Plan B's "any other failure is `?error=1`"), folded in here.

- [ ] **Step 1: Write the failing tests**

`internal/webui/auth_codes_test.go`:

```go
package webui

// Plan C: the statuses and messages for miranda-auth error codes that have
// no local counterpart (extraction plan §5.2).

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

// liveStub is a stubAuth with passkeys on and a live session for alex.
func liveStub() *stubAuth {
	return &stubAuth{info: auth.Info{WebAuthnEnabled: true}, validate: auth.Session{User: auth.User{Username: "alex"}}}
}

func TestPasswordLogin_RateLimitedRedirectsWithTheMinutes(t *testing.T) {
	for retry, minutes := range map[time.Duration]string{
		30 * time.Second: "1", 61 * time.Second: "2", 15 * time.Minute: "15", 100 * time.Hour: "1440",
	} {
		h := newStubHandler(t, &stubAuth{loginErr: &auth.RateLimitedError{RetryAfter: retry}})
		rec := postLoginForm(h, "alex", "x")
		require.Equal(t, http.StatusSeeOther, rec.Code)
		require.Equal(t, "/login?error=rate_limited&retry="+minutes, rec.Header().Get("Location"), retry)
		require.Empty(t, rec.Header().Values("Set-Cookie"))
	}
}

// Only ErrInvalidCredentials is "wrong password"; any other failure is the
// service's, shown as unavailable, so a right password isn't retried into
// the rate limiter.
func TestPasswordLogin_OnlyInvalidCredentialsIsAWrongPassword(t *testing.T) {
	for err, location := range map[error]string{
		auth.ErrInvalidCredentials:                     "/login?error=1",
		auth.ErrUnavailable:                            "/login?error=unavailable",
		auth.Wrap(auth.ErrInternal, nil):               "/login?error=unavailable",
		auth.ErrUnknownCredential:                      "/login?error=unavailable",
		auth.ErrBadCredential:                          "/login?error=unavailable",
		auth.ErrInvalidSession:                         "/login?error=unavailable",
		auth.ErrNotFound:                               "/login?error=unavailable",
		auth.ErrBadRequest:                             "/login?error=unavailable",
		errors.New("authclient: something unforeseen"): "/login?error=unavailable",
	} {
		h := newStubHandler(t, &stubAuth{loginErr: err})
		rec := postLoginForm(h, "alex", "x")
		require.Equal(t, http.StatusSeeOther, rec.Code, "%v", err)
		require.Equal(t, location, rec.Header().Get("Location"), "%v", err)
		require.Empty(t, rec.Header().Values("Set-Cookie"), "%v", err)
	}
}

func TestLoginPage_RateLimitedText(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	for query, want := range map[string]string{
		"retry=15":    "<span>Слишком много неудачных попыток входа. Попробуйте снова через 15 мин.</span>",
		"retry=abc":   "через 1 мин.</span>",
		"retry=0":     "через 1 мин.</span>",
		"retry=99999": "через 1440 мин.</span>",
	} {
		rec := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=rate_limited&"+query, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), want, query)
		require.NotContains(t, rec.Body.String(), bannerWrongPassword, query)
	}
	req := httptest.NewRequest(http.MethodGet, "/login?error=rate_limited&retry=3", nil)
	req.AddCookie(&http.Cookie{Name: langCookieName, Value: "en"})
	require.Contains(t, serveStub(h, req).Body.String(), "<span>Too many failed sign-in attempts. Try again in 3 min.</span>")
}

func TestPasskeyLoginFinish_StatusPerCode(t *testing.T) {
	for err, status := range map[error]int{
		auth.ErrOriginNotAllowed:   http.StatusForbidden,
		auth.ErrBadCredential:      http.StatusBadRequest,
		auth.ErrWebAuthnDisabled:   http.StatusNotFound,
		auth.ErrInvalidCeremony:    http.StatusUnauthorized,
		auth.ErrInvalidAssertion:   http.StatusUnauthorized,
		auth.ErrUnavailable:        http.StatusBadGateway,
		auth.ErrInternal:           http.StatusInternalServerError,
		auth.ErrInvalidCredentials: http.StatusUnauthorized,
	} {
		stub := liveStub()
		stub.loginErr = err
		h := newStubHandler(t, stub)
		req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
		require.Equal(t, status, serveStub(h, req).Code, "%v", err)
	}
}

func TestPasskeyEndpoints_WebAuthnDisabledSinceInfoWasAnswered(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrWebAuthnDisabled
	h := newStubHandler(t, stub)
	for _, route := range [][2]string{
		{http.MethodPost, "/api/webauthn/login/begin"},
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
	} {
		rec := serveStub(h, stubRequest(route[0], route[1]))
		require.Equal(t, http.StatusNotFound, rec.Code, route[1])
		require.Equal(t, "WEBAUTHN_DISABLED\n", rec.Body.String(), route[1])
	}
}

func TestPasskeyCeremonies_OriginNotAllowedIs403(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrOriginNotAllowed
	h := newStubHandler(t, stub)
	for _, path := range []string{"/api/webauthn/register/finish", "/api/webauthn/register/probe-finish"} {
		require.Equal(t, http.StatusForbidden, serveStub(h, stubRequest(http.MethodPost, path)).Code, path)
	}
}

func TestProbeBegin_UnknownCredentialIs404(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrUnknownCredential
	h := newStubHandler(t, stub)
	require.Equal(t, http.StatusNotFound, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/register/probe-begin")).Code)
}

func TestDeleteCredential_LastKeySlotIs409(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrLastKeySlot
	h := newStubHandler(t, stub)
	rec := serveStub(h, stubRequest(http.MethodDelete, "/api/webauthn/credentials/AQID"))
	require.Equal(t, http.StatusConflict, rec.Code)
	require.Equal(t, "this passkey holds your only key slot\n", rec.Body.String())
}

// The profile screen's 409 message exists in every language.
func TestLastKeySlotMessage_IsTranslated(t *testing.T) {
	for _, lang := range []string{"ru", "be", "en"} {
		require.NotEmpty(t, localizedStrings(lang)["profile_passkey_last_slot"], lang)
		require.Contains(t, localizedStrings(lang)["login_rate_limited"], "{minutes}", lang)
	}
}
```

~~~diff
diff --git a/internal/webui/auth_seam_test.go b/internal/webui/auth_seam_test.go
--- a/internal/webui/auth_seam_test.go
+++ b/internal/webui/auth_seam_test.go
@@ -245,7 +245,10 @@ func TestNew_NeverCallsInfo(t *testing.T) {
 }
 
 func TestPasskeyRoutes_FollowInfoPerRequest(t *testing.T) {
-	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, passkeyErr: auth.ErrWebAuthnDisabled}
+	// passkeyErr is a plain error (a 500): since Plan C an
+	// ErrWebAuthnDisabled from the backend is itself a 404, which would
+	// hide whether the route reached the handler.
+	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, passkeyErr: errors.New("stub passkey error")}
 	h := newStubHandler(t, stub)
 	routes := []struct{ method, path string }{
 		{http.MethodPost, "/api/webauthn/login/begin"},
~~~

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/webui/ -run 'RateLimited|PerCode|SinceInfo|OriginNot|UnknownCred|LastKey'`
Expected: FAIL: the new tests (the rate limit and `ErrInternal` redirect to `?error=1`, the codes fall into each endpoint's default, the strings don't exist). Run `go test ./internal/webui/ -run OnlyInvalidCredentials` too: FAIL, `expected: "/login?error=unavailable"`, `actual: "/login?error=1"`.

- [ ] **Step 3: Implement**

~~~diff
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -5,6 +5,8 @@ import (
 	"errors"
 	"math"
 	"net/http"
+	"strconv"
+	"strings"
 	"time"
 
 	"github.com/archer-developer/miranda/internal/auth"
@@ -178,14 +180,16 @@ func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
 	passkeys = passkeys && !outage
 
 	lang := h.resolveLanguage(r, nil)
-	strings := localizedStrings(lang)
+	text := localizedStrings(lang)
 	query := r.URL.Query()
 	data := loginPageData{
 		Lang:            lang,
-		Strings:         strings,
-		StringsJSON:     stringsJSON(strings),
+		Strings:         text,
+		StringsJSON:     stringsJSON(text),
 		Error:           !outage && query.Get("error") == "1",
 		Unavailable:     outage || query.Get("error") == "unavailable",
+		RateLimited:     !outage && query.Get("error") == "rate_limited",
+		RateLimitedText: strings.ReplaceAll(text["login_rate_limited"], "{minutes}", strconv.Itoa(parseRetryMinutes(query.Get("retry")))),
 		Expired:         !outage && query.Get("expired") == "1",
 		Languages:       languageOptions(lang),
 		WebAuthnEnabled: passkeys,
@@ -205,10 +209,11 @@ func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
 
 // handleLoginSubmit logs in with the password form. The Authenticator
 // verifies the password, unlocks the user's key best-effort (a keyring
-// failure never fails a login) and creates the session. An unreachable auth
-// backend redirects back with ?error=unavailable ("auth service
-// unavailable", never the wrong-password message); any other failure with
-// ?error=1.
+// failure never fails a login) and creates the session. A failure redirects
+// back to the login page: only ErrInvalidCredentials (and an unparseable
+// form) with ?error=1, the wrong-password message; a RATE_LIMITED refusal
+// with ?error=rate_limited&retry=N (minutes); every other failure with
+// ?error=unavailable ("auth service unavailable").
 func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
 	if err := r.ParseForm(); err != nil {
 		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
@@ -216,15 +221,27 @@ func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
 	}
 
 	sess, err := h.authn.LoginPassword(r.Context(), r.FormValue("username"), r.FormValue("password"))
-	if errors.Is(err, auth.ErrUnavailable) {
+	limited, isLimited := errors.AsType[*auth.RateLimitedError](err)
+	switch {
+	case err == nil:
+	case errors.Is(err, auth.ErrInvalidCredentials):
+		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
+		return
+	case isLimited:
+		// Not the username: it is unverified, and people type passwords
+		// into username boxes.
+		h.logger.Info("auth: password login rate-limited", "retry_after", limited.RetryAfter)
+		http.Redirect(w, r, "/login?error=rate_limited&retry="+strconv.Itoa(retryMinutes(limited.RetryAfter)), http.StatusSeeOther)
+		return
+	default:
+		// ErrUnavailable and anything else (ErrInternal, a code the
+		// password login never answers): a fault, never "wrong
+		// password", so nobody retries a right password into the rate
+		// limiter.
 		h.logger.Warn("auth: password login failed, auth service unavailable", "error", err)
 		http.Redirect(w, r, "/login?error=unavailable", http.StatusSeeOther)
 		return
 	}
-	if err != nil {
-		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
-		return
-	}
 	user, ok := h.users.Get(sess.User.Username)
 	if !ok {
 		h.dropOrphanSession(r.Context(), sess)
@@ -236,6 +253,25 @@ func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
 	http.Redirect(w, r, "/", http.StatusSeeOther)
 }
 
+// maxRetryMinutes caps the "try again in N min" the login page shows, so a
+// hand-edited ?retry= can't print nonsense.
+const maxRetryMinutes = 24 * 60
+
+// retryMinutes rounds a RATE_LIMITED retry delay up to whole minutes, at
+// least 1 (extraction plan §5.2).
+func retryMinutes(d time.Duration) int {
+	return min(max(1, int(math.Ceil(d.Minutes()))), maxRetryMinutes)
+}
+
+// parseRetryMinutes reads ?retry= back, clamped to 1..maxRetryMinutes.
+func parseRetryMinutes(v string) int {
+	n, err := strconv.Atoi(v)
+	if err != nil {
+		return 1
+	}
+	return min(max(1, n), maxRetryMinutes)
+}
+
 // dropOrphanSession logs out a session the auth backend issued for a user
 // Miranda's registry doesn't know (a config mismatch; extraction plan
 // §5.2), so no session, and no unlocked key, is left behind that nothing
diff --git a/internal/webui/i18n/locales/be.json b/internal/webui/i18n/locales/be.json
--- a/internal/webui/i18n/locales/be.json
+++ b/internal/webui/i18n/locales/be.json
@@ -72,6 +72,8 @@
   "profile_add_passkey_cancel": "Скасаваць",
   "profile_passkey_nickname_placeholder": "напрыклад, iPhone",
   "profile_no_passkeys": "Пакуль няма прывязаных ключоў.",
+  "profile_passkey_last_slot": "У гэтым ключы доступу захоўваецца ваш адзіны ключ шыфравання, таму яго нельга выдаліць.",
+  "profile_passkey_origin_not_allowed": "З гэтага адраса нельга дадаць ключ доступу.",
   "profile_remove_button": "Выдаліць",
   "profile_remove_confirm_label": "Націсніце яшчэ раз, каб пацвердзіць выдаленне",
   "profile_push_title": "Push-апавяшчэнні",
@@ -90,6 +92,7 @@
   "login_error": "Няправільнае імя карыстальніка або пароль.",
   "login_expired": "Сесія скончылася. Калі ласка, увайдзіце зноў.",
   "login_unavailable": "Сэрвіс аўтарызацыі недаступны. Паспрабуйце пазней.",
+  "login_rate_limited": "Занадта шмат няўдалых спроб уваходу. Паспрабуйце зноў праз {minutes} хв.",
   "login_or_divider": "або",
   "login_biometric_button": "Увайсці па біяметрыі",
   "login_biometric_error": "Не атрымалася ўвайсці па біяметрыі. Паспрабуйце пароль.",
diff --git a/internal/webui/i18n/locales/en.json b/internal/webui/i18n/locales/en.json
--- a/internal/webui/i18n/locales/en.json
+++ b/internal/webui/i18n/locales/en.json
@@ -72,6 +72,8 @@
   "profile_add_passkey_cancel": "Cancel",
   "profile_passkey_nickname_placeholder": "e.g. iPhone",
   "profile_no_passkeys": "No passkeys registered yet.",
+  "profile_passkey_last_slot": "This passkey holds your only encryption key slot, so it can't be removed.",
+  "profile_passkey_origin_not_allowed": "Passkeys can't be added from this address.",
   "profile_remove_button": "Remove",
   "profile_remove_confirm_label": "Click again to confirm removing",
   "profile_push_title": "Push notifications",
@@ -90,6 +92,7 @@
   "login_error": "Invalid username or password.",
   "login_expired": "Your session has expired. Please log in again.",
   "login_unavailable": "The sign-in service is unavailable. Try again later.",
+  "login_rate_limited": "Too many failed sign-in attempts. Try again in {minutes} min.",
   "login_or_divider": "or",
   "login_biometric_button": "Sign in with biometrics",
   "login_biometric_error": "Biometric sign-in failed. Try your password instead.",
diff --git a/internal/webui/i18n/locales/ru.json b/internal/webui/i18n/locales/ru.json
--- a/internal/webui/i18n/locales/ru.json
+++ b/internal/webui/i18n/locales/ru.json
@@ -72,6 +72,8 @@
   "profile_add_passkey_cancel": "Отмена",
   "profile_passkey_nickname_placeholder": "например, iPhone",
   "profile_no_passkeys": "Пока нет привязанных ключей.",
+  "profile_passkey_last_slot": "В этом ключе доступа хранится ваш единственный ключ шифрования, поэтому его нельзя удалить.",
+  "profile_passkey_origin_not_allowed": "С этого адреса нельзя добавить ключ доступа.",
   "profile_remove_button": "Удалить",
   "profile_remove_confirm_label": "Нажмите ещё раз, чтобы подтвердить удаление",
   "profile_push_title": "Push-уведомления",
@@ -90,6 +92,7 @@
   "login_error": "Неверное имя пользователя или пароль.",
   "login_expired": "Сессия истекла. Пожалуйста, войдите снова.",
   "login_unavailable": "Сервис авторизации недоступен. Попробуйте позже.",
+  "login_rate_limited": "Слишком много неудачных попыток входа. Попробуйте снова через {minutes} мин.",
   "login_or_divider": "или",
   "login_biometric_button": "Войти по биометрии",
   "login_biometric_error": "Не удалось войти по биометрии. Попробуйте пароль.",
diff --git a/internal/webui/static/js/screens/profile.js b/internal/webui/static/js/screens/profile.js
--- a/internal/webui/static/js/screens/profile.js
+++ b/internal/webui/static/js/screens/profile.js
@@ -133,7 +133,10 @@ function passkeyRow(cred, onRemoved) {
       showToast(t("profile_remove_button", "Remove") + " — " + (cred.nickname || cred.id), "success");
       onRemoved();
     } catch (err) {
-      showToast(`${t("request_failed", "Request failed:")} ${err}`, "error");
+      const message = err?.status === 409
+        ? t("profile_passkey_last_slot", "This passkey holds your only encryption key slot, so it can't be removed.")
+        : `${t("request_failed", "Request failed:")} ${err}`;
+      showToast(message, "error");
       removeBtn.disabled = false;
       disarm();
     }
@@ -248,7 +251,12 @@ function mountPasskeys(container) {
       showToast(t("memory_saved", "Saved"), "success");
       renderCredentials(listEl);
     } catch (err) {
-      showToast(`${t("request_failed", "Request failed:")} ${err}`, "error");
+      // 403: the auth service refused a passkey ceremony from this address
+      // (auth-fetch.js lets this 403 through instead of logging out).
+      const message = err?.status === 403
+        ? t("profile_passkey_origin_not_allowed", "Passkeys can't be added from this address.")
+        : `${t("request_failed", "Request failed:")} ${err}`;
+      showToast(message, "error");
     } finally {
       confirmBtn.disabled = false;
       confirmBtn.textContent = original;
diff --git a/internal/webui/static/js/webauthn.js b/internal/webui/static/js/webauthn.js
--- a/internal/webui/static/js/webauthn.js
+++ b/internal/webui/static/js/webauthn.js
@@ -227,7 +227,13 @@ export async function registerPasskey(nickname) {
     headers: { "Content-Type": "application/json" },
     body: JSON.stringify(body),
   });
-  if (!finishRes.ok) throw new Error(`registration failed: ${finishRes.status} ${await finishRes.text()}`);
+  if (!finishRes.ok) {
+    // .status lets the profile screen tell a 403 (ORIGIN_NOT_ALLOWED)
+    // apart from other failures.
+    const err = new Error(`registration failed: ${finishRes.status} ${await finishRes.text()}`);
+    err.status = finishRes.status;
+    throw err;
+  }
   rememberPasskeyLogin();
   const info = await finishRes.json();
 
@@ -273,7 +279,10 @@ export async function listCredentials() {
   return res.json();
 }
 
+/** Deletes one passkey. A failed request rejects with an Error whose
+ * .status is the HTTP status (409: the passkey holds the user's only key
+ * slot, so the auth service refused). */
 export async function deleteCredential(id) {
   const res = await fetch(`/api/webauthn/credentials/${encodeURIComponent(id)}`, { method: "DELETE" });
-  if (!res.ok) throw new Error(`delete failed: ${res.status}`);
+  if (!res.ok) throw httpError("delete failed", res.status);
 }
diff --git a/internal/webui/templates/login.html b/internal/webui/templates/login.html
--- a/internal/webui/templates/login.html
+++ b/internal/webui/templates/login.html
@@ -84,6 +84,14 @@
         <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="13"/><line x1="12" y1="16" x2="12" y2="16.01"/></svg>
         <span>{{.Strings.login_unavailable}}</span>
       </div>
+      {{else if .RateLimited}}
+      <!-- miranda-auth's login rate limit (RATE_LIMITED): five wrong
+           passwords for one user lock that user's password login for a
+           while; the minutes come from Retry-After. -->
+      <div role="alert" class="mb-5 flex items-start gap-2.5 rounded-lg border border-(--color-danger-border) bg-(--color-danger-bg) px-3.5 py-3 text-sm text-(--color-danger-text)">
+        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true"><circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="13"/><line x1="12" y1="16" x2="12" y2="16.01"/></svg>
+        <span>{{.RateLimitedText}}</span>
+      </div>
       {{else if .Expired}}
       <!-- Reached via auth-fetch.js's global 401/403 redirect (static/js/auth-fetch.js),
            not a wrong-password submit — same alert box, a message that
diff --git a/internal/webui/view.go b/internal/webui/view.go
--- a/internal/webui/view.go
+++ b/internal/webui/view.go
@@ -128,7 +128,12 @@ type loginPageData struct {
 	// Unavailable is a password login the auth backend couldn't answer
 	// (?error=unavailable): "auth service unavailable", not the
 	// wrong-password message.
-	Unavailable     bool
+	Unavailable bool
+	// RateLimited is a password login miranda-auth refused with
+	// RATE_LIMITED (?error=rate_limited&retry=<minutes>); RateLimitedText
+	// is login_rate_limited with the minutes filled in.
+	RateLimited     bool
+	RateLimitedText string
 	Languages       []languageOption
 	WebAuthnEnabled bool
 	AssetVersion    string
diff --git a/internal/webui/webauthn.go b/internal/webui/webauthn.go
--- a/internal/webui/webauthn.go
+++ b/internal/webui/webauthn.go
@@ -12,19 +12,30 @@ import (
 	"github.com/archer-developer/miranda/internal/auth"
 )
 
-// passkeyAuthError answers the two auth-seam errors every passkey endpoint
-// shares — ErrUnavailable (502, see authUnavailable) and ErrInvalidSession
-// (401: the session died between the middleware and this call) — and
-// reports whether it did.
+// passkeyAuthError answers the auth-seam errors every passkey endpoint
+// shares and reports whether it did:
+//   - ErrUnavailable: 502 (see authUnavailable);
+//   - ErrInvalidSession: 401 (the session died between the middleware and
+//     this call);
+//   - ErrWebAuthnDisabled: 404 WEBAUTHN_DISABLED, as requirePasskeys
+//     answers (passkeys were switched off since Info was cached);
+//   - ErrOriginNotAllowed: 403 (miranda-auth refused a ceremony run on an
+//     origin outside the miranda client's allowed_origins; §5.2).
 func passkeyAuthError(w http.ResponseWriter, err error) bool {
 	if authUnavailable(w, err) {
 		return true
 	}
-	if errors.Is(err, auth.ErrInvalidSession) {
+	switch {
+	case errors.Is(err, auth.ErrInvalidSession):
 		http.Error(w, "unauthorized", http.StatusUnauthorized)
-		return true
+	case errors.Is(err, auth.ErrWebAuthnDisabled):
+		http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
+	case errors.Is(err, auth.ErrOriginNotAllowed):
+		http.Error(w, "origin not allowed: "+err.Error(), http.StatusForbidden)
+	default:
+		return false
 	}
-	return false
+	return true
 }
 
 // cookieToken reads the session cookie requireAuthAPI already validated.
@@ -117,6 +128,10 @@ func (h *Handler) handleWebAuthnLoginBegin(w http.ResponseWriter, r *http.Reques
 	if authUnavailable(w, err) {
 		return
 	}
+	if errors.Is(err, auth.ErrWebAuthnDisabled) {
+		http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
+		return
+	}
 	h.logger.Warn("webauthn: discoverable login begin failed",
 		"error", err, "remote_addr", r.RemoteAddr, "user_agent", r.UserAgent())
 	http.Error(w, "internal error", http.StatusInternalServerError)
@@ -189,7 +204,7 @@ func (h *Handler) handleWebAuthnLoginFinish(w http.ResponseWriter, r *http.Reque
 		// already worked around).
 		h.logger.Warn("webauthn: discoverable login failed",
 			"error", err, "remote_addr", r.RemoteAddr, "user_agent", r.UserAgent())
-		http.Error(w, "login failed: "+err.Error(), http.StatusUnauthorized)
+		http.Error(w, "login failed: "+err.Error(), passkeyLoginStatus(err))
 		return
 	}
 
@@ -204,6 +219,24 @@ func (h *Handler) handleWebAuthnLoginFinish(w http.ResponseWriter, r *http.Reque
 	writeJSON(w, map[string]string{"redirect": "/"})
 }
 
+// passkeyLoginStatus is the status of a failed passkey login/finish that
+// isn't an outage or ErrInternal: 403 for ORIGIN_NOT_ALLOWED, 400 for a
+// malformed credential, 404 when passkeys are off, and 401 as before for
+// everything else (INVALID_CEREMONY, INVALID_ASSERTION). login.js shows
+// one generic message for all of them.
+func passkeyLoginStatus(err error) int {
+	switch {
+	case errors.Is(err, auth.ErrOriginNotAllowed):
+		return http.StatusForbidden
+	case errors.Is(err, auth.ErrBadCredential):
+		return http.StatusBadRequest
+	case errors.Is(err, auth.ErrWebAuthnDisabled):
+		return http.StatusNotFound
+	default:
+		return http.StatusUnauthorized
+	}
+}
+
 // handleWebAuthnListCredentials lists the logged-in user's registered
 // passkeys for the profile screen's "manage passkeys" section, as a bare
 // JSON array (null when there are none).
@@ -242,6 +275,12 @@ func (h *Handler) handleWebAuthnDeleteCredential(w http.ResponseWriter, r *http.
 		if passkeyAuthError(w, err) {
 			return
 		}
+		if errors.Is(err, auth.ErrLastKeySlot) {
+			// profile.js shows profile_passkey_last_slot for a 409.
+			h.logger.Warn("webauthn: refused to delete the passkey holding the last key slot", "username", currentUser(r).Username)
+			http.Error(w, "this passkey holds your only key slot", http.StatusConflict)
+			return
+		}
 		http.Error(w, "internal error", http.StatusInternalServerError)
 		return
 	}
@@ -304,6 +343,10 @@ func (h *Handler) handleWebAuthnRegisterProbeBegin(w http.ResponseWriter, r *htt
 		if passkeyAuthError(w, err) {
 			return
 		}
+		if errors.Is(err, auth.ErrUnknownCredential) {
+			http.Error(w, "unknown credential", http.StatusNotFound)
+			return
+		}
 		h.logger.Warn("webauthn: begin key probe failed", "username", currentUser(r).Username, "error", err)
 		http.Error(w, "internal error", http.StatusInternalServerError)
 		return
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/webui/... -race && node --check internal/webui/static/js/webauthn.js && node --input-type=module --check < internal/webui/static/js/screens/profile.js && node --input-type=module --check < internal/webui/static/js/auth-fetch.js`
Expected: `ok` (including `TestAllLanguages_HaveTheSameKeys`); the three `node --check` runs print nothing.

The repository has no JavaScript test setup, so the `auth-fetch.js` rule is checked by hand: save this as `/tmp/authfetch-check.mjs` (outside the repository) and run `node /tmp/authfetch-check.mjs internal/webui/static/js/auth-fetch.js`.

```javascript
import { pathToFileURL } from "node:url";
const mod = pathToFileURL(process.argv[2]).href;
const cases = [
  [401, "/api/memory", true],
  [403, "/api/memory", true],
  [401, "/api/webauthn/register/finish", true],
  [403, "/api/webauthn/register/finish", false],
  [403, "/api/webauthn/register/probe-finish", false],
  [403, "http://localhost:8080/api/webauthn/register/finish", false],
  [403, "REQ:/api/webauthn/register/finish", false],
  [403, "REQ:/api/history", true],
  [409, "/api/webauthn/credentials/AQID", false],
  [200, "/api/memory", false],
];
let n = 0, bad = 0;
for (const [status, url, wantRedirect] of cases) {
  globalThis.location = { href: "http://localhost:8080/" };
  globalThis.window = { fetch: async () => new Response(null, { status }) };
  await import(mod + "?" + n++);
  const input = url.startsWith("REQ:") ? new Request(new URL(url.slice(4), "http://localhost:8080")) : url;
  const res = await window.fetch(input);
  const redirected = location.href === "/login?expired=1";
  const ok = redirected === wantRedirect && res.status === status;
  if (!ok) bad++;
  console.log(`${ok ? "PASS" : "FAIL"} ${status} ${url} -> redirect=${redirected}`);
}
process.exit(bad ? 1 : 0);
```
Expected: ten `PASS` lines, exit status 0. Against the previous `auth-fetch.js` (`git show HEAD:internal/webui/static/js/auth-fetch.js > /tmp/old-auth-fetch.js`) the four `/api/webauthn/` 403 cases print `FAIL … redirect=true`.

- [ ] **Step 5: Mutation checks**

Each one alone, restoring the file afterwards (`git checkout internal/webui/`):
1. `retryMinutes` rounds down: `math.Ceil(d.Minutes())` → `math.Floor(d.Minutes())`. Run: `go test ./internal/webui/ -run 'RateLimited|Retry'`
   Expected: `--- FAIL: TestPasswordLogin_RateLimitedRedirectsWithTheMinutes` (`retry=1` where `retry=2` was expected for 1m1s).
2. `ORIGIN_NOT_ALLOWED` answers 400: in `passkeyAuthError` replace `http.StatusForbidden` with `http.StatusBadRequest`. Run: `go test ./internal/webui/ -run 'OriginNot|StatusPerCode'`
   Expected: `--- FAIL: TestPasskeyCeremonies_OriginNotAllowedIs403` (`expected: 403`, `actual: 400`, `/api/webauthn/register/finish`); `TestPasskeyLoginFinish_StatusPerCode` still passes (login/finish maps the code in `passkeyLoginStatus`).
3. `WEBAUTHN_DISABLED` answers 401: in `passkeyAuthError` replace the `ErrWebAuthnDisabled` case's `http.StatusNotFound` with `http.StatusUnauthorized`. Run: `go test ./internal/webui/ -run 'SinceInfo|FollowInfo'`
   Expected: `--- FAIL: TestPasskeyEndpoints_WebAuthnDisabledSinceInfoWasAnswered` (`expected: 404`, `actual: 401`).
4. No 1440 clamp: `return min(max(1, int(math.Ceil(d.Minutes()))), maxRetryMinutes)` → `return max(1, int(math.Ceil(d.Minutes())))`. Run: `go test ./internal/webui/ -run 'RateLimited|Retry'`
   Expected: `--- FAIL: TestPasswordLogin_RateLimitedRedirectsWithTheMinutes` (`retry=6000` where `retry=1440` was expected for 100 h).
5. `LAST_KEY_SLOT` falls through to 500: in `handleWebAuthnDeleteCredential` change `if errors.Is(err, auth.ErrLastKeySlot) {` to `if false && errors.Is(err, auth.ErrLastKeySlot) {`. Run: `go test ./internal/webui/ -run LastKey`
   Expected: `--- FAIL: TestDeleteCredential_LastKeySlotIs409` (`expected: 409`, `actual: 500`).

- [ ] **Step 6: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 7: Commit**

```bash
git add internal/webui
git commit -m "Map miranda-auth error codes to web UI statuses and messages" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 8: `cmd/miranda` — `auth.mode` wiring and the start-up users check

**Files:**
- Create: `cmd/miranda/auth_wiring.go`, `cmd/miranda/auth_wiring_test.go`
- Modify: `cmd/miranda/main.go`

**Dependencies:** Tasks 1, 4

`buildAuth` picks the implementation. Local mode is exactly Plan B's wiring, moved from `main.go` into `buildLocalAuth` (`sessionTTL` moves with it). Remote mode reads the token from `auth.token_env` (empty: fatal), the PEM from `auth.ca_cert` (missing: fatal) and builds **one** `authclient.Client` used as all four interfaces. `New` makes no network call, so Miranda starts while miranda-auth is down.

Start-up checks, never fatal (§3):
- `checkAuthUsers` calls `Users` with a 5 s timeout and logs `Warn("auth: user in users.yaml is unknown to the auth service and can't log in", "username", …)` per missing user; a failed call is one `Warn` and the check is skipped.
- `warnUnusedPasswordHashes` (remote mode only) lists the `users.yaml` users that still carry a `password_hash`, which remote mode ignores.
- `warnMissingAuthDatabases` (remote mode only; review finding) logs a `Warn` naming `storage.keyring_sqlite_path` or `storage.webauthn_sqlite_path` when it is set but Miranda cannot `stat` the file: `auth: the database file this setting names does not exist, so the backup skips it; point it at miranda-auth's file` for a missing file, `auth: the database file this setting names cannot be read, so the backup skips it; let Miranda's user read miranda-auth's file` for any other error (a data directory Miranda's user may not search). In remote mode these paths exist only for Miranda's backup (decision D8), and the backup skips a source it cannot stat without a word, so a typo or a permission would quietly stop backing up the keyring. Not an error: Miranda still starts. It cannot notice a path that was never repointed: Miranda's own `./data/keyring.db` exists, so the runbook checks the configured paths and the archive's contents (Task 12 Step 11).

What the operator sees when remote mode can't start (`run` returns the error and `main` logs `level=ERROR msg=fatal error="…"`): an empty token → `main: auth.mode remote: environment variable MIRANDA_AUTH_CLIENT_TOKEN (auth.token_env) is empty`; an unreadable `ca_cert` → `main: auth.ca_cert: open …: no such file or directory`; a file that holds no PEM certificate → `main: auth.mode remote: authclient: ca_cert holds no PEM certificate`. A readable but wrong certificate, or miranda-auth down while Miranda starts, is not fatal: the users check logs one `Warn` (`auth: could not list the auth service's users; skipping the users check`) and every page answers `502` until it can reach miranda-auth.

`TestBuildAuth_LocalModeIsAuthlocal` also asks the local `Authenticator` for `Info` and requires `WebAuthnEnabled` to be false with passkeys off: the WebAuthn dependency must stay a true nil interface, not a nil `*webauthn.Service`. That check and the "cannot be read" warning (`TestWarnMissingAuthDatabases_UnreadableIsAWarn`, skipped as root or on Windows) came from the Task 8 review: follow-up `6cecd14` in the executed branch, folded in here.

- [ ] **Step 1: Write the failing tests**

`cmd/miranda/auth_wiring_test.go`:

```go
package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
	"github.com/archer-developer/miranda/internal/authlocal"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

func bufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

// remoteConfig points auth at s, with its certificate written to disk.
func remoteConfig(t *testing.T, s *authtest.Server) config.AuthConfig {
	t.Helper()
	certPath := filepath.Join(t.TempDir(), "miranda-auth-cert.pem")
	require.NoError(t, os.WriteFile(certPath, s.CertPEM, 0o600))
	return config.AuthConfig{Mode: config.AuthModeRemote, URL: s.URL, TokenEnv: "TEST_MIRANDA_AUTH_TOKEN", CACert: certPath}
}

// B-19: in remote mode all four interfaces are the one client.
func TestBuildRemoteAuth_OneClientForAllFour(t *testing.T) {
	s := authtest.New(t)
	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
	require.NoError(t, err)

	client, ok := backend.authn.(*authclient.Client)
	require.True(t, ok)
	require.Same(t, client, backend.sessions)
	require.Same(t, client, backend.passkeys)
	require.Same(t, client, backend.keys)
}

// The wired Authenticator's logout is seen by the wired SessionValidator
// at once, end to end through the fake service.
func TestBuildRemoteAuth_LogoutIsSeenByTheValidator(t *testing.T) {
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
	require.NoError(t, err)

	sess, err := backend.authn.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	_, err = backend.sessions.Validate(context.Background(), sess.Token)
	require.NoError(t, err)
	require.NoError(t, backend.authn.Logout(context.Background(), sess.Token))
	_, err = backend.sessions.Validate(context.Background(), sess.Token)
	require.Error(t, err)
}

func TestBuildRemoteAuth_Errors(t *testing.T) {
	s := authtest.New(t)
	cfg := remoteConfig(t, s)

	_, err := buildRemoteAuth(cfg, func(string) string { return "" }, discardLogger())
	require.ErrorContains(t, err, "TEST_MIRANDA_AUTH_TOKEN")

	missing := cfg
	missing.CACert = filepath.Join(t.TempDir(), "nope.pem")
	_, err = buildRemoteAuth(missing, func(string) string { return "t" }, discardLogger())
	require.ErrorContains(t, err, "auth.ca_cert")
}

func TestBuildAuth_LocalModeIsAuthlocal(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.KeyringSQLitePath = filepath.Join(t.TempDir(), "keyring.db")
	registry, err := users.NewRegistry(nil)
	require.NoError(t, err)

	backend, cleanup, err := buildAuth(cfg, registry, discardLogger())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	_, ok := backend.authn.(*authlocal.Authenticator)
	require.True(t, ok)
	_, ok = backend.keys.(*authlocal.KeyProvider)
	require.True(t, ok)

	// Passkeys are off by default: the WebAuthn dependency must be a true
	// nil interface, not a nil *webauthn.Service, or Info reports them on.
	info, err := backend.authn.Info(context.Background())
	require.NoError(t, err)
	require.False(t, info.WebAuthnEnabled)
}

func TestCheckAuthUsers_WarnsForUsersTheServiceLacks(t *testing.T) {
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
	require.NoError(t, err)
	logger, logs := bufferLogger()

	checkAuthUsers(context.Background(), backend.authn, []config.UserConfig{{Username: "alex"}, {Username: "anna"}}, logger)

	require.Contains(t, logs.String(), `level=WARN msg="auth: user in users.yaml is unknown to the auth service and can't log in" username=anna`)
	require.NotContains(t, logs.String(), "username=alex")
}

func TestCheckAuthUsers_OutageIsAWarnNotFatal(t *testing.T) {
	s := authtest.New(t)
	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
	require.NoError(t, err)
	s.SetDown(true)
	logger, logs := bufferLogger()

	checkAuthUsers(context.Background(), backend.authn, []config.UserConfig{{Username: "alex"}}, logger)

	require.Contains(t, logs.String(), "skipping the users check")
	require.NotContains(t, logs.String(), "username=alex")
}

func TestWarnUnusedPasswordHashes(t *testing.T) {
	cfg := config.Default()
	cfg.Users = []config.UserConfig{{Username: "alex", PasswordHash: "$2a$x"}, {Username: "anna"}}

	logger, logs := bufferLogger()
	warnUnusedPasswordHashes(cfg, logger)
	require.Empty(t, logs.String(), "local mode uses the hashes")

	cfg.Auth.Mode = config.AuthModeRemote
	warnUnusedPasswordHashes(cfg, logger)
	require.Contains(t, logs.String(), "usernames=[alex]")
}

func TestWarnMissingAuthDatabases(t *testing.T) {
	dir := t.TempDir()
	keyring := filepath.Join(dir, "keyring.db")
	require.NoError(t, os.WriteFile(keyring, nil, 0o600))
	cfg := config.Default()
	cfg.Storage.KeyringSQLitePath = keyring
	cfg.Storage.WebAuthnSQLitePath = filepath.Join(dir, "typo", "webauthn.db")

	logger, logs := bufferLogger()
	warnMissingAuthDatabases(cfg, logger)
	require.Empty(t, logs.String(), "local mode opens (and creates) its own files")

	cfg.Auth.Mode = config.AuthModeRemote
	warnMissingAuthDatabases(cfg, logger)
	require.Contains(t, logs.String(), "level=WARN")
	require.Contains(t, logs.String(), "setting=storage.webauthn_sqlite_path")
	require.Contains(t, logs.String(), "does not exist")
	require.NotContains(t, logs.String(), "storage.keyring_sqlite_path", "that file exists")

	logs.Reset()
	cfg.Storage.WebAuthnSQLitePath = ""
	warnMissingAuthDatabases(cfg, logger)
	require.Empty(t, logs.String(), "an unset path is not checked")
}

// The backup skips a source it can't stat for any reason, so a file in a
// directory Miranda's user may not search is warned about too.
func TestWarnMissingAuthDatabases_UnreadableIsAWarn(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the test user cannot search (not root, not windows)")
	}
	locked := filepath.Join(t.TempDir(), "locked")
	require.NoError(t, os.Mkdir(locked, 0o700))
	keyring := filepath.Join(locked, "keyring.db")
	require.NoError(t, os.WriteFile(keyring, nil, 0o600))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	cfg := config.Default()
	cfg.Auth.Mode = config.AuthModeRemote
	cfg.Storage.KeyringSQLitePath = keyring
	cfg.Storage.WebAuthnSQLitePath = ""

	logger, logs := bufferLogger()
	warnMissingAuthDatabases(cfg, logger)
	require.Contains(t, logs.String(), "level=WARN")
	require.Contains(t, logs.String(), "setting=storage.keyring_sqlite_path")
	require.Contains(t, logs.String(), "cannot be read")
	require.NotContains(t, logs.String(), "does not exist")
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./cmd/miranda/`
Expected: the build fails: `undefined: buildRemoteAuth`, `undefined: buildAuth`, `undefined: checkAuthUsers`, `undefined: warnUnusedPasswordHashes`, `undefined: warnMissingAuthDatabases`.

- [ ] **Step 3: Implement**

`cmd/miranda/auth_wiring.go`:

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authlocal"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/keyring"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

// sessionTTL is how long a web UI login stays valid in local auth mode
// (miranda-auth has its own session_ttl). Long-lived on purpose: this is a
// home dashboard on a trusted LAN, not a public multi-tenant service, and
// re-entering a password on every visit isn't worth the marginal security
// gain here.
const sessionTTL = 30 * 24 * time.Hour

// usersCheckTimeout bounds the start-up GET /v1/users call.
const usersCheckTimeout = 5 * time.Second

// authBackend is the four auth interfaces webui, httpapi and agent_loop
// run on.
type authBackend struct {
	authn    auth.Authenticator
	sessions auth.SessionValidator
	passkeys auth.PasskeyService
	keys     auth.KeyProvider
}

// buildAuth constructs the backend auth.mode selects. cleanup closes what
// local mode opened (always safe to call).
func buildAuth(cfg config.Config, registry *users.Registry, logger *slog.Logger) (backend authBackend, cleanup func(), err error) {
	if cfg.Auth.Mode == config.AuthModeRemote {
		backend, err := buildRemoteAuth(cfg.Auth, os.Getenv, logger)
		return backend, func() {}, err
	}
	return buildLocalAuth(cfg, registry, logger)
}

// buildRemoteAuth builds the miranda-auth client. One *authclient.Client
// is all four interfaces, so the Authenticator and the SessionValidator
// share one introspection cache and Logout evicts from it (B-19).
func buildRemoteAuth(cfg config.AuthConfig, getenv func(string) string, logger *slog.Logger) (authBackend, error) {
	token := getenv(cfg.TokenEnv)
	if token == "" {
		return authBackend{}, fmt.Errorf("main: auth.mode remote: environment variable %s (auth.token_env) is empty", cfg.TokenEnv)
	}
	caPEM, err := os.ReadFile(cfg.CACert)
	if err != nil {
		return authBackend{}, fmt.Errorf("main: auth.ca_cert: %w", err)
	}
	client, err := authclient.New(authclient.Options{
		URL: cfg.URL, Token: token, CACertPEM: caPEM, CertSHA256: cfg.CertSHA256, Logger: logger,
	})
	if err != nil {
		return authBackend{}, fmt.Errorf("main: auth.mode remote: %w", err)
	}
	logger.Info("auth: using miranda-auth", "url", cfg.URL, "cert_pinned", cfg.CertSHA256 != "")
	return authBackend{authn: client, sessions: client, passkeys: client, keys: client}, nil
}

// buildLocalAuth is the in-process implementation: exactly Miranda's
// behaviour before miranda-auth (internal/authlocal).
func buildLocalAuth(cfg config.Config, registry *users.Registry, logger *slog.Logger) (backend authBackend, cleanup func(), err error) {
	var closers []func()
	cleanup = func() {
		for _, c := range slices.Backward(closers) {
			c()
		}
	}
	defer func() {
		if err != nil {
			cleanup()
		}
	}()

	// webauthnSvc stays a true nil interface (not a nil *webauthn.Service)
	// when disabled, so authlocal's "WebAuthn != nil" check (which drives
	// auth.Info.WebAuthnEnabled, and with it whether webui's passkey routes
	// answer or 404) actually works — assigning a nil *webauthn.Service to
	// an interface variable would produce a non-nil interface wrapping a nil
	// pointer, the classic Go footgun.
	var webauthnSvc authlocal.WebAuthn
	if cfg.WebAuthn.Enabled {
		if cfg.WebAuthn.RPID == "" || len(cfg.WebAuthn.RPOrigins) == 0 {
			return authBackend{}, cleanup, fmt.Errorf("main: webauthn.enabled is true but rp_id/rp_origins are not configured")
		}
		webauthnStore, err := webauthn.Open(cfg.Storage.WebAuthnSQLitePath)
		if err != nil {
			return authBackend{}, cleanup, err
		}
		closers = append(closers, func() { _ = webauthnStore.Close() })

		svc, err := webauthn.NewService(
			cfg.WebAuthn.RPID, cfg.WebAuthn.RPDisplayName, cfg.WebAuthn.RPOrigins,
			webauthnStore, webauthn.NewCeremonyStore(webauthnCeremonyTTL), registry,
		)
		if err != nil {
			return authBackend{}, cleanup, fmt.Errorf("main: configure webauthn: %w", err)
		}
		webauthnSvc = svc
	}

	// The keyring is always on (no config toggle — see internal/keyring) so
	// that a user's data-encryption key is available from their very first
	// login, regardless of when this feature shipped relative to their
	// account's creation.
	keyringStore, err := keyring.Open(cfg.Storage.KeyringSQLitePath)
	if err != nil {
		return authBackend{}, cleanup, fmt.Errorf("main: configure keyring: %w", err)
	}
	closers = append(closers, func() { _ = keyringStore.Close() })
	keyringService := keyring.NewService(keyringStore, keyring.NewCache())

	deps := authlocal.Deps{
		Users:     registry,
		Passwords: authlocal.NewPasswords(cfg.Users),
		Sessions:  session.NewStore(sessionTTL),
		Keyring:   keyringService,
		WebAuthn:  webauthnSvc,
		Logger:    logger,
	}
	return authBackend{
		authn:    authlocal.NewAuthenticator(deps),
		sessions: authlocal.NewSessionValidator(deps.Sessions, deps.Users, deps.Keyring),
		passkeys: authlocal.NewPasskeys(deps),
		keys:     authlocal.NewKeyProvider(keyringService),
	}, cleanup, nil
}

// checkAuthUsers logs a Warn for every users.yaml user the auth backend
// doesn't know: they can't log in (extraction plan §3). Never fatal, and a
// failed call is a Warn too, so Miranda starts while miranda-auth is down.
func checkAuthUsers(ctx context.Context, authn auth.Authenticator, configured []config.UserConfig, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, usersCheckTimeout)
	defer cancel()
	known, err := authn.Users(ctx)
	if err != nil {
		logger.Warn("auth: could not list the auth service's users; skipping the users check", "error", err)
		return
	}
	names := make(map[string]bool, len(known))
	for _, u := range known {
		names[u.Username] = true
	}
	for _, u := range configured {
		if !names[u.Username] {
			logger.Warn("auth: user in users.yaml is unknown to the auth service and can't log in", "username", u.Username)
		}
	}
}

// warnUnusedPasswordHashes logs, in remote mode, the users.yaml users that
// still carry a password_hash: miranda-auth checks passwords now, so the
// hash is ignored (and goes stale once a password changes there).
func warnUnusedPasswordHashes(cfg config.Config, logger *slog.Logger) {
	if cfg.Auth.Mode != config.AuthModeRemote {
		return
	}
	var stale []string
	for _, u := range cfg.Users {
		if u.PasswordHash != "" {
			stale = append(stale, u.Username)
		}
	}
	if len(stale) > 0 {
		logger.Warn("auth: users.yaml password_hash is ignored in auth.mode remote; remove it", "usernames", stale)
	}
}

// warnMissingAuthDatabases logs, in remote mode, each of
// storage.keyring_sqlite_path and storage.webauthn_sqlite_path that is set
// but names no file or one Miranda cannot stat. In remote mode they point
// at miranda-auth's databases only so that Miranda's backup snapshots them
// (decision D8), and the backup skips a source it cannot stat without a
// word: a typo in the path, or a data directory Miranda's user may not
// read, would quietly stop backing up the keyring. Never fatal.
func warnMissingAuthDatabases(cfg config.Config, logger *slog.Logger) {
	if cfg.Auth.Mode != config.AuthModeRemote {
		return
	}
	for _, db := range []struct{ setting, path string }{
		{"storage.keyring_sqlite_path", cfg.Storage.KeyringSQLitePath},
		{"storage.webauthn_sqlite_path", cfg.Storage.WebAuthnSQLitePath},
	} {
		if db.path == "" {
			continue
		}
		_, err := os.Stat(db.path)
		switch {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist):
			logger.Warn("auth: the database file this setting names does not exist, so the backup skips it; point it at miranda-auth's file",
				"setting", db.setting, "path", db.path)
		default:
			logger.Warn("auth: the database file this setting names cannot be read, so the backup skips it; let Miranda's user read miranda-auth's file",
				"setting", db.setting, "path", db.path, "error", err)
		}
	}
}
```

~~~diff
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -28,7 +28,6 @@ import (
 	"github.com/archer-developer/miranda-llm/router"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
 	"github.com/archer-developer/miranda/internal/attachments"
-	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/backup"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/envfile"
@@ -36,31 +35,22 @@ import (
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/httpapi"
 	"github.com/archer-developer/miranda/internal/hub"
-	"github.com/archer-developer/miranda/internal/keyring"
 	"github.com/archer-developer/miranda/internal/mcp"
 	"github.com/archer-developer/miranda/internal/memory"
 	"github.com/archer-developer/miranda/internal/notify"
 	"github.com/archer-developer/miranda/internal/oauth2"
 	"github.com/archer-developer/miranda/internal/redact"
 	"github.com/archer-developer/miranda/internal/schedule"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/tavily"
 	"github.com/archer-developer/miranda/internal/telegram"
 	"github.com/archer-developer/miranda/internal/tlscert"
 	"github.com/archer-developer/miranda/internal/tools"
 	"github.com/archer-developer/miranda/internal/users"
-	"github.com/archer-developer/miranda/internal/webauthn"
 	"github.com/archer-developer/miranda/internal/webui"
 )
 
 const shutdownTimeout = 10 * time.Second
 
-// sessionTTL is how long a web UI login stays valid. Long-lived on purpose:
-// this is a home dashboard on a trusted LAN, not a public multi-tenant
-// service, and re-entering a password on every visit isn't worth the
-// marginal security gain here.
-const sessionTTL = 30 * 24 * time.Hour
-
 // idleSweepInterval is how often the background memory sweeper checks for
 // conversations that have gone idle. It's independent of
 // config.MemoryConfig.SessionIdleTimeoutMinutes (that's the idle threshold
@@ -288,7 +278,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	// message that would have been masked. A nil redactor (redaction turned
 	// off) is a working pass-through, so every SetRedactor call below is
 	// unconditional. Note this is the *opposite* of the webauthnSvc case
-	// further down: there a nil pointer in an interface is a footgun, here it
+	// in auth_wiring.go's buildLocalAuth: there a nil pointer in an interface is a footgun, here it
 	// is the intended design — (*redact.Redactor).Redact has a nil-receiver
 	// path, so the non-nil interface wrapping a nil pointer behaves exactly
 	// as a disabled redactor should.
@@ -363,65 +353,20 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	if usersRegistry.Empty() {
 		logger.Warn("no users configured — the web UI is unreachable until config.yaml lists at least one account under `users:`")
 	}
-	sessions := session.NewStore(sessionTTL)
-
-	// webauthnSvc stays a true nil interface (not a nil *webauthn.Service)
-	// when disabled, so authlocal's "WebAuthn != nil" check (which drives
-	// auth.Info.WebAuthnEnabled, and with it whether webui's passkey routes
-	// answer or 404) actually works — assigning a nil *webauthn.Service to
-	// an interface variable would produce a non-nil interface wrapping a nil
-	// pointer, the classic Go footgun.
-	var webauthnSvc authlocal.WebAuthn
-	if cfg.WebAuthn.Enabled {
-		if cfg.WebAuthn.RPID == "" || len(cfg.WebAuthn.RPOrigins) == 0 {
-			return fmt.Errorf("main: webauthn.enabled is true but rp_id/rp_origins are not configured")
-		}
-		webauthnStore, err := webauthn.Open(cfg.Storage.WebAuthnSQLitePath)
-		if err != nil {
-			return err
-		}
-		defer func() { _ = webauthnStore.Close() }()
+	warnUnusedPasswordHashes(cfg, logger)
+	warnMissingAuthDatabases(cfg, logger)
 
-		svc, err := webauthn.NewService(
-			cfg.WebAuthn.RPID, cfg.WebAuthn.RPDisplayName, cfg.WebAuthn.RPOrigins,
-			webauthnStore, webauthn.NewCeremonyStore(webauthnCeremonyTTL), usersRegistry,
-		)
-		if err != nil {
-			return fmt.Errorf("main: configure webauthn: %w", err)
-		}
-		webauthnSvc = svc
-	}
-
-	// The keyring is always on (no config toggle — see internal/keyring) so
-	// that a user's data-encryption key is available from their very first
-	// login, regardless of when this feature shipped relative to their
-	// account's creation.
-	keyringStore, err := keyring.Open(cfg.Storage.KeyringSQLitePath)
+	// auth.mode picks who verifies logins, validates sessions, manages
+	// passkeys and releases keys: in-process (local) or miranda-auth
+	// (remote, one authclient.Client for all four interfaces, so the
+	// Authenticator and SessionValidator share one introspection cache and
+	// Logout evicts from it — see internal/auth's package doc).
+	authStack, closeAuth, err := buildAuth(cfg, usersRegistry, logger)
 	if err != nil {
-		return fmt.Errorf("main: configure keyring: %w", err)
-	}
-	defer func() { _ = keyringStore.Close() }()
-	keyringService := keyring.NewService(keyringStore, keyring.NewCache())
-
-	// The local implementations of internal/auth's interfaces: exactly
-	// today's in-process behaviour (Plan C adds a miranda-auth client).
-	//
-	// Plan C requirement: the remote Authenticator and SessionValidator
-	// must be built from one client sharing one introspection cache, and
-	// Logout must evict the token from it; otherwise a logged-out cookie
-	// keeps validating from a stale cache entry (see internal/auth's
-	// package doc).
-	authDeps := authlocal.Deps{
-		Users:     usersRegistry,
-		Passwords: authlocal.NewPasswords(cfg.Users),
-		Sessions:  sessions,
-		Keyring:   keyringService,
-		WebAuthn:  webauthnSvc,
-		Logger:    logger,
-	}
-	authenticator := authlocal.NewAuthenticator(authDeps)
-	sessionValidator := authlocal.NewSessionValidator(authDeps.Sessions, authDeps.Users, authDeps.Keyring)
-	passkeys := authlocal.NewPasskeys(authDeps)
+		return err
+	}
+	defer closeAuth()
+	checkAuthUsers(ctx, authStack.authn, cfg.Users, logger)
 
 	tgClient, tgChats, tgSecret, err := setupTelegram(cfg.Telegram, cfg.Storage, logger)
 	if err != nil {
@@ -441,8 +386,8 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 		return err
 	}
 	// notifyForWebUI stays a true nil interface (not a nil *notify.Service)
-	// when disabled — same footgun webauthnSvc's own doc comment above
-	// explains: assigning a nil *notify.Service to a webui.Notify variable
+	// when disabled — same footgun webauthnSvc's doc comment in
+	// auth_wiring.go explains: assigning a nil *notify.Service to a webui.Notify variable
 	// directly would produce a non-nil interface wrapping a nil pointer,
 	// and webui.New's "notifySvc != nil" check to skip registering
 	// /api/notifications and /api/push/* would then never see it as nil.
@@ -482,7 +427,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	if speakerResolver != nil {
 		orchestrator.SetSpeakerHA(speakerResolver)
 	}
-	orchestrator.SetKeyProvider(authlocal.NewKeyProvider(keyringService))
+	orchestrator.SetKeyProvider(authStack.keys)
 	if lazy := cfg.LazyMCPServers(); len(lazy) > 0 {
 		orchestrator.SetLazyMCPServers(lazy)
 	}
@@ -560,7 +505,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 
 	var webHandler http.Handler
 	if cfg.WebUI.Enabled {
-		wh, err := webui.New(historyStore, memoryStore, orchestrator, notifyForWebUI, authenticator, sessionValidator, passkeys, usersRegistry, cfg.WebUI.DefaultLanguage, cfg.Storage.AvatarsDir, logger)
+		wh, err := webui.New(historyStore, memoryStore, orchestrator, notifyForWebUI, authStack.authn, authStack.sessions, authStack.passkeys, usersRegistry, cfg.WebUI.DefaultLanguage, cfg.Storage.AvatarsDir, logger)
 		if err != nil {
 			return err
 		}
@@ -581,7 +526,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 			"env", cfg.Server.AuthTokenEnv, "http_addr", cfg.Server.HTTPAddr, "tls_enabled", cfg.Server.TLS.Enabled, "tls_addr", cfg.Server.TLS.Addr)
 	}
 
-	server := httpapi.NewServer(orchestrator, eventHub, authToken, webHandler, logger, usersRegistry, sessionValidator)
+	server := httpapi.NewServer(orchestrator, eventHub, authToken, webHandler, logger, usersRegistry, authStack.sessions)
 	// handleInput logs the raw request body before auth and parsing, which
 	// makes it the earliest sink for user text anywhere in the process —
 	// earlier than the stores, and it reaches the systemd journal, which our
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./cmd/miranda/ -race && go build ./...`
Expected: `ok`; the build succeeds.

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add cmd/miranda/auth_wiring.go cmd/miranda/auth_wiring_test.go cmd/miranda/main.go
git commit -m "Wire auth.mode remote and warn about users miranda-auth lacks" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 9: Relay tests — every §5.2 row, end to end

**Files:**
- Create: `internal/webui/relay_test.go`
- Modify: `internal/webui/auth.go` (login length caps)

**Dependencies:** Tasks 4, 7

The web UI over `authclient` over `authtest`: for each row of the §5.2 table, the browser's request goes in, the test checks the exact JSON miranda-auth received (`JSONEq` on the recorded body: a sibling field left inside the credential fails here; the fake's strict decoding catches only top-level fields, since the credential is a raw JSON value in it and in miranda-auth) and what the browser got back. Also the session check (dead cookie 401, outage 502 that keeps the cookie, cached cookie still 204, and the exact introspect body) and logout (B-19 through the web UI). Credential ids are the bytes `fb ff` (`-_8`; standard base64 would be `+/8=`), so a relay that encodes them with the wrong alphabet fails the `JSONEq`.

**Login length caps (final review of Part 1):** miranda-auth refuses a body over 64 KB with `400 BAD_REQUEST`, which Miranda maps to "unavailable" (a misconfiguration code), and an oversized login should be neither an outage nor a failure counted against anyone's rate limit. `handleLoginSubmit` now reads the form through `http.MaxBytesReader` (16 KB, `maxLoginFormBytes`) and refuses a username over 256 bytes or a password over 4096 bytes (`maxLoginUsernameBytes`, `maxLoginPasswordBytes`): each is `303 /login?error=1`, the wrong-password answer, decided in Miranda without a request to miranda-auth. A login at the limits is still sent. Its doc comment also says that `ErrInternal` from the backend is "unavailable" too.

Executed as `fe1f47b`, the review follow-up `df27f4d` (the `fb ff` ids, the introspect body) and the relay half of the final follow-up `b468ab2` (the caps and `TestRelay_PasswordLogin_OversizedNeverReachesTheService`), folded in here. The relay rows pass on the first run (they test Tasks 4 and 7); the caps test fails until Step 3.

- [ ] **Step 1: Write the tests**

`internal/webui/relay_test.go`:

```go
package webui

// Plan C: every row of the extraction plan's §5.2 relay table, end to end:
// the browser's request into the web UI, the body miranda-auth receives
// (authtest decodes strictly, as miranda-auth does) and what the browser
// gets back.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

type relayStack struct {
	h    *Handler
	auth *authtest.Server
}

// newRelayStack is the web UI over authclient over the fake service, with
// one user, alex/"pw", known to both.
func newRelayStack(t *testing.T) *relayStack {
	t.Helper()
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	c, err := authclient.New(authclient.Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, c, c, c, registry, "ru", "", testLogger())
	require.NoError(t, err)
	return &relayStack{h: h, auth: s}
}

func (r *relayStack) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

// session logs alex in through the service and returns the token.
func (r *relayStack) session(t *testing.T) string {
	t.Helper()
	token, err := r.auth.Create("alex")
	require.NoError(t, err)
	return token
}

// call sends body with the session cookie token (none when empty).
func (r *relayStack) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	return r.serve(req)
}

// lastBody is the body miranda-auth received last on path.
func (r *relayStack) lastBody(t *testing.T, path string) string {
	t.Helper()
	bodies := r.auth.Requests(http.MethodPost, path)
	require.NotEmpty(t, bodies, path)
	return string(bodies[len(bodies)-1])
}

func TestRelay_PasswordLogin(t *testing.T) {
	r := newRelayStack(t)

	rec := postLoginForm(r.h, "alex", "pw")
	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
	require.JSONEq(t, `{"username":"alex","password":"pw"}`, r.lastBody(t, "/v1/login/password"))
	cookie := setCookie(rec, auth.CookieName)
	require.Regexp(t, `^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`, cookie)

	rec = postLoginForm(r.h, "alex", "wrong")
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"), "INVALID_CREDENTIALS")

	r.auth.Respond(http.MethodPost, "/v1/login/password", authtest.Response{
		Status: 429, Body: `{"error":{"code":"RATE_LIMITED","message":"m"}}`, Header: map[string]string{"Retry-After": "840"},
	})
	rec = postLoginForm(r.h, "alex", "wrong")
	require.Equal(t, "/login?error=rate_limited&retry=14", rec.Header().Get("Location"))
}

// An oversized username, password or form is a wrong-password answer
// decided in Miranda: miranda-auth would refuse the body (400 BAD_REQUEST
// over its 64 KB limit, which reads as misconfiguration, i.e. an outage),
// and no failure must count against the user's rate limit. A login just
// under the limits still reaches the service.
func TestRelay_PasswordLogin_OversizedNeverReachesTheService(t *testing.T) {
	r := newRelayStack(t)
	cases := map[string]url.Values{
		"username over 256 bytes":  {"username": {strings.Repeat("a", maxLoginUsernameBytes+1)}, "password": {"pw"}},
		"password over 4096 bytes": {"username": {"alex"}, "password": {strings.Repeat("p", maxLoginPasswordBytes+1)}},
		// Both fields within their caps; the body is not.
		"form over 16 KB": {"username": {"alex"}, "password": {"pw"}, "padding": {strings.Repeat("x", maxLoginFormBytes)}},
	}
	for name, form := range cases {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := r.serve(req)
		require.Equal(t, http.StatusSeeOther, rec.Code, name)
		require.Equal(t, "/login?error=1", rec.Header().Get("Location"), name)
	}
	require.Zero(t, r.auth.Calls(http.MethodPost, "/v1/login/password"), "no oversized login reaches miranda-auth")

	rec := postLoginForm(r.h, strings.Repeat("a", maxLoginUsernameBytes), strings.Repeat("p", maxLoginPasswordBytes))
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"), "an unknown user, answered by the service")
	require.Equal(t, 1, r.auth.Calls(http.MethodPost, "/v1/login/password"), "at the limits the login is sent")
	rec = postLoginForm(r.h, "alex", "pw")
	require.Equal(t, "/", rec.Header().Get("Location"), "a normal login is unaffected")
}

func TestRelay_PasskeyLogin(t *testing.T) {
	r := newRelayStack(t)
	r.auth.SetPasskeyUser("alex")

	begin := r.call(http.MethodPost, "/api/webauthn/login/begin", "", "")
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"ceremonyId":"ceremony-1","publicKey":{"challenge":"Y2hhbGxlbmdl"}}`, begin.Body.String())

	finish := r.call(http.MethodPost, "/api/webauthn/login/finish", "",
		`{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"},"ceremonyId":"ceremony-1"}`)
	require.Equal(t, http.StatusOK, finish.Code)
	require.JSONEq(t, `{"redirect":"/"}`, finish.Body.String())
	require.NotEmpty(t, setCookie(finish, auth.CookieName))
	require.JSONEq(t, `{"challenge_id":"ceremony-1","credential":{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"}}}`,
		r.lastBody(t, "/v1/webauthn/login/finish"))

	for code, status := range map[string]int{"ORIGIN_NOT_ALLOWED": 403, "INVALID_CEREMONY": 401, "INVALID_ASSERTION": 401, "BAD_CREDENTIAL": 400} {
		r.auth.Respond(http.MethodPost, "/v1/webauthn/login/finish", authtest.Response{Status: 400, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		rec := r.call(http.MethodPost, "/api/webauthn/login/finish", "", `{"id":"cred","ceremonyId":"ceremony-1"}`)
		require.Equal(t, status, rec.Code, code)
		require.Empty(t, setCookie(rec, auth.CookieName), code)
	}
}

func TestRelay_Registration(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	begin := r.call(http.MethodPost, "/api/webauthn/register/begin", token, "")
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"publicKey":{"challenge":"cmVn"}}`, begin.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/webauthn/register/begin"))

	finish := r.call(http.MethodPost, "/api/webauthn/register/finish", token,
		`{"id":"cred","response":{"attestationObject":"o"},"nickname":"iPhone"}`)
	require.Equal(t, http.StatusOK, finish.Code)
	require.JSONEq(t, `{"id":"Y3JlZC0x","nickname":"iPhone","transports":"internal","created_at":"2026-12-11T10:00:00Z"}`, finish.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred","response":{"attestationObject":"o"}},"nickname":"iPhone"}`,
		r.lastBody(t, "/v1/webauthn/register/finish"))
}

func TestRelay_Probe(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	begin := r.call(http.MethodPost, "/api/webauthn/register/probe-begin", token, `{"credentialId":"-_8"}`)
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"publicKey":{"challenge":"cHJvYmU"}}`, begin.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, r.lastBody(t, "/v1/webauthn/register/probe-begin"))

	finish := r.call(http.MethodPost, "/api/webauthn/register/probe-finish", token, `{"id":"cred","credentialId":"-_8"}`)
	require.Equal(t, http.StatusNoContent, finish.Code)
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred"}}`, r.lastBody(t, "/v1/webauthn/register/probe-finish"))

	for code, status := range map[string]int{"NO_PRF": 422, "SLOT_FAILED": 409, "PROBE_FAILED": 400} {
		r.auth.Respond(http.MethodPost, "/v1/webauthn/register/probe-finish", authtest.Response{Status: 400, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		require.Equal(t, status, r.call(http.MethodPost, "/api/webauthn/register/probe-finish", token, `{"id":"cred","credentialId":"-_8"}`).Code, code)
	}
	r.auth.Respond(http.MethodPost, "/v1/webauthn/register/probe-begin", authtest.Response{Status: 404, Body: `{"error":{"code":"UNKNOWN_CREDENTIAL","message":"m"}}`})
	require.Equal(t, http.StatusNotFound, r.call(http.MethodPost, "/api/webauthn/register/probe-begin", token, `{"credentialId":"-_8"}`).Code)
}

func TestRelay_ListAndDelete(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	list := r.call(http.MethodGet, "/api/webauthn/credentials", token, "")
	require.Equal(t, http.StatusOK, list.Code)
	require.Equal(t, "null\n", list.Body.String(), "none is null, as before")
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/webauthn/credentials/list"))

	r.auth.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 200,
		Body: `{"credentials":[{"id":"AQID","nickname":"iPhone","transports":"internal","created_at":"c"}]}`})
	list = r.call(http.MethodGet, "/api/webauthn/credentials", token, "")
	require.JSONEq(t, `[{"id":"AQID","nickname":"iPhone","transports":"internal","created_at":"c"}]`, list.Body.String(), "a bare array")

	del := r.call(http.MethodDelete, "/api/webauthn/credentials/-_8", token, "")
	require.Equal(t, http.StatusNoContent, del.Code)
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, r.lastBody(t, "/v1/webauthn/credentials/delete"))

	r.auth.Respond(http.MethodPost, "/v1/webauthn/credentials/delete", authtest.Response{Status: 409, Body: `{"error":{"code":"LAST_KEY_SLOT","message":"m"}}`})
	del = r.call(http.MethodDelete, "/api/webauthn/credentials/-_8", token, "")
	require.Equal(t, http.StatusConflict, del.Code)
}

// A cookie miranda-auth doesn't know is a logout; an outage is a 502 that
// keeps the cookie (B-10 over the real client).
func TestRelay_SessionCheck(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	require.Equal(t, http.StatusNoContent, r.call(http.MethodGet, "/api/session", token, "").Code)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/sessions/introspect"))
	require.Equal(t, http.StatusUnauthorized, r.call(http.MethodGet, "/api/session", "unknown", "").Code)

	r.auth.SetDown(true)
	other := "not-cached-yet"
	rec := r.call(http.MethodGet, "/api/session", other, "")
	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, http.StatusNoContent, r.call(http.MethodGet, "/api/session", token, "").Code, "cached within 60 s")
}

// Logout ends the session in miranda-auth and the cookie stops working at
// once (B-19 through the web UI).
func TestRelay_Logout(t *testing.T) {
	r := newRelayStack(t)
	token := sessionToken(t, postLoginForm(r.h, "alex", "pw"))
	require.True(t, r.auth.KeyUnlocked("alex"))

	rec := r.call(http.MethodPost, "/logout", token, "")
	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/logout"))
	require.False(t, r.auth.KeyUnlocked("alex"))
	require.Equal(t, http.StatusUnauthorized, r.call(http.MethodGet, "/api/session", token, "").Code)
}
```

- [ ] **Step 2: Run them and watch the caps test fail**

Run: `go test ./internal/webui/ -run Relay`
Expected: the build fails: `undefined: maxLoginUsernameBytes`, `undefined: maxLoginPasswordBytes`, `undefined: maxLoginFormBytes`. (With the three constants added and nothing else, `TestRelay_PasswordLogin_OversizedNeverReachesTheService` fails: the oversized logins reach `POST /v1/login/password`.)

- [ ] **Step 3: Cap the login form**

~~~diff
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -207,20 +207,40 @@ func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
 	_ = h.loginTmpl.Execute(w, data)
 }
 
+// Caps on the password form, checked before the auth backend is called:
+// generous for any real username or password, and well under miranda-auth's
+// 64 KB body limit, so an oversized submit is a wrong-password answer
+// decided here instead of a 400 that reads as an outage, and it counts no
+// failure against anyone's rate limit.
+const (
+	maxLoginFormBytes     = 16 << 10
+	maxLoginUsernameBytes = 256
+	maxLoginPasswordBytes = 4096
+)
+
 // handleLoginSubmit logs in with the password form. The Authenticator
 // verifies the password, unlocks the user's key best-effort (a keyring
 // failure never fails a login) and creates the session. A failure redirects
 // back to the login page: only ErrInvalidCredentials (and an unparseable
-// form) with ?error=1, the wrong-password message; a RATE_LIMITED refusal
-// with ?error=rate_limited&retry=N (minutes); every other failure with
-// ?error=unavailable ("auth service unavailable").
+// or oversized form, which never reaches the backend) with ?error=1, the
+// wrong-password message; a RATE_LIMITED refusal with
+// ?error=rate_limited&retry=N (minutes); every other failure with
+// ?error=unavailable ("auth service unavailable"), ErrInternal from the
+// backend included (the local implementation returns it only if
+// crypto/rand fails, which in practice it doesn't).
 func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
+	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormBytes)
 	if err := r.ParseForm(); err != nil {
 		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
 		return
 	}
+	username, password := r.FormValue("username"), r.FormValue("password")
+	if len(username) > maxLoginUsernameBytes || len(password) > maxLoginPasswordBytes {
+		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
+		return
+	}
 
-	sess, err := h.authn.LoginPassword(r.Context(), r.FormValue("username"), r.FormValue("password"))
+	sess, err := h.authn.LoginPassword(r.Context(), username, password)
 	limited, isLimited := errors.AsType[*auth.RateLimitedError](err)
 	switch {
 	case err == nil:
~~~

- [ ] **Step 4: Run them, then prove they can fail**

Run: `go test ./internal/webui/ -run Relay -race`
Expected: `ok`.

Mutations, each alone, restoring the file afterwards (`git checkout internal/authclient/ internal/webui/`):
1. In `internal/authclient/passkeys.go` replace `cred, err := withoutField(credential, "nickname")` with `cred, err := credential, error(nil)`. Run: `go test ./internal/webui/ -run Relay_Registration`
   Expected: `--- FAIL: TestRelay_Registration`: the `JSONEq` on the body miranda-auth received fails, the actual `credential` still holds `"nickname":"iPhone"`. (authtest accepts that body, as miranda-auth would: unknown fields inside the credential are ignored.)
2. In `passkeys.go` `DeleteCredential` use `base64.StdEncoding`. Run: `go test ./internal/webui/ -run Relay`
   Expected: `--- FAIL: TestRelay_ListAndDelete` (`"credential_id":"+/8="`).
3. The same in `BeginProbe`. Run: `go test ./internal/webui/ -run Relay`
   Expected: `--- FAIL: TestRelay_Probe`.
4. In `handleLoginSubmit` replace the length condition with `false`. Run: `go test ./internal/webui/ -run Relay_PasswordLogin`
   Expected: `--- FAIL: TestRelay_PasswordLogin_OversizedNeverReachesTheService` (`no oversized login reaches miranda-auth`: 2 calls).
5. Delete the `http.MaxBytesReader` line. Run: `go test ./internal/webui/ -run Relay_PasswordLogin`
   Expected: `--- FAIL: TestRelay_PasswordLogin_OversizedNeverReachesTheService` (`form over 16 KB`: the login went through, `Location: /`).

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/webui/relay_test.go internal/webui/auth.go
git commit -m "Test every relay row against the fake miranda-auth" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 10: Integration tests against the real miranda-auth

**Files:**
- Create: `internal/authclient/authtest/binary.go`, `internal/authclient/authtest/binary_test.go`, `test/integration/miranda_auth_test.go`
- Modify: `Makefile`

**Dependencies:** Tasks 8, 9

`authtest.StartBinary` runs the real service: the binary named by `MIRANDA_AUTH_BIN`, on a free loopback port, in a fresh temp directory with a generated config (TLS on, `keys.lock_on_expiry: false`, bcrypt hashes at `MinCost`, the `miranda` client with `key_release`), waiting for its self-signed certificate and `/healthz`; it is stopped (`SIGTERM`) when the test ends, and its output is printed if the test failed. Without `MIRANDA_AUTH_BIN` the test is skipped, so `make test` needs no sibling repository; `make test-integration` builds the binary from `MIRANDA_AUTH_SRC` (default `../miranda-auth`) into a temp directory and runs the **whole** suite with it. Miranda's `go.mod` does not depend on miranda-auth: its packages are `internal/`, and a process boundary is the real deployment anyway. The generated config mirrors production's rate limits (`max_failures` 5, `per_client_global_max: 10`, owner decision 8).

**A port taken in between (review finding):** the port comes from binding `127.0.0.1:0` and closing the listener, and `go test ./...` runs packages in parallel, so another package's miranda-auth can take it first. When miranda-auth exits at start-up with `address already in use`, `StartBinary` starts it again on a new port, up to three times (`binary_test.go` hands it a taken port first). Readiness is checked over TLS trusting only this process's own certificate, so another process on the port never passes for it.

**Which miranda-auth was tested:** `make test-integration` prints `test-integration: miranda-auth from <path> at <git describe>` before building: the real-service tests run against whatever commit is checked out in the sibling repository, and that line records it.

**`make check` runs it** (owner decision 2): the `check` target becomes `fmt lint vulncheck test-integration` (`test-integration` already runs the whole `make test` suite, so `test` is dropped from the list rather than run twice). Without the sibling repository `test-integration`, and so `make check`, **fails** with a message that names `MIRANDA_AUTH_SRC` and points to `make test`: chosen over skipping, because after Part 2 the web UI characterization tests run only there, and a `make check` that quietly skipped them would pass without them. `make test` is unchanged and needs no sibling.

`test/integration/miranda_auth_test.go` wires Miranda exactly as `auth.mode remote` does (web UI, httpapi, agent loop with the diary MCP server whitelisted for key injection, all on one `authclient.Client`) and covers the spec's list: password login and logout with the key unlocking and locking (`KEY_LOCKED` before any login), wrong password and the rate limit, `Users`/`Info`, passkey registration + PRF probe + list + PRF login + delete through every relay, `ORIGIN_NOT_ALLOWED` from an origin outside the client's `allowed_origins`, the `/ws/logs` WebSocket auth (accepted, then 401 after logout), and the outage: miranda-auth stopped, a cookie checked in the last 60 s still works, any other is 502 and keeps the cookie, the login page is 502 with the banner, a password login says `?error=unavailable`, `KeyProvider.Get` is `ErrUnavailable`, and an encrypted tool call through `/api/v1/input` fails with "error: сервис авторизации недоступен" and is never dispatched. Beyond the spec's list:
- **Key lookup escaping** (`TestMirandaAuth_KeyLookupEscapesTheUsername`, from the Task 4 review): `Get("a/b c?d")` reaches the real service as one path segment and is `ErrKeyLocked` (`409 KEY_LOCKED`); unescaped, the real service answers `404 NOT_FOUND`, which the client maps to `ErrUnavailable`. `Get("")` is `ErrKeyLocked` with the service stopped (no request).
- **Base64url credential ids** against the real service: the virtual authenticator's credential id starts with `fb ff`, so a standard-base64 `credential_id` in probe-begin or delete gets `400 BAD_REQUEST` (`invalid credential_id`) from miranda-auth, a `502` in Miranda.
- **The certificate pin** (`TestMirandaAuth_CertificatePin`, final review): `cert_sha256` set to the real certificate's fingerprint works; a wrong one fails the TLS handshake (`ErrUnavailable`, not `ErrInvalidCredentials`) and no request reaches miranda-auth's log.
- **No secrets in either log:** Miranda's own log (the web UI, httpapi and the client log into a buffer, `lockedBuffer`) and miranda-auth's are searched for the password, the session tokens and the client token (`requireNoSecrets`); the password-login test first makes Miranda log a failed session check and a failed login with miranda-auth stopped, so there are lines to search.
- **What the browser sees:** the rate-limited login page renders "Too many failed sign-in attempts. Try again in 15 min."; the `403` from another origin carries miranda-auth's message (`login failed: this passkey ceremony ran on an origin this client may not use`); the outage login page has the "unavailable" text, the form, and no passkey button.

Executed as `41cd795`, the review follow-up `2914259` (quoted `MIRANDA_AUTH_SRC` in the recipe, `healthy` closes its idle connections, the client token checked in miranda-auth's log, the page and body assertions) and the integration half of the final follow-up `b468ab2` (Miranda's log searched too, `TestMirandaAuth_CertificatePin`), folded in here. Accepted, not changed: a `go test` timeout panic can leave a miranda-auth child running (no process group or parent-death signal).

The stubbed outage (no binary needed) is already covered: `authtest.SetDown` in `TestValidate_OutageIsUnavailableButTheCacheStillAnswers`, `TestGet_OutageAndGarbageAreUnavailable`, `TestRelay_SessionCheck`, `TestCheckAuthUsers_OutageIsAWarnNotFatal`.

- [ ] **Step 1: Write the helper and the tests**

`internal/authclient/authtest/binary.go`:

```go
package authtest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// BinaryEnv names the environment variable holding the path of a
// miranda-auth binary built from the sibling repository (`make
// test-integration` builds one). Tests that need the real service skip
// when it is unset.
const BinaryEnv = "MIRANDA_AUTH_BIN"

// BinaryUser is one configured miranda-auth user.
type BinaryUser struct {
	Username string
	FullName string
	Password string
}

// BinaryConfig is the part of miranda-auth's config a test chooses. The
// rest is production's: TLS on, keys.lock_on_expiry false, a 1 h session.
type BinaryConfig struct {
	Users []BinaryUser
	// RPID and RPOrigins configure passkeys (webauthn.enabled when RPID
	// is set). AllowedOrigins is the miranda client's allowed_origins
	// (default: RPOrigins).
	RPID           string
	RPOrigins      []string
	AllowedOrigins []string
	// MaxFailures is login_rate_limit.max_failures (default 5).
	MaxFailures int
}

// Binary is a running miranda-auth process with the "miranda" client
// (key_release) configured.
type Binary struct {
	// URL is the https base URL; CertPEM its self-signed certificate;
	// Token the miranda client's token.
	URL     string
	CertPEM []byte
	Token   string

	cmd     *exec.Cmd
	logPath string
	exited  chan struct{}
}

// StartBinary starts miranda-auth from $MIRANDA_AUTH_BIN on a free
// loopback port with a fresh data directory, and stops it when the test
// ends. It skips the test when MIRANDA_AUTH_BIN is unset.
//
// The port is picked by binding :0 and closing the listener, so another
// process (go test runs packages in parallel) can take it before
// miranda-auth binds it. When miranda-auth exits at start-up with
// "address already in use", StartBinary tries again on a new port, up to
// startAttempts times.
func StartBinary(t testing.TB, cfg BinaryConfig) *Binary {
	t.Helper()
	bin := os.Getenv(BinaryEnv)
	if bin == "" {
		t.Skipf("%s is unset: run `make test-integration` (needs the miranda-auth repository next to this one)", BinaryEnv)
	}
	for attempt := 1; ; attempt++ {
		b, err := startBinary(t, bin, cfg)
		if err == nil {
			return b
		}
		if !errors.Is(err, errPortTaken) || attempt == startAttempts {
			t.Fatalf("authtest: %v", err)
		}
		t.Logf("authtest: %v; retrying on another port", err)
	}
}

// startAttempts bounds StartBinary's retries on a port taken in between.
const startAttempts = 3

// errPortTaken is a start-up that failed because the port was taken.
var errPortTaken = errors.New("miranda-auth's port was taken before it could bind it")

// pickPort returns the port for the next start; a variable so a test can
// hand out a port that is in use.
var pickPort = freePort

func startBinary(t testing.TB, bin string, cfg BinaryConfig) (*Binary, error) {
	t.Helper()
	dir := t.TempDir()
	port := pickPort(t)
	token := randomString()

	cfgPath := filepath.Join(dir, "config", "config.yaml")
	must(t, os.MkdirAll(filepath.Dir(cfgPath), 0o700))
	must(t, os.WriteFile(cfgPath, []byte(binaryConfigYAML(t, cfg, dir, port)), 0o600))

	b := &Binary{URL: fmt.Sprintf("https://127.0.0.1:%d", port), Token: token, logPath: filepath.Join(dir, "out.log"), exited: make(chan struct{})}
	logFile, err := os.Create(b.logPath)
	must(t, err)
	b.cmd = exec.Command(bin)
	b.cmd.Dir = dir
	b.cmd.Env = append(os.Environ(), "MIRANDA_AUTH_CONFIG_DIR="+filepath.Dir(cfgPath), "IT_TOKEN_MIRANDA="+token)
	b.cmd.Stdout, b.cmd.Stderr = logFile, logFile
	must(t, b.cmd.Start())
	go func() {
		_ = b.cmd.Wait()
		_ = logFile.Close()
		close(b.exited)
	}()
	t.Cleanup(func() {
		b.Stop()
		if t.Failed() {
			t.Logf("miranda-auth output:\n%s", b.Logs())
		}
	})

	if err := b.waitReady(filepath.Join(dir, "tls", "cert.pem")); err != nil {
		return nil, err
	}
	return b, nil
}

// Stop ends the process (SIGTERM, then SIGKILL after 5 s): an outage.
func (b *Binary) Stop() {
	select {
	case <-b.exited:
		return
	default:
	}
	_ = b.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-b.exited:
	case <-time.After(5 * time.Second):
		_ = b.cmd.Process.Kill()
		<-b.exited
	}
}

// Logs returns everything the process wrote so far.
func (b *Binary) Logs() string {
	out, _ := os.ReadFile(b.logPath)
	return string(out)
}

// waitReady waits for the certificate and a 200 from /healthz over a
// connection that trusts only that certificate (so a different process on
// the port never passes for this one).
func (b *Binary) waitReady(certPath string) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-b.exited:
			logs := b.Logs()
			if strings.Contains(logs, "address already in use") {
				return fmt.Errorf("%w (%s)", errPortTaken, b.URL)
			}
			return fmt.Errorf("miranda-auth exited during start-up:\n%s", logs)
		default:
		}
		if pemBytes, err := os.ReadFile(certPath); err == nil && healthy(b.URL, pemBytes) {
			b.CertPEM = pemBytes
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("miranda-auth not ready after 20 s:\n%s", b.Logs())
}

func healthy(baseURL string, certPEM []byte) bool {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certPEM) {
		return false
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections() // one client per poll: leave no keep-alive connection behind
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, baseURL+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func binaryConfigYAML(t testing.TB, cfg BinaryConfig, dir string, port int) string {
	t.Helper()
	maxFailures := cfg.MaxFailures
	if maxFailures == 0 {
		maxFailures = 5
	}
	allowed := cfg.AllowedOrigins
	if allowed == nil {
		allowed = cfg.RPOrigins
	}
	var b strings.Builder
	fmt.Fprintf(&b, "http_addr: %q\n", fmt.Sprintf("127.0.0.1:%d", port))
	fmt.Fprintf(&b, "tls: {enabled: true, cert_file: %q, key_file: %q, hosts: [\"127.0.0.1\"]}\n",
		filepath.Join(dir, "tls", "cert.pem"), filepath.Join(dir, "tls", "key.pem"))
	if cfg.RPID != "" {
		fmt.Fprintf(&b, "webauthn: {enabled: true, rp_id: %q, rp_display_name: \"Miranda Test\", rp_origins: %s}\n", cfg.RPID, yamlList(cfg.RPOrigins))
	}
	b.WriteString("session_ttl: \"1h\"\nsession_reaper_interval: \"1m\"\nkeys: {lock_on_expiry: false}\n")
	fmt.Fprintf(&b, "login_rate_limit: {max_failures: %d, window: \"15m\", per_client_global_max: 10}\n", maxFailures)
	fmt.Fprintf(&b, "clients:\n  - {id: miranda, token_env: IT_TOKEN_MIRANDA, allowed_origins: %s, key_release: true}\n", yamlList(allowed))
	b.WriteString("users:\n")
	for _, u := range cfg.Users {
		hash, err := bcrypt.GenerateFromPassword([]byte(u.Password), bcrypt.MinCost)
		must(t, err)
		fmt.Fprintf(&b, "  - {username: %q, password_hash: %q, full_name: %q}\n", u.Username, hash, u.FullName)
	}
	fmt.Fprintf(&b, "storage: {webauthn_sqlite_path: %q, keyring_sqlite_path: %q}\n",
		filepath.Join(dir, "data", "webauthn.db"), filepath.Join(dir, "data", "keyring.db"))
	b.WriteString("logging: {level: info}\n")
	return b.String()
}

func yamlList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	must(t, l.Close())
	return port
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("authtest: %v", err)
	}
}
```

`internal/authclient/authtest/binary_test.go`:

```go
package authtest

import (
	"net"
	"testing"
)

// A port taken between freePort and miranda-auth's bind (another test
// package's process) is retried on a new port instead of failing the test.
func TestStartBinary_RetriesWhenThePortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = taken.Close() }()

	calls := 0
	pickPort = func(t testing.TB) int {
		calls++
		if calls == 1 {
			return taken.Addr().(*net.TCPAddr).Port
		}
		return freePort(t)
	}
	defer func() { pickPort = freePort }()

	b := StartBinary(t, BinaryConfig{Users: []BinaryUser{{Username: "alex", Password: "pw"}}})
	if calls != 2 {
		t.Fatalf("ports picked: %d, want 2 (the taken one, then a free one)", calls)
	}
	if b.CertPEM == nil {
		t.Fatal("the second start is not ready")
	}
}
```

`test/integration/miranda_auth_test.go`:

```go
package integration

// Miranda against the real miranda-auth (extraction plan Phase 3): the
// binary built from the sibling repository, started per test by
// authtest.StartBinary on a fresh data directory, and Miranda's web UI,
// httpapi and agent loop wired to it through internal/authclient exactly as
// cmd/miranda wires auth.mode remote. Skipped unless MIRANDA_AUTH_BIN is
// set; `make test-integration` builds the binary and sets it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	virtualwebauthn "github.com/descope/virtualwebauthn"
	"github.com/stretchr/testify/require"

	llm "github.com/archer-developer/miranda-llm"
	"github.com/archer-developer/miranda-llm/llmtest"
	"github.com/archer-developer/miranda-llm/router"
	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/history"
	"github.com/archer-developer/miranda/internal/httpapi"
	"github.com/archer-developer/miranda/internal/hub"
	"github.com/archer-developer/miranda/internal/mcp"
	"github.com/archer-developer/miranda/internal/mcp/mcptest"
	"github.com/archer-developer/miranda/internal/memory"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webui"
)

const (
	itRPID     = "miranda.example.com"
	itOrigin   = "https://" + itRPID
	itOther    = "https://other.example.com" // in rp_origins, not in the miranda client's allowed_origins
	itPassword = "Zq7-correct-horse-battery"

	// The login page's alert texts as rendered for the web UI's default
	// language (en; internal/webui/i18n/locales/en.json).
	itRateLimitedText = "Too many failed sign-in attempts. Try again in 15 min."
	itUnavailableText = "The sign-in service is unavailable. Try again later."
)

var itRP = virtualwebauthn.RelyingParty{ID: itRPID, Name: "Miranda Test", Origin: itOrigin}

// authStack is Miranda (web UI + httpapi + agent loop) on a real
// miranda-auth.
type authStack struct {
	logs     *lockedBuffer // Miranda's own log (web UI, httpapi, authclient)
	bin      *authtest.Binary
	client   *authclient.Client
	server   *httptest.Server
	provider *llmtest.FakeProvider
	diary    *mcptest.FakeClient
}

func newAuthStack(t *testing.T, cfg authtest.BinaryConfig, responses ...llmtest.Response) *authStack {
	t.Helper()
	if cfg.Users == nil {
		cfg.Users = []authtest.BinaryUser{{Username: "alex", FullName: "Alex", Password: itPassword}}
	}
	if cfg.RPID == "" {
		cfg.RPID, cfg.RPOrigins, cfg.AllowedOrigins = itRPID, []string{itOrigin, itOther}, []string{itOrigin}
	}
	bin := authtest.StartBinary(t, cfg)
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	client, err := authclient.New(authclient.Options{URL: bin.URL, Token: bin.Token, CACertPEM: bin.CertPEM, Logger: logger})
	require.NoError(t, err)

	historyStore, err := history.Open(filepath.Join(t.TempDir(), "miranda.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = historyStore.Close() })
	memoryStore, err := memory.New(t.TempDir())
	require.NoError(t, err)
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)

	if len(responses) == 0 {
		responses = []llmtest.Response{{Text: "hi"}}
	}
	provider := llmtest.New("local", responses...)
	r, err := router.New([]llm.Provider{provider}, nil, "")
	require.NoError(t, err)
	diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
	eventHub := hub.New(200, nil)
	orchestrator := agentloop.NewOrchestrator(r, mcp.NewManager(nil, diary), historyStore, memoryStore, eventHub, registry,
		config.AgentConfig{}, config.MemoryConfig{}, config.TTSConfig{}, "debug")
	orchestrator.SetKeyProvider(client)
	orchestrator.SetMCPServerExtensions(map[string]agentloop.MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)

	web, err := webui.New(historyStore, memoryStore, orchestrator, nil, client, client, client, registry, "en", "", logger)
	require.NoError(t, err)
	ts := httptest.NewServer(httpapi.NewServer(orchestrator, eventHub, "bearer-for-scripts", web, logger, registry, client))
	t.Cleanup(ts.Close)
	return &authStack{logs: logs, bin: bin, client: client, server: ts, provider: provider, diary: diary}
}

// lockedBuffer is a bytes.Buffer safe for the server's goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// requireNoSecrets checks that neither Miranda's log nor miranda-auth's
// holds any of secrets (passwords, session tokens, the client token).
func (s *authStack) requireNoSecrets(t *testing.T, secrets ...string) {
	t.Helper()
	for _, secret := range append(secrets, s.bin.Token) {
		require.NotContains(t, s.logs.String(), secret, "Miranda's log")
		require.NotContains(t, s.bin.Logs(), secret, "miranda-auth's log")
	}
}

// do sends one request with the session cookie (none when empty) and
// returns the status, the body and the response's session cookie value
// ("" when none was set).
func (s *authStack) do(t *testing.T, method, path, cookie, contentType string, body []byte) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.server.URL+path, bytes.NewReader(body))
	require.NoError(t, err)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	set := ""
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			set = c.Value
		}
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		return resp.StatusCode, loc, set
	}
	return resp.StatusCode, string(out), set
}

// login submits the password form; it returns the redirect and the cookie.
func (s *authStack) login(t *testing.T, password string) (string, string) {
	t.Helper()
	form := url.Values{"username": {"alex"}, "password": {password}}
	_, location, cookie := s.do(t, http.MethodPost, "/login", "", "application/x-www-form-urlencoded", []byte(form.Encode()))
	return location, cookie
}

func (s *authStack) postJSON(t *testing.T, path, cookie string, body []byte) (int, string) {
	t.Helper()
	status, out, _ := s.do(t, http.MethodPost, path, cookie, "application/json", body)
	return status, out
}

func TestMirandaAuth_PasswordLoginUnlocksTheKeyAndLogoutLocksIt(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})

	_, err := s.client.Get(t.Context(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked, "KEY_LOCKED before any login")

	location, cookie := s.login(t, itPassword)
	require.Equal(t, "/", location)
	require.NotEmpty(t, cookie)
	status, _, _ := s.do(t, http.MethodGet, "/api/session", cookie, "", nil)
	require.Equal(t, http.StatusNoContent, status)

	key, err := s.client.Get(t.Context(), "alex")
	require.NoError(t, err)
	require.Len(t, key, 32)

	status, location, _ = s.do(t, http.MethodPost, "/logout", cookie, "", nil)
	require.Equal(t, http.StatusSeeOther, status)
	require.Equal(t, "/login", location)
	_, err = s.client.Get(t.Context(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked, "the last key-bearing session ended")
	status, _, _ = s.do(t, http.MethodGet, "/api/session", cookie, "", nil)
	require.Equal(t, http.StatusUnauthorized, status, "logged out at once, not after the cache TTL")

	// Make Miranda log the failures that carry an error (a successful login
	// and logout log nothing): a session check and a password login while
	// miranda-auth is down. Neither line may hold the password or a token.
	s.bin.Stop()
	status, _, _ = s.do(t, http.MethodGet, "/api/session", cookie, "", nil)
	require.Equal(t, http.StatusBadGateway, status)
	location, _ = s.login(t, itPassword)
	require.Equal(t, "/login?error=unavailable", location)
	require.Contains(t, s.logs.String(), "auth: session check failed", "the grep below has lines to search")
	require.Contains(t, s.logs.String(), "auth: password login failed")
	s.requireNoSecrets(t, itPassword, cookie)
}

func TestMirandaAuth_WrongPasswordAndRateLimit(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{MaxFailures: 2})
	for range 2 {
		location, cookie := s.login(t, "wrong")
		require.Equal(t, "/login?error=1", location)
		require.Empty(t, cookie)
	}
	location, _ := s.login(t, "wrong")
	require.Equal(t, "/login?error=rate_limited&retry=15", location)
	location, _ = s.login(t, itPassword)
	require.Equal(t, "/login?error=rate_limited&retry=15", location, "locked out for the window, the right password included")
	status, body, _ := s.do(t, http.MethodGet, location, "", "", nil)
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, body, "<span>"+itRateLimitedText+"</span>", "the page renders the minutes from Retry-After")
}

// KeyProvider.Get escapes the username into one path segment: the real
// service answers 409 KEY_LOCKED for a single segment naming no configured
// user, and 404 NOT_FOUND (ErrUnavailable) for a path with more segments
// or a query. An empty username is ErrKeyLocked without any request: it
// stays ErrKeyLocked with miranda-auth stopped.
func TestMirandaAuth_KeyLookupEscapesTheUsername(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})

	_, err := s.client.Get(t.Context(), "a/b c?d")
	require.ErrorIs(t, err, auth.ErrKeyLocked, "one path segment, an unknown user")
	require.NotErrorIs(t, err, auth.ErrUnavailable)

	s.bin.Stop()
	_, err = s.client.Get(t.Context(), "")
	require.ErrorIs(t, err, auth.ErrKeyLocked, "no request is made for an empty username")
	require.NotErrorIs(t, err, auth.ErrUnavailable)
}

// auth.cert_sha256 pins the certificate miranda-auth generated: the right
// fingerprint works; a wrong one fails the TLS handshake (ErrUnavailable)
// before any request reaches the service.
func TestMirandaAuth_CertificatePin(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})
	block, _ := pem.Decode(s.bin.CertPEM)
	require.NotNil(t, block)
	sum := sha256.Sum256(block.Bytes)
	pin := hex.EncodeToString(sum[:])

	pinned, err := authclient.New(authclient.Options{URL: s.bin.URL, Token: s.bin.Token, CACertPEM: s.bin.CertPEM, CertSHA256: pin})
	require.NoError(t, err)
	_, err = pinned.Info(t.Context())
	require.NoError(t, err)
	sess, err := pinned.LoginPassword(t.Context(), "alex", itPassword)
	require.NoError(t, err)
	require.Equal(t, "alex", sess.User.Username)

	wrong := pin[:len(pin)-1] + map[bool]string{true: "0", false: "1"}[pin[len(pin)-1] != '0']
	mispinned, err := authclient.New(authclient.Options{URL: s.bin.URL, Token: s.bin.Token, CACertPEM: s.bin.CertPEM, CertSHA256: wrong})
	require.NoError(t, err)
	before := strings.Count(s.bin.Logs(), "msg=request")
	_, err = mispinned.Info(t.Context())
	require.ErrorIs(t, err, auth.ErrUnavailable)
	_, err = mispinned.LoginPassword(t.Context(), "alex", itPassword)
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrInvalidCredentials)
	require.Equal(t, before, strings.Count(s.bin.Logs(), "msg=request"), "no request got past the handshake")
}

func TestMirandaAuth_UsersListsTheConfiguredUsers(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{Users: []authtest.BinaryUser{
		{Username: "alex", FullName: "Alex", Password: itPassword}, {Username: "anna", Password: "x"},
	}})
	list, err := s.client.Users(t.Context())
	require.NoError(t, err)
	require.ElementsMatch(t, []auth.User{{Username: "alex", FullName: "Alex"}, {Username: "anna"}}, list)
	info, err := s.client.Info(t.Context())
	require.NoError(t, err)
	require.True(t, info.WebAuthnEnabled)
}

// passkey is one virtualwebauthn passkey registered through Miranda.
type passkey struct {
	authenticator virtualwebauthn.Authenticator
	credential    virtualwebauthn.Credential
}

func (pk *passkey) id() string { return base64.RawURLEncoding.EncodeToString(pk.credential.ID) }

// assertion answers a begin response's options from rp, optionally with a
// PRF result and one sibling field, the way webauthn.js sends it.
func (pk *passkey) assertion(t *testing.T, rp virtualwebauthn.RelyingParty, options string, prf []byte, siblingKey, siblingValue string) []byte {
	t.Helper()
	opts, err := virtualwebauthn.ParseAssertionOptions(options)
	require.NoError(t, err)
	pk.credential.Counter++
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(virtualwebauthn.CreateAssertionResponse(rp, pk.authenticator, pk.credential, *opts)), &m))
	if prf != nil {
		m["clientExtensionResults"] = map[string]any{"prf": map[string]any{"results": map[string]string{"first": base64.RawURLEncoding.EncodeToString(prf)}}}
	}
	m[siblingKey] = siblingValue
	out, err := json.Marshal(m)
	require.NoError(t, err)
	return out
}

func registerPasskey(t *testing.T, s *authStack, cookie string) *passkey {
	t.Helper()
	status, body := s.postJSON(t, "/api/webauthn/register/begin", cookie, nil)
	require.Equal(t, http.StatusOK, status, body)
	opts, err := virtualwebauthn.ParseAttestationOptions(body)
	require.NoError(t, err)
	pk := &passkey{
		authenticator: virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{UserHandle: []byte(opts.UserID)}),
		credential:    virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2),
	}
	// An id whose base64url and standard base64 differ ("-_8…" vs "+/8…"),
	// so the probe and delete relays prove they send base64url.
	pk.credential.ID[0], pk.credential.ID[1] = 0xfb, 0xff
	var att map[string]any
	require.NoError(t, json.Unmarshal([]byte(virtualwebauthn.CreateAttestationResponse(itRP, pk.authenticator, pk.credential, *opts)), &att))
	att["nickname"] = "Phone"
	raw, err := json.Marshal(att)
	require.NoError(t, err)
	status, body = s.postJSON(t, "/api/webauthn/register/finish", cookie, raw)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, `"nickname":"Phone"`)
	pk.authenticator.AddCredential(pk.credential)
	return pk
}

// The PRF path end to end through every relay: register, probe (key slot
// from PRF), list, logout (key locked), passkey login with PRF (key
// unlocked), delete.
func TestMirandaAuth_PasskeyWithPRF(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})
	_, cookie := s.login(t, itPassword)
	pk := registerPasskey(t, s, cookie)
	prf := bytes.Repeat([]byte{7}, 32)

	status, body := s.postJSON(t, "/api/webauthn/register/probe-begin", cookie, []byte(`{"credentialId":"`+pk.id()+`"}`))
	require.Equal(t, http.StatusOK, status, body)
	status, body = s.postJSON(t, "/api/webauthn/register/probe-finish", cookie, pk.assertion(t, itRP, body, prf, "credentialId", pk.id()))
	require.Equal(t, http.StatusNoContent, status, body)

	status, body, _ = s.do(t, http.MethodGet, "/api/webauthn/credentials", cookie, "", nil)
	require.Equal(t, http.StatusOK, status)
	var list []auth.CredentialInfo
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list, 1)
	require.Equal(t, pk.id(), list[0].ID)

	status, _, _ = s.do(t, http.MethodPost, "/logout", cookie, "", nil)
	require.Equal(t, http.StatusSeeOther, status)
	_, err := s.client.Get(t.Context(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	status, body = s.postJSON(t, "/api/webauthn/login/begin", "", nil)
	require.Equal(t, http.StatusOK, status, body)
	var begin struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &begin))
	status, out, passkeyCookie := s.do(t, http.MethodPost, "/api/webauthn/login/finish", "", "application/json",
		pk.assertion(t, itRP, body, prf, "ceremonyId", begin.CeremonyID))
	require.Equal(t, http.StatusOK, status, out)
	require.JSONEq(t, `{"redirect":"/"}`, out)
	require.NotEmpty(t, passkeyCookie)
	key, err := s.client.Get(t.Context(), "alex")
	require.NoError(t, err, "the PRF output unlocked the key")
	require.Len(t, key, 32)

	status, _, _ = s.do(t, http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), passkeyCookie, "", nil)
	require.Equal(t, http.StatusNoContent, status, "the password slot remains, so this isn't the last slot")
	status, body, _ = s.do(t, http.MethodGet, "/api/webauthn/credentials", passkeyCookie, "", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "null\n", body)
}

// A ceremony that ran on an origin outside the miranda client's
// allowed_origins is 403 ORIGIN_NOT_ALLOWED, and no cookie is set.
func TestMirandaAuth_PasskeyLoginFromAnotherOriginIs403(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})
	_, cookie := s.login(t, itPassword)
	pk := registerPasskey(t, s, cookie)

	status, body := s.postJSON(t, "/api/webauthn/login/begin", "", nil)
	require.Equal(t, http.StatusOK, status)
	var begin struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &begin))
	other := virtualwebauthn.RelyingParty{ID: itRPID, Name: "Miranda Test", Origin: itOther}
	status, out, set := s.do(t, http.MethodPost, "/api/webauthn/login/finish", "", "application/json",
		pk.assertion(t, other, body, nil, "ceremonyId", begin.CeremonyID))
	require.Equal(t, http.StatusForbidden, status, out)
	// The web UI relays miranda-auth's ORIGIN_NOT_ALLOWED message, not the
	// code itself (passkey login failures are one generic text in login.js).
	require.Equal(t, "login failed: this passkey ceremony ran on an origin this client may not use\n", out)
	require.Empty(t, set)
}

// /ws/logs (httpapi.authorize) accepts a live miranda-auth session and
// refuses it once logged out.
func TestMirandaAuth_WebSocketAuth(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{})
	_, cookie := s.login(t, itPassword)
	wsURL := "ws" + strings.TrimPrefix(s.server.URL, "http") + "/ws/logs"
	header := http.Header{"Cookie": {auth.CookieName + "=" + cookie}}

	conn, _, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: header}) //nolint:bodyclose // closed below
	require.NoError(t, err)
	_ = conn.CloseNow()

	status, _, _ := s.do(t, http.MethodPost, "/logout", cookie, "", nil)
	require.Equal(t, http.StatusSeeOther, status)
	_, resp, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: header}) //nolint:bodyclose // closed below
	require.Error(t, err)
	require.NotNil(t, resp)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_ = resp.Body.Close()
}

// Outage: miranda-auth stops. A cookie validated in the last 60 s still
// works; any other is a 502 that keeps the cookie, a login says
// "unavailable", and an encrypted tool call fails with an explicit error
// instead of running without the key.
func TestMirandaAuth_Outage(t *testing.T) {
	s := newAuthStack(t, authtest.BinaryConfig{},
		llmtest.Response{ToolCall: &llm.ToolCall{ID: "c1", Name: "diary_add_entry", Arguments: `{"text":"hello"}`}},
		llmtest.Response{Text: "Не получилось."},
	)
	_, cached := s.login(t, itPassword)
	_, uncached := s.login(t, itPassword)
	status, _, _ := s.do(t, http.MethodGet, "/api/session", cached, "", nil)
	require.Equal(t, http.StatusNoContent, status)

	s.bin.Stop()

	status, _, _ = s.do(t, http.MethodGet, "/api/session", cached, "", nil)
	require.Equal(t, http.StatusNoContent, status, "within the 60 s introspection cache")
	status, body, set := s.do(t, http.MethodGet, "/api/session", uncached+"-x", "", nil)
	require.Equal(t, http.StatusBadGateway, status, body)
	require.Empty(t, set, "the cookie is kept")
	status, body, _ = s.do(t, http.MethodGet, "/login", uncached+"-x", "", nil)
	require.Equal(t, http.StatusBadGateway, status, "the login page shows the unavailable banner")
	require.Contains(t, body, "<span>"+itUnavailableText+"</span>")
	require.NotContains(t, body, `id="password-divider"`, "no passkey button while miranda-auth can't answer")
	require.Contains(t, body, `name="password"`, "the form is still there")

	location, _ := s.login(t, itPassword)
	require.Equal(t, "/login?error=unavailable", location)

	_, err := s.client.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrUnavailable)

	status, body, _ = s.do(t, http.MethodPost, "/api/v1/input", cached, "application/json", []byte(`{"text":"add a diary entry"}`))
	require.Equal(t, http.StatusOK, status, body)
	require.Empty(t, s.diary.CallsSnapshot(), "never dispatched without the key")
	last := s.provider.Requests[len(s.provider.Requests)-1].Messages
	require.Equal(t, "error: сервис авторизации недоступен", last[len(last)-1].Content)

	require.Contains(t, s.logs.String(), "auth: session check failed", "the outage reached Miranda's log")
	s.requireNoSecrets(t, itPassword, cached, uncached)
}
```

~~~diff
diff --git a/Makefile b/Makefile
--- a/Makefile
+++ b/Makefile
@@ -1,4 +1,4 @@
-.PHONY: build run fmt lint vulncheck test check css tools deploy
+.PHONY: build run fmt lint vulncheck test test-integration check css tools deploy
 
 build:
 	CGO_ENABLED=0 go build -o miranda ./cmd/miranda
@@ -19,7 +19,24 @@ vulncheck:
 test:
 	go test ./... -race
 
-check: fmt lint vulncheck test
+# The whole suite, plus the tests that need the real miranda-auth
+# (authtest.StartBinary; they skip under plain `make test`): builds it from
+# the sibling repository into a temp dir and points MIRANDA_AUTH_BIN at it.
+# Without that repository it fails (so does `make check`, which runs it)
+# rather than quietly skipping the real-service tests.
+MIRANDA_AUTH_SRC ?= ../miranda-auth
+test-integration:
+	@test -f "$(MIRANDA_AUTH_SRC)/go.mod" || { \
+	  echo "test-integration: miranda-auth not found at MIRANDA_AUTH_SRC=$(MIRANDA_AUTH_SRC)." >&2; \
+	  echo "Clone it next to this repository or set MIRANDA_AUTH_SRC=<path>; 'make test' runs the suite without the real-service tests." >&2; \
+	  exit 1; }
+	@echo "test-integration: miranda-auth from $(MIRANDA_AUTH_SRC) at $$(git -C "$(MIRANDA_AUTH_SRC)" describe --always --dirty 2>/dev/null || echo 'an unknown commit')"
+	@bin="$$(mktemp -d)"; trap 'rm -rf "$$bin"' EXIT; \
+	CGO_ENABLED=0 go build -C "$(MIRANDA_AUTH_SRC)" -o "$$bin/miranda-auth" ./cmd/miranda-auth && \
+	MIRANDA_AUTH_BIN="$$bin/miranda-auth" go test ./... -race -count=1
+
+# test-integration is the whole `make test` suite plus the real-service tests.
+check: fmt lint vulncheck test-integration
 
 css:
 	./scripts/build-css.sh
~~~

- [ ] **Step 2: Run them without and with the binary**

Run: `go test ./test/integration/ -run MirandaAuth -v`
Expected: nine `--- SKIP` lines (`MIRANDA_AUTH_BIN is unset`).

Run: `make test-integration`
Expected: the `test-integration: miranda-auth from ../miranda-auth at <commit>` line, then every package `ok`. `go test ./test/integration/ -run MirandaAuth -v` with `MIRANDA_AUTH_BIN` set (as the target does) shows nine `--- PASS`; the WebSocket test takes about 0.1 s, the suite about a minute (`internal/webui`'s characterization tests run Argon2id).

Run: `make test-integration MIRANDA_AUTH_SRC=/nonexistent; echo "exit=$?"`
Expected: `exit=2` (the recipe's `exit 1` is reported by make as its own exit status 2, after `make: *** [test-integration] Error 1`), nothing built or tested, and on stderr:
```
test-integration: miranda-auth not found at MIRANDA_AUTH_SRC=/nonexistent.
Clone it next to this repository or set MIRANDA_AUTH_SRC=<path>; 'make test' runs the suite without the real-service tests.
```
Run: `make -n check | tail -3`
Expected: the `go build -C ../miranda-auth …` and `MIRANDA_AUTH_BIN=… go test ./... -race -count=1` lines (the `check` target ends in `test-integration`).

Run: `go test ./internal/webui/ ./test/integration/ ./internal/authclient/authtest/ -race -count=3 -p 3` with `MIRANDA_AUTH_BIN` set
Expected: three `ok` (many real miranda-auth processes starting in parallel).

Mutations, with `MIRANDA_AUTH_BIN` set, each alone, restoring the file afterwards:
1. Set `startAttempts` to 1. Run: `go test ./internal/authclient/authtest/ -run Retries`
   Expected: `--- FAIL: TestStartBinary_RetriesWhenThePortIsTaken` (`miranda-auth's port was taken before it could bind it`).
2. In `internal/authclient/keys.go` replace `url.PathEscape(username)` with `(&url.URL{Path: username}).Path` (unescaped, as in Task 4's mutation 2). Run: `go test ./test/integration/ -run KeyLookup`
   Expected: `--- FAIL: TestMirandaAuth_KeyLookupEscapesTheUsername` (the real service answers `404 NOT_FOUND`: `ErrUnavailable`, not `ErrKeyLocked`).
3. Delete `Get`'s empty-username check. Run: `go test ./test/integration/ -run KeyLookup`
   Expected: `--- FAIL: TestMirandaAuth_KeyLookupEscapesTheUsername` (`GET /v1/keys/` to a stopped service: `ErrUnavailable`).
4. In `internal/authclient/passkeys.go` replace every `base64.RawURLEncoding` with `base64.StdEncoding`. Run: `go test ./test/integration/ -run PasskeyWithPRF`
   Expected: `--- FAIL: TestMirandaAuth_PasskeyWithPRF` (probe-begin: miranda-auth answers `400 BAD_REQUEST`, Miranda `502`).
5. In `internal/authclient/client.go` make `pinnedTLS` ignore the fingerprint (`fingerprint = ""` as its first line). Run: `go test ./test/integration/ -run CertificatePin`
   Expected: `--- FAIL: TestMirandaAuth_CertificatePin` (the wrong pin is accepted).

- [ ] **Step 3: Gate**

Run: `make check` and `go mod tidy -diff` (`make check` now ends in `test-integration`: it needs `../miranda-auth`, or `MIRANDA_AUTH_SRC=<path>`, and prints the miranda-auth commit it builds)
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every package `ok` with the tests that need the real service run (they skip only without `MIRANDA_AUTH_BIN`), `go mod tidy -diff` prints nothing.

- [ ] **Step 4: Commit**

```bash
git add internal/authclient/authtest/binary.go internal/authclient/authtest/binary_test.go test/integration/miranda_auth_test.go Makefile
git commit -m "Test Miranda against the real miranda-auth" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 11: Docs and the local smoke run

**Files:**
- Modify: `README.md`, `internal/auth/auth.go`, `internal/authlocal/authlocal.go`, `internal/webui/auth.go` (comments)

**Dependencies:** Tasks 1–10

- [ ] **Step 1: Update the docs**

~~~diff
diff --git a/README.md b/README.md
--- a/README.md
+++ b/README.md
@@ -108,7 +108,11 @@ MIRANDA_CONFIG_DIR=./config-dev ./miranda
 
 ```bash
 make test    # unit tests + a black-box agent-loop integration test
-make check   # fmt + lint + test — run before committing
+make test-integration  # the whole suite plus the tests against a real
+                       # miranda-auth built from ../miranda-auth
+                       # (MIRANDA_AUTH_SRC=... to point elsewhere)
+make check   # fmt + lint + vulncheck + test-integration — run before
+             # committing; fails if miranda-auth isn't found
 ```
 
 ### Deploying
@@ -501,6 +505,33 @@ speaker-recognition id with every voice turn, and if it matches, Miranda
 maps it to that user automatically (an unmatched id is logged so you can
 find the right value).
 
+### Auth service (miranda-auth)
+
+By default (`auth.mode: local`) Miranda checks passwords, keeps login
+sessions, passkeys and the encryption keyring itself. With
+`auth.mode: remote` all of that lives in
+[miranda-auth](https://github.com/archer-developer/miranda-auth), a separate
+service on the same host that the baby terminal shares; Miranda keeps its
+login page and cookie and relays every login, session check, passkey call
+and key lookup to it over HTTPS:
+
+```yaml
+auth:
+  mode: remote
+  url: "https://127.0.0.1:8795"
+  token_env: MIRANDA_AUTH_CLIENT_TOKEN   # Miranda's client token, in .env
+  ca_cert: "data/tls/miranda-auth-cert.pem"  # miranda-auth's data/tls/cert.pem
+  cert_sha256: ""                        # optional extra pin
+```
+
+In remote mode `users[].password_hash` and the `webauthn` section are
+unused (passwords and passkeys are miranda-auth's), and every user in
+`users` must also exist in miranda-auth: start-up logs a warning for any
+that doesn't. While miranda-auth is unreachable, nobody can log in,
+pages answer `502` without logging anyone out, and encrypted tool calls
+fail instead of running without the key. A miranda-auth restart locks every
+user's key until they log in to the web UI again.
+
 ### Passkey (WebAuthn) login
 
 Passwordless sign-in — Face ID, Touch ID, a phone's screen lock, a USB key —
diff --git a/internal/auth/auth.go b/internal/auth/auth.go
--- a/internal/auth/auth.go
+++ b/internal/auth/auth.go
@@ -8,21 +8,22 @@
 // plan §4.2): opaque session tokens and ceremony ids, raw JSON for WebAuthn
 // options and credentials, key_bearing and expires_at on every session, and
 // one sentinel error per contract error code (see errors.go). Two
-// implementations exist or will:
-//   - internal/authlocal (today): in-process, wrapping Miranda's own
+// implementations exist; config auth.mode picks one:
+//   - internal/authlocal (local): in-process, wrapping Miranda's own
 //     packages with exactly the behaviour Miranda had before this seam;
-//   - internal/authclient (Plan C): miranda-auth over HTTPS.
+//   - internal/authclient (remote): miranda-auth over HTTPS.
 //
-// Requirement on the remote implementation (Plan C): its Authenticator and
+// Requirement on the remote implementation: its Authenticator and
 // SessionValidator are built from one client sharing one introspection
 // cache, and Authenticator.Logout evicts the token from that cache. Two
 // clients, or two caches, would let a logged-out cookie keep validating
-// from the stale cache until the entry expired.
+// from the stale cache until the entry expired. authclient meets it by
+// construction: one *authclient.Client implements all four interfaces.
 //
 // Callers pass the browser's WebAuthn JSON through unchanged, Miranda's
 // sibling fields (ceremonyId, nickname, credentialId) included. The local
 // implementation hands it to internal/webauthn as before; the remote one
-// (Plan C's relay) strips those fields before sending the credential.
+// (internal/authclient) strips those fields before sending the credential.
 //
 // This package imports nothing from Miranda, so both can depend on it.
 package auth
diff --git a/internal/authlocal/authlocal.go b/internal/authlocal/authlocal.go
--- a/internal/authlocal/authlocal.go
+++ b/internal/authlocal/authlocal.go
@@ -32,8 +32,8 @@
 //     an unlock→Create. miranda-auth closes both with a per-user lock
 //     (extraction plan §4.3); this package keeps today's races.
 //
-// Plan C replaces this package with an HTTPS client of miranda-auth; Phase
-// 5 deletes it.
+// auth.mode remote uses internal/authclient (miranda-auth over HTTPS)
+// instead; Phase 5 deletes this package.
 package authlocal
 
 import (
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -84,7 +84,7 @@ func authUnavailable(w http.ResponseWriter, err error) bool {
 // passkeysEnabled asks the Authenticator whether passkeys are on. It is
 // asked whenever it is needed, never once at start-up, so an auth outage
 // while Miranda starts doesn't break the web UI; the remote implementation
-// may cache GET /v1/info itself (Plan C).
+// caches GET /v1/info for 60 s (authclient.InfoCacheTTL).
 func (h *Handler) passkeysEnabled(ctx context.Context) (bool, error) {
 	info, err := h.authn.Info(ctx)
 	if err != nil {
~~~

- [ ] **Step 2: Gate**

Run: `make check` and `go mod tidy -diff` (`make check` now ends in `test-integration`: it needs `../miranda-auth`, or `MIRANDA_AUTH_SRC=<path>`, and prints the miranda-auth commit it builds)
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every package `ok` with the tests that need the real service run (they skip only without `MIRANDA_AUTH_BIN`), `go mod tidy -diff` prints nothing.

- [ ] **Step 3: Local smoke run (no host involved)**

In a scratch directory: build `miranda-auth` and its `hashpw` from the sibling repo, start it with a minimal config (`http_addr: 127.0.0.1:18795`, TLS on, one client `miranda` with `key_release: true` and token env `SMOKE_TOK`, one user `alex` with a hash of a test password, `keys.lock_on_expiry: false`, storage in the scratch directory). Copy its generated `tls/cert.pem` next to a Miranda config with `server.http_addr: 127.0.0.1:18787`, storage and logs in the scratch directory, one LLM provider pointing at an unused port, `auth: {mode: remote, url: "https://127.0.0.1:18795", token_env: SMOKE_MIRANDA_AUTH, ca_cert: <that cert>}`, and users `alex` (with a `password_hash`) and `anna`. Start Miranda (`MIRANDA_CONFIG_DIR=… SMOKE_MIRANDA_AUTH=<the token> ./miranda`).

Expected in Miranda's output: `auth: users.yaml password_hash is ignored in auth.mode remote; remove it usernames=[alex]`, `auth: using miranda-auth … cert_pinned=false`, `auth: user in users.yaml is unknown to the auth service and can't log in username=anna`.

With `curl` against `http://127.0.0.1:18787`: a wrong password → `303 /login?error=1`; the right one → `303 /` and a 43-character `miranda_session` cookie; `GET /api/session` with it → `204`; `POST /api/webauthn/login/begin` → `404 WEBAUTHN_DISABLED`. Stop miranda-auth: the same cookie → `204` (cached), `miranda_session=zzz` → `502`, a password login → `303 /login?error=unavailable`. Neither log contains the password, the cookie value or the client token. Stop both; delete the scratch directory.

- [ ] **Step 4: Commit**

```bash
git add README.md internal/auth/auth.go internal/authlocal/authlocal.go internal/webui/auth.go
git commit -m "Document auth.mode remote" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 12: Cutover runbook (Phase 4, manual, on the host — the owner's)

**Dependencies:** Tasks 1–11 merged to Miranda `master` (Step 2 deploys them).

**Who:** the owner. Executing agents stop before this task. (Executed on 2026-12-12; see the Execution record for the adaptations.) Every command runs on the host as the services' user (`ssh <SSH_LOGIN>`) unless marked "(local)". Placeholders only; real values are in the owner's own notes, never in this repository.

**Why the databases are copied again:** the rehearsal (Plan A's README, First deploy steps 1–9) copied Miranda's `keyring.db` and `webauthn.db` into miranda-auth, but Miranda kept running in local mode afterwards, so those copies are **stale**: any passkey registered or key slot added since is missing from them. This runbook copies the current files over again, with both services stopped.

**Reading the log of one start.** Miranda logs with slog's text format (`time=… level=INFO msg="…" key=value …`). Every check below reads only the run it just started: note the time before `systemctl … start` and pass it to `journalctl --since`; never `journalctl -n 50`, which can miss the line or count one from an earlier run (in a rollback, an earlier remote-mode run's `auth: using miranda-auth` line). Equivalent, where systemd records it for user units: `journalctl --user _SYSTEMD_INVOCATION_ID="$(systemctl --user show -p InvocationID --value miranda)" --no-pager` (if it prints nothing, use `--since`).

**Abort before Step 10:** until Miranda is started in remote mode (Step 10), nothing has written to miranda-auth's copies on Miranda's behalf and Miranda's own `data/*.db` are still the live ones. To abort anywhere in Steps 3–9: `systemctl --user stop miranda-auth`; if Step 9 already edited Miranda's config, restore it exactly as in Step 13 (`rm -rf <MIRANDA_DIR>/config && cp -rp ~/precutover-<ts>/miranda-config <MIRANDA_DIR>/config`, then `grep -rn 'mode: remote' <MIRANDA_DIR>/config/` prints nothing); then `systemctl --user start miranda`. No database copy-back is needed. (Its restart locks every key, as any local-mode restart does: everyone logs in once.)

- [ ] **Step 1: Announce**

Pick a quiet moment and tell the household before Step 2: the deploy in Step 2 restarts Miranda **in local mode**, which, as every local-mode restart does today, locks every unlocked key, and the cutover itself (Step 7 restarts miranda-auth) locks them again. Everyone will have to log in to Miranda's web UI once after the switch (Step 12); until they do, encrypted tool calls (the diary) from Telegram, voice, Home Assistant and scheduled jobs run without a key and fail as they do today for a locked key.

- [ ] **Step 2 (local): Deploy Part 1 with `auth.mode: local`**

```bash
git switch master && git pull && ./scripts/deploy.sh
```
Miranda now has the remote client but still runs locally: nothing changes except that the restart locked the keys (Step 1). Log in once to confirm. Check that miranda-auth is up from the rehearsal (`systemctl --user status miranda-auth`) and that its config has `storage.require_existing: true` and `keys.lock_on_expiry: false`.

- [ ] **Step 3: Stop both services**

```bash
systemctl --user stop miranda miranda-auth
```
Both are stopped so neither has a database open during the copies (rollback journal mode, not WAL).

- [ ] **Step 4: Safety copies and the config backup**

```bash
ts="$(date +%Y%m%d-%H%M%S)"; echo "$ts"     # write the value down: <ts> below
mkdir -m 700 ~/precutover-"$ts"
cp -p <MIRANDA_DIR>/data/keyring.db* <MIRANDA_DIR>/data/webauthn.db* ~/precutover-"$ts"/
mkdir -m 700 ~/precutover-"$ts"/miranda-auth-stale
cp -p <MIRANDA_AUTH_DIR>/data/keyring.db* <MIRANDA_AUTH_DIR>/data/webauthn.db* ~/precutover-"$ts"/miranda-auth-stale/
cp -rp <MIRANDA_DIR>/config ~/precutover-"$ts"/miranda-config
cp -p <MIRANDA_DIR>/.env ~/precutover-"$ts"/miranda.env
cp -p <MIRANDA_AUTH_DIR>/config/config.yaml ~/precutover-"$ts"/miranda-auth-config.yaml
cp -p <MIRANDA_AUTH_DIR>/.env ~/precutover-"$ts"/miranda-auth.env
chmod -R go-rwx ~/precutover-"$ts"
```
**Retention:** keep `~/precutover-<ts>` until the owner has signed off Part 2 in production (Task 18 Step 7): it holds the only copy of the local-mode config (`password_hash`, `webauthn:`) that every rollback needs.

- [ ] **Step 5: Re-copy the databases into miranda-auth**

Run the whole block as is (a subshell with `set -e`: it stops at the first failed check and prints `STOP` or nothing instead of `STEP 5 OK`). A missing `keyring.db` or `webauthn.db` in Miranda's data directory is a hard stop, never a silent skip. miranda-auth's stale journals go first (a journal next to a database it doesn't belong to would be rolled into it on the next open); `cmp` runs **before** `integrity_check`, because opening a database with a hot journal rolls the journal into it and changes the file:

```bash
(
set -e
M=<MIRANDA_DIR>/data; A=<MIRANDA_AUTH_DIR>/data
for f in keyring.db webauthn.db; do
  [ -f "$M/$f" ] || { echo "STOP: $M/$f is missing"; exit 1; }
done
rm -f "$A/keyring.db-journal" "$A/webauthn.db-journal"
for f in keyring.db webauthn.db keyring.db-journal webauthn.db-journal; do
  if [ -f "$M/$f" ]; then install -m 600 "$M/$f" "$A/"; fi
done
for f in keyring.db webauthn.db keyring.db-journal webauthn.db-journal; do
  if [ -f "$M/$f" ]; then cmp "$M/$f" "$A/$f" || { echo "STOP: $f differs"; exit 1; }; fi
done
echo identical
[ "$(sqlite3 "$A/keyring.db" 'PRAGMA integrity_check')" = ok ] || { echo "STOP: keyring.db integrity"; exit 1; }
[ "$(sqlite3 "$A/webauthn.db" 'PRAGMA integrity_check')" = ok ] || { echo "STOP: webauthn.db integrity"; exit 1; }
echo "STEP 5 OK"
)
```
Expected: `identical`, `STEP 5 OK`.

- [ ] **Step 6: Re-check miranda-auth's config against Miranda's**

First read what Miranda has today:
```bash
grep -rn -A8 '^webauthn:' <MIRANDA_DIR>/config/     # rp_id and rp_origins
grep -rn -B1 -A4 'password_hash' <MIRANDA_DIR>/config/   # users, their hashes, full names
```

In `<MIRANDA_AUTH_DIR>/config/config.yaml`:
- `users`: every username in Miranda's `users:` (in `<MIRANDA_DIR>/config/`), each with Miranda's **current** `password_hash` and `full_name` (a password changed since the rehearsal must be copied again; only `username`, `password_hash`, `full_name`, since the loader is strict).
- `webauthn.rp_id` equal to Miranda's `webauthn.rp_id` (`<MIRANDA_HOST>`); `webauthn.rp_origins` containing every one of Miranda's `webauthn.rp_origins` (plus `https://baby.<MIRANDA_HOST>`).
- `clients`: `miranda` with `key_release: true` and `allowed_origins` **equal to Miranda's current `webauthn.rp_origins`**, every entry, exactly as listed there (typically `["https://<MIRANDA_HOST>"]`, but every other host name Miranda is reached by is in that list too). A missing origin answers `403 ORIGIN_NOT_ALLOWED` to every passkey ceremony from it; Step 11 item 9 checks each.
- `storage.require_existing: true`, `keys.lock_on_expiry: false`.
- `login_rate_limit`: set `per_client_global_max: 10`; keep `max_failures: 5` (and `window: "15m"`). Owner decision 8 (was 50).

What the cap means, as miranda-auth implements it (`internal/ratelimit`, `internal/api/login.go` at `abc9bb7`): it is per **client**, so it counts **every** failed password login through Miranda's `miranda` client, for any username, **unknown usernames included**, in a sliding 15-minute window; a successful login does not reset it. At 10, every Miranda password login (every user's, the right password too) gets `429 RATE_LIMITED` until the oldest of those 10 failures is 15 minutes old; the login page says "too many attempts, try again in N min". Miranda's login page is reachable from outside the household, so **anyone** who sends ten wrong logins per 15 minutes keeps every household password login refused for as long as they keep going. What still works and how to recover:
- **Passkey login is unaffected**: only `POST /v1/login/password` consults the limiter, so a passkey with PRF still logs in and unlocks the key during a lockout.
- **Recovery:** `systemctl --user restart miranda-auth` clears the in-memory counters, and, like every miranda-auth restart, locks every key and ends every session (R2): everyone logs in again.
- **Optional mitigation** (described, not required by this plan): a per-IP `limit_req` on `POST /login` in the reverse proxy in front of Miranda (for example a zone of a few requests per minute per address with a small burst), so one source can't fill the shared window.
- Other clients (the baby terminal) have their own count. The per-user limit (5 failures of one known username) is unchanged.

miranda-auth's shipped default is still 50 (`config/config.yaml.dist` and the default in `internal/config/config.go`). If 10 should be the default for every deployment, change both in the miranda-auth repository; this plan does not touch it.

- [ ] **Step 7: Start miranda-auth, then keep a copy of its config off the server**

```bash
since="$(date '+%Y-%m-%d %H:%M:%S')"
systemctl --user start miranda-auth
sleep 5
journalctl --user -u miranda-auth --since "$since" --no-pager
```
Expected: `miranda-auth ready … keys_lock_on_expiry=false`; no consistency-check error (a username in the databases missing from `users` is fatal: fix Step 6). Read every `WARN`.

Optional direct check (Plan A README, First deploy step 9): a password login with the `miranda` token returns `"key_bearing":true`; log that session out again.

**Mandatory: a copy of miranda-auth's config and `.env` outside the server.** `<MIRANDA_AUTH_DIR>/config/config.yaml` (the users' password hashes, the client entries, `rp_id`) and `<MIRANDA_AUTH_DIR>/.env` (the client tokens) are not in Miranda's backup archive (decision D8 covers only the two databases), and without them a restored `keyring.db`/`webauthn.db` can't be used. (local):
```bash
umask 077
scp -p <SSH_LOGIN>:<MIRANDA_AUTH_DIR>/config/config.yaml <SAFE_COPY_DIR>/miranda-auth-config.yaml
scp -p <SSH_LOGIN>:<MIRANDA_AUTH_DIR>/.env <SAFE_COPY_DIR>/miranda-auth.env
chmod 600 <SAFE_COPY_DIR>/miranda-auth-config.yaml <SAFE_COPY_DIR>/miranda-auth.env
```
`<SAFE_COPY_DIR>` is encrypted storage the owner controls (an encrypted volume or a password manager's attachments), never a synced folder in plain text. Refresh the copy after every change to either file (a new user, a changed password, a rotated token). **Restore** (a lost or rebuilt host): stop miranda-auth, copy both files back (`install -m 600 … <MIRANDA_AUTH_DIR>/config/config.yaml`, `install -m 600 … <MIRANDA_AUTH_DIR>/.env`), restore the two databases from Miranda's newest archive (README, "Restoring from a backup", Task 18), start miranda-auth.

- [ ] **Step 8: Give Miranda the client token and the certificate**

```bash
cd <MIRANDA_DIR>
grep -cE '^(export )?MIRANDA_AUTH_CLIENT_TOKEN_MIRANDA[[:space:]]*=' <MIRANDA_AUTH_DIR>/.env   # must print 1
grep -cE '^(export )?MIRANDA_AUTH_CLIENT_TOKEN[[:space:]]*=' .env                              # must print 0 (else remove that line first)
[ -z "$(tail -c1 .env)" ] || echo >> .env      # .env must end with a newline before appending
grep -E '^(export )?MIRANDA_AUTH_CLIENT_TOKEN_MIRANDA[[:space:]]*=' <MIRANDA_AUTH_DIR>/.env \
  | sed -E 's/^(export )?MIRANDA_AUTH_CLIENT_TOKEN_MIRANDA[[:space:]]*=[[:space:]]*/MIRANDA_AUTH_CLIENT_TOKEN=/' >> .env
chmod 600 .env
[ "$(grep -c '^MIRANDA_AUTH_CLIENT_TOKEN=' .env)" = 1 ] && echo "token OK" || echo STOP
mkdir -p data/tls && install -m 644 <MIRANDA_AUTH_DIR>/data/tls/cert.pem data/tls/miranda-auth-cert.pem
openssl x509 -in data/tls/miranda-auth-cert.pem -outform DER | sha256sum    # optional: the value for auth.cert_sha256
```
Expected: `1`, `0`, `token OK`. The token never appears on a command line or in the terminal. The patterns accept `export KEY=…` and spaces around `=` (both forms Miranda's and miranda-auth's `.env` loaders accept); the new line is written in the plain `KEY=value` form.

- [ ] **Step 9: Switch Miranda's config**

Add the `auth:` section to `<MIRANDA_DIR>/config/config.yaml` (the file with Miranda's top-level settings). `storage:` and `web_ui:` already exist somewhere under `<MIRANDA_DIR>/config/`: find them with `grep -rn -E '^(storage|web_ui):' <MIRANDA_DIR>/config/` and change the keys below in that file, never in a second `storage:` or `web_ui:` section:

```yaml
auth:
  mode: remote
  url: "https://<AUTH_HOST>:8795"
  token_env: MIRANDA_AUTH_CLIENT_TOKEN
  ca_cert: "./data/tls/miranda-auth-cert.pem"
  cert_sha256: ""            # or the value from Step 8
storage:
  # The live copies are miranda-auth's now; Miranda never opens these in
  # remote mode, its backup snapshots them (decision D8).
  keyring_sqlite_path: "<MIRANDA_AUTH_DIR>/data/keyring.db"
  webauthn_sqlite_path: "<MIRANDA_AUTH_DIR>/data/webauthn.db"
web_ui:
  cookie_secure: true        # production is behind TLS
```
Remove every `password_hash:` line from Miranda's `users:` (Step 4 kept them). Leave the `webauthn:` section for now; remote mode ignores it, and Task 13b deletes it (and re-checks that no `password_hash` is left) once Part 2 is approved. Use absolute paths for `<MIRANDA_AUTH_DIR>` (`~` is not expanded in YAML). Check the two paths: `ls -l <MIRANDA_AUTH_DIR>/data/keyring.db <MIRANDA_AUTH_DIR>/data/webauthn.db` lists both (a typo would make the backup skip the file without a word; Miranda also warns at start-up, Step 10). Then check which value is in effect (Miranda loads every `*.yaml` under `config/` in name order, a later file overriding an earlier one; with no line at all the defaults `./data/keyring.db` and `./data/webauthn.db` apply):
```bash
grep -rn -E '^[[:space:]]*(keyring|webauthn)_sqlite_path:' <MIRANDA_DIR>/config/
```
Expected: exactly the two lines above, both under `<MIRANDA_AUTH_DIR>/data/`. A path left at Miranda's own `./data/…` is the one mistake nothing else reports: those files exist (so no start-up warning) and the backup archives them (so `tar tzf` still counts 2), but they are the stale pre-cutover copies. Step 11 compares the archive with miranda-auth's live files to catch it.

Do **not** start Miranda in local mode after Step 10: from then on miranda-auth's copies are the live ones and Miranda's own `data/*.db` are a stale copy. (Before Step 10, nothing has written to miranda-auth's copies: see "Abort before Step 10" above.)

- [ ] **Step 10: Start Miranda**

```bash
since="$(date '+%Y-%m-%d %H:%M:%S')"
systemctl --user start miranda
sleep 10
journalctl --user -u miranda --since "$since" --no-pager | grep -E 'auth|msg=fatal'
```
Expected: one line containing `auth: using miranda-auth` (in full `level=INFO msg="auth: using miranda-auth" url=https://<AUTH_HOST>:8795 cert_pinned=false`, `cert_pinned=true` if Step 9 set `cert_sha256`); search for that text, not for the whole line. **None** of these may appear:
- `msg=fatal`
- `unknown to the auth service`
- `password_hash is ignored`
- `could not list the auth service's users`
- `session check failed`
- `the database file this setting names does not exist`
- `the database file this setting names cannot be read`
- `level=ERROR msg="authclient: miranda-auth refused Miranda's request` (a wrong client token, or the `miranda` client without `key_release`)

What a failure looks like (all from the same `journalctl … --since "$since"`):

| Cause | Miranda | Line |
|---|---|---|
| `MIRANDA_AUTH_CLIENT_TOKEN` missing or empty in `<MIRANDA_DIR>/.env` (Step 8) | exits at start-up | `level=ERROR msg=fatal error="main: auth.mode remote: environment variable MIRANDA_AUTH_CLIENT_TOKEN (auth.token_env) is empty"` |
| `auth.ca_cert` names no file (Step 8's `install` skipped, a typo) | exits at start-up | `level=ERROR msg=fatal error="main: auth.ca_cert: open ./data/tls/miranda-auth-cert.pem: no such file or directory"` |
| `auth.ca_cert` holds no PEM certificate | exits at start-up | `level=ERROR msg=fatal error="main: auth.mode remote: authclient: ca_cert holds no PEM certificate"` |
| a PEM certificate that is not miranda-auth's current one (regenerated since Step 8), a wrong `cert_sha256`, or miranda-auth not running | starts | `level=WARN msg="auth: could not list the auth service's users; skipping the users check"`; every page answers `502`, the login page says the auth service is unavailable |
| a wrong client token | starts | `level=ERROR msg="authclient: miranda-auth refused Miranda's request; …" … code=UNAUTHORIZED_CLIENT`, then the same users-check `WARN`; pages `502` |
| the `miranda` client without `key_release` | starts | the same `ERROR` line with `code=FORBIDDEN` at the first key lookup or profile passkey call; encrypted tool calls fail |
| a storage path that names no file, or one Miranda's user cannot read | starts | `level=WARN msg="auth: the database file this setting names does not exist, …"` or `… cannot be read, …` with `setting=storage.…_sqlite_path` |

Fix the cause, then `systemctl --user restart miranda` and check again with a new `since`.

- [ ] **Step 11: Smoke checks**

From a browser on `https://<MIRANDA_HOST>`:
1. A wrong password → the wrong-password message. The right one → the dashboard.
2. Passkey login (the biometric button), on a device whose passkey has PRF.
3. An encrypted diary tool call from the web UI ("add a diary entry …") works.
4. The same from Telegram (after the web login of that user).
5. The Logs screen streams (the `/ws/logs` WebSocket).
6. Profile: add a passkey (the PRF probe succeeds), then delete it.
7. Log out and in again.
8. Google Calendar (regression; it doesn't use miranda-auth).
9. **Every origin in `allowed_origins`** (Step 6), one by one: open the login page from that origin and do a passkey login (begin and finish), then, logged in from that origin, Profile → add a passkey (and delete it again). An origin missing from `clients.miranda.allowed_origins` (or from miranda-auth's `webauthn.rp_origins`) is refused with `403`, and where that shows differs:
   - **Login page:** only the generic "Не удалось войти по биометрии. Попробуйте пароль." (`login_biometric_error`), the same text as any failed passkey login. The reason is in the browser's DevTools (Network → `login/finish` → `403`, body `login failed: this passkey ceremony ran on an origin this client may not use`) and in Miranda's log: `journalctl --user -u miranda --since "-10 min" --no-pager | grep 'discoverable login failed'` (its `error=` names the origin refusal).
   - **Profile → add a passkey:** "С этого адреса нельзя добавить ключ доступа." (`profile_passkey_origin_not_allowed`), the only screen that names it; the session stays logged in.

   Fix Step 6, restart miranda-auth (everyone logs in again), repeat.

Then on the host:
```bash
journalctl --user -u miranda -u miranda-auth --since "-30 min" --no-pager | grep -c -e 'Bearer' -e 'session_token=' -e 'key_hex'
```
Expected: `0`.

**The backup holds miranda-auth's live keyring (mandatory).** Run this while the passkey added in item 6 still exists (add it, run the block, then delete it): a new passkey changes both of miranda-auth's databases (a credential and a key slot), so its live files then differ from Miranda's stale pre-cutover copies in `<MIRANDA_DIR>/data/`, and the comparison below can tell which ones were archived. Nobody should log in while it runs (a passkey login updates `webauthn.db`).
```bash
cd <MIRANDA_DIR>
grep -rn -E '^[[:space:]]*(keyring|webauthn)_sqlite_path:' config/      # the effective paths (Step 9)
./miranda backup          # one backup cycle now (uses backup.dir even if backup.enabled is false)
a="$(ls -t <BACKUP_DIR>/miranda-*.tar.gz | head -1)"; echo "$a"
tar tzf "$a" | grep -cE '(^|/)(keyring|webauthn)\.db$'                   # must print 2
t="$(mktemp -d)"; tar xzf "$a" -C "$t" --wildcards '*keyring.db' '*webauthn.db'
for f in keyring webauthn; do
  m="$(find "$t" -name "$f.db" | head -1)"
  echo "$f archive: $(sqlite3 -readonly "$m" .dump | sha256sum | cut -c1-16)"
  echo "$f live:    $(sqlite3 -readonly <MIRANDA_AUTH_DIR>/data/$f.db .dump | sha256sum | cut -c1-16)"
  echo "$f stale:   $(sqlite3 -readonly <MIRANDA_DIR>/data/$f.db .dump | sha256sum | cut -c1-16)"
done
rm -rf "$t"
```
Expected: the two `_sqlite_path` lines under `<MIRANDA_AUTH_DIR>/data/`; a finished backup run; **`2`**; and for each database `archive` equal to `live` and different from `stale`. `2` with `archive` equal to `stale` means a path still names Miranda's own `./data/…` file (or no line set it): the archive holds the pre-cutover copies, not the keyring miranda-auth is changing; fix Step 9 and run the block again. Anything but `2` means a path names no file. (`<BACKUP_DIR>` is Miranda's `backup.dir`. The `.dump` text is compared, not the files' bytes: the backup writes a fresh `VACUUM INTO` copy.) The backup's `VACUUM INTO` opens miranda-auth's live databases read-write with `busy_timeout` 5000 ms; at these sizes it holds them for milliseconds, harmless to miranda-auth (decision D8).

- [ ] **Step 12: What the restart did to unlocked keys**

Every key is locked now: miranda-auth was restarted (Step 7) and Miranda's in-memory keys went with its stop. Each user must log in to Miranda's web UI once (password, or a passkey with PRF). Until then their encrypted tool calls from every channel run without a key, exactly like today's locked key. With `keys.lock_on_expiry: false` a key then stays unlocked until the logout that ends that user's last key-bearing session or the next **miranda-auth** restart. After a user's key-bearing sessions have expired and the reaper has removed them, no logout can lock that key any more: it stays unlocked until a miranda-auth restart, or a new login followed by a logout (as miranda-auth's `config.yaml.dist` describes). A Miranda restart (any later deploy) no longer locks anything. miranda-auth's `deploy.sh` asks for confirmation before restarting for this reason.

- [ ] **Step 13: Rollback (Part 1 only: the config flip)**

Possible until Part 2 is deployed (after that: Task 13a Step 3). It copies miranda-auth's **current** databases back, so passkeys and slots added after the cutover survive (Plan A README, Rollback). Stop miranda-auth first and keep it stopped, so nothing writes to its copies after they were copied:

```bash
systemctl --user stop miranda miranda-auth
ts2="$(date +%Y%m%d-%H%M%S)"
mkdir -m 700 ~/before-rollback-"$ts2"
cp -p <MIRANDA_DIR>/data/keyring.db* <MIRANDA_DIR>/data/webauthn.db* ~/before-rollback-"$ts2"/
cp -rp <MIRANDA_DIR>/config ~/before-rollback-"$ts2"/miranda-config     # the remote-mode config, for the merge below
(
set -e
M=<MIRANDA_DIR>/data; A=<MIRANDA_AUTH_DIR>/data
for f in keyring.db webauthn.db; do
  [ -f "$A/$f" ] || { echo "STOP: $A/$f is missing"; exit 1; }
done
rm -f "$M/keyring.db-journal" "$M/webauthn.db-journal"
for f in keyring.db webauthn.db keyring.db-journal webauthn.db-journal; do
  if [ -f "$A/$f" ]; then install -m 600 "$A/$f" "$M/"; fi
done
for f in keyring.db webauthn.db keyring.db-journal webauthn.db-journal; do
  if [ -f "$A/$f" ]; then cmp "$A/$f" "$M/$f" || { echo "STOP: $f differs"; exit 1; }; fi
done
[ "$(sqlite3 "$M/keyring.db" 'PRAGMA integrity_check')" = ok ] || { echo "STOP: keyring.db integrity"; exit 1; }
[ "$(sqlite3 "$M/webauthn.db" 'PRAGMA integrity_check')" = ok ] || { echo "STOP: webauthn.db integrity"; exit 1; }
echo "DATABASES OK"
)
rm -rf <MIRANDA_DIR>/config && cp -rp ~/precutover-<ts>/miranda-config <MIRANDA_DIR>/config
grep -rn 'mode: remote' <MIRANDA_DIR>/config/        # expect no output
```
The config is replaced as a whole directory (`rm -rf` then `cp -rp`): copying into or over the existing directory would nest it (`config/miranda-config/`) or leave files the restore doesn't have. Expected: `DATABASES OK`, no `grep` output.

**What the restored config loses:** it is the config of the moment before the cutover. A password changed in miranda-auth after the cutover is **reverted** to the hash in that copy (the user logs in with the old password; copy the current `password_hash` from `<MIRANDA_AUTH_DIR>/config/config.yaml` into Miranda's `users:` to keep the new one), and every other edit made to Miranda's config since is dropped. Before starting Miranda, compare and re-apply what is still wanted:
```bash
diff -ru ~/precutover-<ts>/miranda-config ~/before-rollback-"$ts2"/miranda-config
```
Re-apply every difference except the cutover's own (`auth:`, the two `storage.*_sqlite_path` lines, the removed `password_hash` lines, `web_ui.cookie_secure` if it was set for the cutover). If Task 13b already ran, `~/pre-phase5-config-<ts3>` shows what it deleted; the same rule applies (the deleted keys come back from the pre-cutover copy).

Then start Miranda only and check, **before** disabling miranda-auth:
```bash
since="$(date '+%Y-%m-%d %H:%M:%S')"
systemctl --user start miranda
sleep 10
journalctl --user -u miranda --since "$since" --no-pager | grep -c 'auth: using miranda-auth'   # expect 0
journalctl --user -u miranda --since "$since" --no-pager | grep -c 'msg=fatal'                  # expect 0
```
(`--since`, not `-n 50`: the remote-mode runs before the rollback logged that line too) and a password login in the browser works. Only then: `systemctl --user disable miranda-auth` (it is already stopped; this keeps it from starting and diverging again).

**Point of no return and retention.** Until Part 2 is deployed (Task 18 Step 5) the rollback above works. After that, local mode exists only in the release tagged in Task 13a (rollback: Task 13a Step 3). Irreversible once done: deleting `~/precutover-<ts>` (the only local-mode config with the users' `password_hash` and `webauthn:`), deleting `<MIRANDA_DIR>/miranda.last-local-auth` or the `miranda-last-local-auth` tag, and Task 18 Step 7's removal of Miranda's stale `data/keyring.db`/`webauthn.db`. None of them happens before the owner signs off Part 2 in production (Task 18 Step 7).

- [ ] **Step 14: STOP — the gate**

The owner uses Miranda in remote mode and confirms, in writing, that Part 2 may start. **Executing agents do not start Task 13a without that confirmation.** (Done: the confirmation was given and Task 13a ran on 2026-12-12.)

---

# Part 2 — Phase 5: remove the local implementation (Tasks 13a–18)

> **GATED (historical: the gate was passed and Part 2 is executed and deployed, 2026-12-12).** Start only after the owner's explicit confirmation (Task 12 Step 14). After Task 18 is deployed, `auth.mode: local` no longer exists; the only way back is Task 13a Step 3: copying the databases back, restoring the pre-cutover config backup and redeploying the release tagged in Task 13a. Say so to the owner before merging.

Task 13 has two parts: **13a** (the rollback anchor: tag, binary copy, rollback notes; blocks Task 17) and **13b** (the owner deletes the local-auth keys from the production config; blocks Task 18 Step 5). Tasks 14 and 15 need only 13a; they delete nothing.

### Task 13a: Tag the last local-capable release

**Dependencies:** the gate.

- [ ] **Step 1: Tag the commit that is deployed (Part 1 on `master`)**

```bash
git switch master && git pull
git log -1 --format='%H %s'          # the commit deployed in Task 12 Step 2
git tag -a miranda-last-local-auth -m "Last Miranda release with auth.mode local (Plan C Part 1); rollback target for Phase 5"
git push origin miranda-last-local-auth   # the owner pushes
```
If `master` moved on after the deploy, tag the deployed commit explicitly (`git tag -a miranda-last-local-auth <commit> -m …`).

- [ ] **Step 2: Keep the deployed binary on the host**

```bash
cp -p <MIRANDA_DIR>/miranda <MIRANDA_DIR>/miranda.last-local-auth
```
Keep it (and the tag) until the owner signs off Part 2 (Task 18 Step 7), and do not delete them afterwards either: they are the only rollback target.

- [ ] **Step 3: Write the rollback down where the owner will look**

Rollback after Part 2 (no config flip any more). The order matters: `scripts/deploy.sh` restarts Miranda unconditionally, so the databases and the config are put back **before** the deploy, and the deploy is the last step.

1. Stop both, miranda-auth first and for good (nothing may write to its copies after they are copied): `systemctl --user stop miranda-auth miranda`.
2. Copy miranda-auth's current databases back into `<MIRANDA_DIR>/data/`: the whole block of Task 12 Step 13 from `ts2=…` through `echo "DATABASES OK"` (safety copy of Miranda's stale files and the current config into `~/before-rollback-<ts2>`, the `set -e` subshell with its missing-file stop, journal removal, `install -m 600`, `cmp` and `integrity_check`). Expected: `DATABASES OK`.
3. Restore the config exactly: `rm -rf <MIRANDA_DIR>/config && cp -rp ~/precutover-<ts>/miranda-config <MIRANDA_DIR>/config`, then `grep -rn 'mode: remote' <MIRANDA_DIR>/config/` prints nothing. It brings back `auth.mode: local`, `password_hash`, `webauthn:` and Miranda's own storage paths; it **reverts** passwords changed since the cutover and drops later config edits: diff and re-apply as Task 12 Step 13 says (against `~/before-rollback-<ts2>/miranda-config`, and `~/pre-phase5-config-<ts3>` from Task 13b).
4. Put the local-capable binary back. Primary: (local) `git switch --detach miranda-last-local-auth && ./scripts/deploy.sh` (it builds, installs, grants `cap_net_bind_service` with `setcap` and restarts Miranda, now with the restored config). Fallback without a build machine: `cp -p <MIRANDA_DIR>/miranda.last-local-auth <MIRANDA_DIR>/miranda && sudo -n setcap 'cap_net_bind_service=+ep' <MIRANDA_DIR>/miranda && systemctl --user start miranda` (`cp` drops the file capability, so `setcap` again, as `deploy.sh` does).
5. Check before disabling miranda-auth, reading only the run step 4 started (note `since="$(date '+%Y-%m-%d %H:%M:%S')"` just before step 4): `journalctl --user -u miranda --since "$since" --no-pager | grep -c 'auth: using miranda-auth'` prints `0`, no `auth.mode local was removed` and no `msg=fatal` line, and a password login works. Then `systemctl --user disable miranda-auth`.

`config: auth.mode local was removed … redeploy the release tagged miranda-last-local-auth` in Miranda's journal means step 4 was skipped (the Part 2 binary is still running).

### Task 13b: Delete the local-auth keys from the production config (the owner, on the host)

**Dependencies:** Task 13a. **Blocks:** Task 18 Step 5 (the Part 2 deploy).

Owner decision 7: the keys Part 2 removes from the code (`users[].password_hash`, the `webauthn:` section) are removed from the production config too, not just ignored. Do it now, with the Part 1 binary still running in remote mode (it already ignores both), so a mistake shows up before Part 2 is deployed. The rollback (Task 13a Step 3) restores the pre-cutover config, which still has them.

- [ ] **Step 1: Back up the config directory**

```bash
ts3="$(date +%Y%m%d-%H%M%S)"; echo "$ts3"
cp -rp <MIRANDA_DIR>/config ~/pre-phase5-config-"$ts3"
chmod -R go-rwx ~/pre-phase5-config-"$ts3"
grep -rn -E 'password_hash|^webauthn:' <MIRANDA_DIR>/config/    # what is about to go
```

- [ ] **Step 2: Delete the keys**

1. In the file that holds Miranda's `users:` (under `<MIRANDA_DIR>/config/`), delete every `password_hash:` line (Task 12 Step 9 should already have; delete any that are left). Keep every other user field.
2. Delete the whole `webauthn:` section (the key and its indented block) from whichever file has it. If it lives in a file of its own holding nothing else, delete that file. Do **not** touch `storage.webauthn_sqlite_path` or `storage.keyring_sqlite_path` (decision D8: Miranda's backup snapshots miranda-auth's databases through them) or the `auth:` section.

- [ ] **Step 3: Check and restart**

```bash
grep -rn -E 'password_hash|^webauthn:|^[[:space:]]+rp_(id|origins|display_name):' <MIRANDA_DIR>/config/    # expect no output
since="$(date '+%Y-%m-%d %H:%M:%S')"
systemctl --user restart miranda
sleep 10
journalctl --user -u miranda --since "$since" --no-pager | grep -i -e 'auth' -e fatal -e 'config:'
```
Expected: one line containing `auth: using miranda-auth`; none of Task 12 Step 10's "must not appear" lines, and no `config:` parse error. A Miranda restart locks no key (R2), so a password login and an encrypted diary call from Telegram work right away (Task 12 Step 11, items 1 and 4).

If Miranda does not come back: `rm -rf <MIRANDA_DIR>/config && cp -rp ~/pre-phase5-config-<ts3> <MIRANDA_DIR>/config` and restart it; nothing else changed.

- [ ] **Step 4: The backup still holds the keyring (mandatory)**

```bash
cd <MIRANDA_DIR>
grep -rn -E '^[[:space:]]*(keyring|webauthn)_sqlite_path:' config/    # both under <MIRANDA_AUTH_DIR>/data/
./miranda backup
tar tzf "$(ls -t <BACKUP_DIR>/miranda-*.tar.gz | head -1)" | grep -cE '(^|/)(keyring|webauthn)\.db$'    # must print 2
```


### Task 14: Copy the AES-GCM helpers into `internal/oauth2`

**Files:**
- Create: `internal/oauth2/crypto.go`, `internal/oauth2/crypto_test.go`, `internal/oauth2/crypto_compat_test.go`
- Modify: `internal/oauth2/store.go`

**Dependencies:** Task 13a (Task 14 adds no deletion)

`internal/oauth2` is the only production user of `internal/keyring` outside the auth code: `keyring.Wrap/Unwrap` encrypt the OAuth tokens under the server-held key (§3: "Phase 5 must not delete them"). They are copied, byte-for-byte the same AES-256-GCM layout, so `data/oauth.db` keeps opening. `crypto_compat_test.go` proves that against `internal/keyring` and is deleted with it in Task 17.

- [ ] **Step 1: Write the failing tests**

`internal/oauth2/crypto_test.go`:

```go
package oauth2

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWrapUnwrap_RoundTrips(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	aad := tokenAAD("alex", "google_calendar", "access")

	ciphertext, nonce, err := wrap(key, []byte("access-token"), aad)
	require.NoError(t, err)
	got, err := unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("access-token"), got)
}

func TestUnwrap_FailsOnWrongKeyOrSplicedAAD(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	aad := tokenAAD("alex", "google_calendar", "access")
	ciphertext, nonce, err := wrap(key, []byte("access-token"), aad)
	require.NoError(t, err)

	_, err = unwrap(bytes.Repeat([]byte{2}, 32), ciphertext, nonce, aad)
	require.Error(t, err)
	_, err = unwrap(key, ciphertext, nonce, tokenAAD("anna", "google_calendar", "access"))
	require.Error(t, err)
	_, err = unwrap(key, ciphertext, nonce, tokenAAD("alex", "google_calendar", "refresh"))
	require.Error(t, err)
}
```

`internal/oauth2/crypto_compat_test.go`:

```go
package oauth2

// Removed in Task 17 together with internal/keyring: proves the copy in
// crypto.go reads and writes exactly what keyring.Wrap/Unwrap did, so
// tokens already in data/oauth.db keep opening after the switch.

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/keyring"
)

func TestCrypto_CompatibleWithKeyring(t *testing.T) {
	key := bytes.Repeat([]byte{3}, 32)
	aad := tokenAAD("alex", "google_calendar", "refresh")

	ciphertext, nonce, err := keyring.Wrap(key, []byte("refresh-token"), aad)
	require.NoError(t, err)
	got, err := unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("refresh-token"), got)

	ciphertext, nonce, err = wrap(key, []byte("refresh-token"), aad)
	require.NoError(t, err)
	got, err = keyring.Unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("refresh-token"), got)
}
```

- [ ] **Step 2: Run them and watch them fail**

Run: `go test ./internal/oauth2/`
Expected: the build fails: `undefined: wrap`, `undefined: unwrap`.

- [ ] **Step 3: Implement**

`internal/oauth2/crypto.go`:

```go
package oauth2

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
)

// wrap encrypts plaintext under key (the server-held 32-byte master key)
// with AES-256-GCM and a fresh random nonce, returning the ciphertext (GCM
// tag appended) and the nonce. aad binds the ciphertext to its row (see
// tokenAAD), so a row spliced into another's identity fails to open.
//
// A copy of internal/keyring's wrap, made when the keyring moved to
// miranda-auth (extraction plan §3): the stored format is byte-for-byte the
// same, so data/oauth.db written before the move still opens.
func wrap(key, plaintext, aad []byte) (ciphertext, nonce []byte, err error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("oauth2: generate nonce: %w", err)
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nonce, nil
}

// unwrap reverses wrap. It fails (tag mismatch) unless key, ciphertext,
// nonce and aad all match what wrap produced together.
func unwrap(key, ciphertext, nonce, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("oauth2: unwrap: %w", err)
	}
	return plaintext, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("oauth2: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("oauth2: new gcm: %w", err)
	}
	return gcm, nil
}
```

~~~diff
diff --git a/internal/oauth2/store.go b/internal/oauth2/store.go
--- a/internal/oauth2/store.go
+++ b/internal/oauth2/store.go
@@ -9,8 +9,6 @@ import (
 	"time"
 
 	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
-
-	"github.com/archer-developer/miranda/internal/keyring"
 )
 
 // Token is one user's decrypted OAuth2 state for one provider — never
@@ -102,14 +100,14 @@ func tokenAAD(username, provider, field string) []byte {
 // it (see client.go's RefreshAccessToken doc comment); callers merge the
 // old value in before calling PutToken, which persists whatever it's given.
 func (s *Store) PutToken(ctx context.Context, masterKey []byte, t Token) error {
-	accessEnc, accessNonce, err := keyring.Wrap(masterKey, []byte(t.AccessToken), tokenAAD(t.Username, t.Provider, "access"))
+	accessEnc, accessNonce, err := wrap(masterKey, []byte(t.AccessToken), tokenAAD(t.Username, t.Provider, "access"))
 	if err != nil {
 		return fmt.Errorf("oauth2: wrap access token: %w", err)
 	}
 
 	var refreshEnc, refreshNonce any
 	if t.RefreshToken != "" {
-		enc, nonce, err := keyring.Wrap(masterKey, []byte(t.RefreshToken), tokenAAD(t.Username, t.Provider, "refresh"))
+		enc, nonce, err := wrap(masterKey, []byte(t.RefreshToken), tokenAAD(t.Username, t.Provider, "refresh"))
 		if err != nil {
 			return fmt.Errorf("oauth2: wrap refresh token: %w", err)
 		}
@@ -199,14 +197,14 @@ func (s *Store) ListDueForRefresh(ctx context.Context, masterKey []byte, margin
 // empty one, which never happens by construction but is handled the same
 // way for safety.
 func (s *Store) decodeToken(username, provider string, accessEnc, accessNonce, refreshEnc, refreshNonce []byte, refreshValid bool, scope, expiry string, masterKey []byte) (Token, error) {
-	accessPlain, err := keyring.Unwrap(masterKey, accessEnc, accessNonce, tokenAAD(username, provider, "access"))
+	accessPlain, err := unwrap(masterKey, accessEnc, accessNonce, tokenAAD(username, provider, "access"))
 	if err != nil {
 		return Token{}, fmt.Errorf("oauth2: unwrap access token for %s/%s: %w", username, provider, err)
 	}
 
 	var refreshPlain []byte
 	if refreshValid {
-		refreshPlain, err = keyring.Unwrap(masterKey, refreshEnc, refreshNonce, tokenAAD(username, provider, "refresh"))
+		refreshPlain, err = unwrap(masterKey, refreshEnc, refreshNonce, tokenAAD(username, provider, "refresh"))
 		if err != nil {
 			return Token{}, fmt.Errorf("oauth2: unwrap refresh token for %s/%s: %w", username, provider, err)
 		}
~~~

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/oauth2/ -race`
Expected: `ok` (the existing store tests read and write through the copy).

- [ ] **Step 5: Gate**

Run: `make check` and `go mod tidy -diff`
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every `go test ./... -race` package is `ok`, `go mod tidy -diff` prints nothing.

- [ ] **Step 6: Commit**

```bash
git add internal/oauth2
git commit -m "Copy the AES-GCM helpers into oauth2" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 15: Characterization tests onto the remote implementation

**Files:**
- Modify: `internal/webui/characterization_test.go`, `internal/webui/characterization_passkeys_test.go`, `internal/httpapi/characterization_test.go`, `internal/httpapi/testhelpers_test.go`, `internal/httpapi/server_test.go`, `internal/httpapi/server_ws_chat_test.go`, `internal/httpapi/upload_download_test.go`, `internal/agent_loop/characterization_keys_test.go`, `internal/agent_loop/agent_loop_keyring_test.go`, `internal/authclient/authtest/authtest.go`, `internal/authclient/authtest/routes.go`, `internal/authclient/authtest/binary.go`

**Dependencies:** Task 13a (parallel with Task 14; adds no deletion)

Plan B's characterization discipline carries over: the suites keep their tests and change their stack, and every assertion that changes is listed with its reason.

- **Web UI** (`characterization_test.go`, `characterization_passkeys_test.go`): `newCharStack` now starts the **real** miranda-auth (`authtest.StartBinary`, users `alex` and `ghost`, passkeys on unless `passkeys=false`, the given session TTL) and builds the handler on an `authclient.Client`. The helpers that reached into the old stores become API calls: `s.sessions.Create("alex")` → `s.session(t, "alex", charPassword)` (a password login through the client), `s.sessions.Validate` → `s.client.Validate`/`s.valid`, `s.keyUnlocked` → `GET /v1/keys`, the passkey user handle comes from the creation options instead of `webauthn.Store`. These tests run under `make test-integration` and skip under `make test`.
- **httpapi**: `session.NewStore(ttl)` → `newAuthServer(t, ttl)` (authtest, whose `Create` now accepts any username, as the session store did), `localSessions(store)` → `sessionsOf(t, s)` (an `authclient.Client`). No assertion changes.
- **agent_loop**: `TestChar_KeyIsReadAtCallTime` runs on an `authclient.Client` against authtest (a password login unlocks, `Logout` locks); `agent_loop_keyring_test.go` swaps the SQLite keyring for an in-memory `KeyProvider` (`memKeys`). No assertion changes.

Assertions that change (all pinned the deleted stack's own rules; the new values are miranda-auth's):

| Test | Before (in-process, Plan B edge) | Now (miranda-auth) |
|---|---|---|
| `TestChar_Session_ExpiredCookieIsRejected` | TTL `-1s` (born expired) | TTL `1s` and a 1.1 s wait (miranda-auth refuses a non-positive `session_ttl`); same assertions |
| `TestChar_Logout_OfOneSessionLocksKeyForAll` → `TestChar_Logout_LocksKeyOnlyWithTheLastSession` | E1: any logout locks the key | the other live session keeps it unlocked; logging that one out locks it |
| `TestChar_Logout_AfterExpiryLeavesKeyUnlocked` → `TestChar_Logout_AfterExpiryLocksTheKey` | E2: logging out an expired session leaves the key unlocked | expiry alone still never locks (`lock_on_expiry: false`), but miranda-auth keeps the expired session until its reaper (every minute) and its logout ends the last key-bearing session: locked. Only a session the reaper has already removed locks nothing (its token is unknown, the logout is a no-op); the test logs out 0.1 s after expiry, well before the reaper. The extraction plan §4.3 now says the same (owner decision 6). |
| `TestChar_PasskeyLogin_BeginShapeAndFinishIssuesCookie` | a session made without unlocking | a password login unlocks, so the test logs that session out before the passkey login; "no PRF unlocks nothing" unchanged |
| `TestChar_PasskeyLogin_Failures` | E6: `{"ceremonyId":"nope"}` → `401` | `400` (`BAD_CREDENTIAL`: no `clientDataJSON` to check the origin of); a reused ceremony is still `401` |
| `TestChar_PasskeyProbe` | E7: unknown credential → `500` | `404` (`UNKNOWN_CREDENTIAL`, Task 7) |
| `TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot` → `TestChar_PasskeyDelete_RemovesCredential` | counted keyring slots in SQLite | slots are miranda-auth's (slot first, `LAST_KEY_SLOT` guard; pinned by its own tests); now asserts the passkey is gone from the list and no longer logs in |
| `TestChar_PasskeyLogin_WithPRFUnlocksKey` | also read the slot row | the row check is dropped; the outcome (a PRF login unlocks the key after a logout locked it) proves the slot |

- [ ] **Step 1: Let authtest stand in for the session store and configure the TTL**

~~~diff
diff --git a/internal/authclient/authtest/authtest.go b/internal/authclient/authtest/authtest.go
--- a/internal/authclient/authtest/authtest.go
+++ b/internal/authclient/authtest/authtest.go
@@ -196,12 +196,18 @@ func (s *Server) Calls(method, path string) int {
 }
 
 // Create starts a session for username directly, without a login and
-// without unlocking anything (like internal/session.Store.Create).
+// without unlocking anything, as the removed internal/session.Store.Create
+// did. An unknown username is added as a user without a password, so
+// tests can make sessions for users Miranda's registry doesn't know.
 func (s *Server) Create(username string) (string, error) {
+	if username == "" {
+		return "", errors.New("authtest: empty username")
+	}
 	s.mu.Lock()
 	defer s.mu.Unlock()
 	if _, ok := s.users[username]; !ok {
-		return "", errors.New("authtest: unknown user " + username)
+		s.order = append(s.order, username)
+		s.users[username] = &user{key: make([]byte, 32)}
 	}
 	return s.createLocked(username, false), nil
 }
diff --git a/internal/authclient/authtest/binary.go b/internal/authclient/authtest/binary.go
--- a/internal/authclient/authtest/binary.go
+++ b/internal/authclient/authtest/binary.go
@@ -33,7 +33,7 @@ type BinaryUser struct {
 }
 
 // BinaryConfig is the part of miranda-auth's config a test chooses. The
-// rest is production's: TLS on, keys.lock_on_expiry false, a 1 h session.
+// rest is production's: TLS on, keys.lock_on_expiry false.
 type BinaryConfig struct {
 	Users []BinaryUser
 	// RPID and RPOrigins configure passkeys (webauthn.enabled when RPID
@@ -44,6 +44,8 @@ type BinaryConfig struct {
 	AllowedOrigins []string
 	// MaxFailures is login_rate_limit.max_failures (default 5).
 	MaxFailures int
+	// SessionTTL is session_ttl (default 1 h).
+	SessionTTL time.Duration
 }
 
 // Binary is a running miranda-auth process with the "miranda" client
@@ -215,7 +217,11 @@ func binaryConfigYAML(t testing.TB, cfg BinaryConfig, dir string, port int) stri
 	if cfg.RPID != "" {
 		fmt.Fprintf(&b, "webauthn: {enabled: true, rp_id: %q, rp_display_name: \"Miranda Test\", rp_origins: %s}\n", cfg.RPID, yamlList(cfg.RPOrigins))
 	}
-	b.WriteString("session_ttl: \"1h\"\nsession_reaper_interval: \"1m\"\nkeys: {lock_on_expiry: false}\n")
+	ttl := cfg.SessionTTL
+	if ttl == 0 {
+		ttl = time.Hour
+	}
+	fmt.Fprintf(&b, "session_ttl: %q\nsession_reaper_interval: \"1m\"\nkeys: {lock_on_expiry: false}\n", ttl.String())
 	fmt.Fprintf(&b, "login_rate_limit: {max_failures: %d, window: \"15m\", per_client_global_max: 10}\n", maxFailures)
 	fmt.Fprintf(&b, "clients:\n  - {id: miranda, token_env: IT_TOKEN_MIRANDA, allowed_origins: %s, key_release: true}\n", yamlList(allowed))
 	b.WriteString("users:\n")
diff --git a/internal/authclient/authtest/routes.go b/internal/authclient/authtest/routes.go
--- a/internal/authclient/authtest/routes.go
+++ b/internal/authclient/authtest/routes.go
@@ -95,7 +95,7 @@ var routes = map[string]route{
 		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
 			in := req.(*passwordLogin)
 			u, ok := s.users[in.Username]
-			if !ok || u.password != in.Password {
+			if !ok || u.password == "" || u.password != in.Password {
 				writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
 				return
 			}
~~~

- [ ] **Step 2: Rewire the web UI characterization tests**

~~~diff
diff --git a/internal/webui/characterization_passkeys_test.go b/internal/webui/characterization_passkeys_test.go
--- a/internal/webui/characterization_passkeys_test.go
+++ b/internal/webui/characterization_passkeys_test.go
@@ -1,7 +1,8 @@
 package webui
 
-// Passkey characterization tests: real webauthn.Service ceremonies driven
-// by virtualwebauthn through the HTTP endpoints, pinning the browser-facing
+// Passkey characterization tests: real miranda-auth ceremonies (see
+// characterization_test.go) driven by virtualwebauthn through the HTTP
+// endpoints, pinning the browser-facing
 // JSON shapes and status codes. virtualwebauthn doesn't produce PRF output
 // itself, but PRF results are unsigned client-extension output, so withPRF
 // adds them to an assertion the way a PRF-capable browser reports them;
@@ -10,6 +11,7 @@ package webui
 
 import (
 	"bytes"
+	"context"
 	"encoding/base64"
 	"encoding/json"
 	"net/http"
@@ -21,8 +23,6 @@ import (
 
 	virtualwebauthn "github.com/descope/virtualwebauthn"
 	"github.com/stretchr/testify/require"
-
-	"github.com/archer-developer/miranda/internal/keyring"
 )
 
 var charRP = virtualwebauthn.RelyingParty{ID: charRPID, Name: "Miranda Test", Origin: charOrigin}
@@ -88,10 +88,9 @@ func (s *charStack) registerPasskey(t *testing.T, token string) *charPasskey {
 	opts, err := virtualwebauthn.ParseAttestationOptions(begin.Body.String())
 	require.NoError(t, err)
 
-	handle, ok, err := s.waStore.UserHandle(t.Context(), charRPID, "alex")
-	require.NoError(t, err)
-	require.True(t, ok)
-	authenticator := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{UserHandle: handle})
+	// The user handle comes from the creation options (user.id), as a
+	// browser takes it.
+	authenticator := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{UserHandle: []byte(opts.UserID)})
 	credential := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
 	attestation := virtualwebauthn.CreateAttestationResponse(charRP, authenticator, credential, *opts)
 
@@ -115,8 +114,7 @@ func (pk *charPasskey) id() string {
 
 func TestChar_PasskeyRegister_ShapesAndList(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 
 	empty := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
 	require.Equal(t, http.StatusOK, empty.Code)
@@ -143,8 +141,7 @@ func TestChar_PasskeyRegister_ShapesAndList(t *testing.T) {
 
 func TestChar_PasskeyRegister_FinishFailureIs400(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 
 	rec := s.post("/api/webauthn/register/finish", token, []byte(`{"nickname":"x"}`)) // no begin: no ceremony
 
@@ -167,10 +164,12 @@ func TestChar_PasskeyEndpoints_RequireSession(t *testing.T) {
 
 func TestChar_PasskeyLogin_BeginShapeAndFinishIssuesCookie(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 	pk := s.registerPasskey(t, token)
 	require.Equal(t, http.StatusOK, pk.finish.Code)
+	// Phase 5: the only way to a session is a login, and a password login
+	// unlocks the key; log it out so the key is locked again.
+	require.NoError(t, s.client.Logout(context.Background(), token))
 
 	begin := s.post("/api/webauthn/login/begin", "", nil)
 	require.Equal(t, http.StatusOK, begin.Code)
@@ -189,24 +188,26 @@ func TestChar_PasskeyLogin_BeginShapeAndFinishIssuesCookie(t *testing.T) {
 	require.Equal(t, "{\"redirect\":\"/\"}\n", finish.Body.String())
 	require.Regexp(t, sessionSetCookie, setCookie(finish, charCookie))
 	require.Equal(t, "miranda_lang=en; Path=/; Max-Age=31536000; SameSite=Lax", setCookie(finish, "miranda_lang"))
-	username, ok := s.sessions.Validate(sessionToken(t, finish))
-	require.True(t, ok)
-	require.Equal(t, "alex", username)
+	sess, err := s.client.Validate(context.Background(), sessionToken(t, finish))
+	require.NoError(t, err)
+	require.Equal(t, "alex", sess.User.Username)
 	require.False(t, s.keyUnlocked("alex"), "a passkey login without PRF output unlocks nothing")
 }
 
 func TestChar_PasskeyLogin_Failures(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 	pk := s.registerPasskey(t, token)
 
 	missing := s.post("/api/webauthn/login/finish", "", []byte(`{"id":"x"}`))
 	require.Equal(t, http.StatusBadRequest, missing.Code)
 	require.Equal(t, "missing ceremonyId\n", missing.Body.String())
 
+	// Edge E6, Phase 5: a body that is no assertion at all is miranda-auth's
+	// BAD_CREDENTIAL, a 400 (was 401); an unknown, expired or reused
+	// ceremony is still 401 (below).
 	unknown := s.post("/api/webauthn/login/finish", "", []byte(`{"ceremonyId":"nope"}`))
-	require.Equal(t, http.StatusUnauthorized, unknown.Code)
+	require.Equal(t, http.StatusBadRequest, unknown.Code)
 	require.True(t, strings.HasPrefix(unknown.Body.String(), "login failed: "), unknown.Body.String())
 
 	begin := s.post("/api/webauthn/login/begin", "", nil)
@@ -219,15 +220,15 @@ func TestChar_PasskeyLogin_Failures(t *testing.T) {
 	require.Equal(t, http.StatusUnauthorized, s.post("/api/webauthn/login/finish", "", body).Code, "a ceremony is single-use")
 }
 
-func TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot(t *testing.T) {
+// Phase 5: the key slot is miranda-auth's (slot first, then the credential;
+// LAST_KEY_SLOT for the last one — pinned by miranda-auth's own tests), so
+// this pins what the browser sees: the passkey is gone, and it no longer
+// logs in.
+func TestChar_PasskeyDelete_RemovesCredential(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
 	token := sessionToken(t, s.passwordLogin("alex", charPassword)) // unlocks the key: a password slot exists
 	pk := s.registerPasskey(t, token)
-	ctx := t.Context()
-	require.NoError(t, s.keyring.AddPasskeySlot(ctx, "alex", pk.credential.ID, bytes.Repeat([]byte{7}, 32)))
-	slots, err := s.krStore.CountSlots(ctx, "alex")
-	require.NoError(t, err)
-	require.Equal(t, 2, slots)
+	require.Equal(t, http.StatusOK, pk.finish.Code)
 
 	bad := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/!!", nil), token))
 	require.Equal(t, http.StatusBadRequest, bad.Code)
@@ -237,12 +238,14 @@ func TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot(t *testing.T) {
 	require.Equal(t, http.StatusNoContent, rec.Code)
 	list := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
 	require.Equal(t, "null\n", list.Body.String())
-	_, found, err := s.krStore.GetSlot(ctx, "alex", keyring.SlotTypeWebAuthn, pk.id())
-	require.NoError(t, err)
-	require.False(t, found, "the passkey's key slot goes with it")
-	slots, err = s.krStore.CountSlots(ctx, "alex")
-	require.NoError(t, err)
-	require.Equal(t, 1, slots, "the password slot stays")
+
+	begin := s.post("/api/webauthn/login/begin", "", nil)
+	var b struct {
+		CeremonyID string `json:"ceremonyId"`
+	}
+	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &b))
+	login := s.post("/api/webauthn/login/finish", "", withSibling(t, pk.assertion(t, begin.Body.String()), "ceremonyId", b.CeremonyID))
+	require.Equal(t, http.StatusUnauthorized, login.Code, "a deleted passkey no longer logs in")
 
 	again := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), nil), token))
 	require.Equal(t, http.StatusNoContent, again.Code, "deleting a missing credential is still 204")
@@ -250,8 +253,7 @@ func TestChar_PasskeyDelete_RemovesCredentialAndItsKeySlot(t *testing.T) {
 
 func TestChar_PasskeyProbe(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 	pk := s.registerPasskey(t, token)
 	probeReq := []byte(`{"credentialId":"` + pk.id() + `"}`)
 
@@ -259,8 +261,9 @@ func TestChar_PasskeyProbe(t *testing.T) {
 	require.Equal(t, http.StatusBadRequest, missing.Code)
 	require.Equal(t, "missing credentialId\n", missing.Body.String())
 
+	// Edge E7, Phase 5: miranda-auth's UNKNOWN_CREDENTIAL is a 404 (was 500).
 	unknown := s.post("/api/webauthn/register/probe-begin", token, []byte(`{"credentialId":"AQID"}`))
-	require.Equal(t, http.StatusInternalServerError, unknown.Code)
+	require.Equal(t, http.StatusNotFound, unknown.Code)
 
 	begin := s.post("/api/webauthn/register/probe-begin", token, probeReq)
 	require.Equal(t, http.StatusOK, begin.Code, begin.Body.String())
@@ -290,9 +293,6 @@ func TestChar_PasskeyLogin_WithPRFUnlocksKey(t *testing.T) {
 	probeFinish := s.post("/api/webauthn/register/probe-finish", token,
 		withSibling(t, withPRF(t, pk.assertion(t, probeBegin.Body.String()), prf), "credentialId", pk.id()))
 	require.Equal(t, http.StatusNoContent, probeFinish.Code, probeFinish.Body.String())
-	_, found, err := s.krStore.GetSlot(t.Context(), "alex", keyring.SlotTypeWebAuthn, pk.id())
-	require.NoError(t, err)
-	require.True(t, found, "the probe adds the passkey's key slot")
 
 	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))
 	require.False(t, s.keyUnlocked("alex"))
diff --git a/internal/webui/characterization_test.go b/internal/webui/characterization_test.go
--- a/internal/webui/characterization_test.go
+++ b/internal/webui/characterization_test.go
@@ -1,21 +1,24 @@
 package webui
 
 // Characterization tests for the web UI's auth behaviour, run over the real
-// stack: session.Store, users.Registry with bcrypt, keyring.Service on
-// SQLite and webauthn.Service driven by virtualwebauthn. They pin what a
-// browser observes today: cookie name and attributes, redirects, status
-// codes, JSON shapes, and the key's lock state.
+// miranda-auth (authtest.StartBinary, the binary built from the sibling
+// repository; skipped unless MIRANDA_AUTH_BIN is set — `make
+// test-integration`) through internal/authclient, as production's
+// auth.mode remote runs. They pin what a browser observes: cookie name and
+// attributes, redirects, status codes, JSON shapes, and the key's lock
+// state.
 //
-// Plan B (docs/plans/2026-12-11-miranda-auth-interfaces-plan.md in the
-// baby-terminal repo) rewires newCharStack only. Every assertion below must
-// keep passing unchanged; that is what makes the refactor provably
-// behaviour-preserving.
+// Plan B wrote them over Miranda's former in-process stack and rewired only
+// newCharStack. Plan C's Phase 5 moved them onto miranda-auth when that
+// stack was deleted; the assertions that pinned the old stack's own rules
+// (the behaviour edges E1, E5–E7 in the interfaces plan) now pin
+// miranda-auth's, each marked "Phase 5" where it changed.
 
 import (
+	"context"
 	"net/http"
 	"net/http/httptest"
 	"net/url"
-	"path/filepath"
 	"regexp"
 	"strings"
 	"testing"
@@ -23,12 +26,10 @@ import (
 
 	"github.com/stretchr/testify/require"
 
-	"github.com/archer-developer/miranda/internal/authlocal"
+	"github.com/archer-developer/miranda/internal/authclient"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/keyring"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
-	"github.com/archer-developer/miranda/internal/webauthn"
 )
 
 const (
@@ -38,6 +39,9 @@ const (
 	// charCookie is spelled out, not taken from a constant: renaming the
 	// cookie logs every user out, so it is part of the pinned behaviour.
 	charCookie = "miranda_session"
+	// charGhostPassword logs in "ghost", a user miranda-auth knows and
+	// Miranda's registry doesn't.
+	charGhostPassword = "ghost-pw"
 )
 
 // sessionSetCookie is the exact Set-Cookie line a login writes with a 1h
@@ -45,55 +49,37 @@ const (
 // attribute, SameSite=Lax.
 var sessionSetCookie = regexp.MustCompile(`^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`)
 
-// charStack is the real auth stack behind one Handler.
+// charStack is the web UI on a real miranda-auth.
 type charStack struct {
-	handler  http.Handler
-	sessions *session.Store
-	keyring  *keyring.Service
-	krStore  *keyring.Store
-	webauthn *webauthn.Service
-	waStore  *webauthn.Store
+	handler http.Handler
+	bin     *authtest.Binary
+	client  *authclient.Client
 }
 
-// newCharStack builds a Handler over the real stack with one user, "alex"
-// (password charPassword, language "en"). passkeys=false is
-// webauthn.enabled: false.
+// newCharStack builds a Handler over a real miranda-auth with one Miranda
+// user, "alex" (password charPassword, language "en"); miranda-auth also
+// knows "ghost". passkeys=false is webauthn.enabled: false.
 func newCharStack(t *testing.T, ttl time.Duration, passkeys bool) *charStack {
 	t.Helper()
-	dir := t.TempDir()
-	cfgs := []config.UserConfig{
-		{Username: "alex", PasswordHash: mustHash(t, charPassword), FullName: "Alex", Language: "en"},
+	cfg := authtest.BinaryConfig{
+		Users: []authtest.BinaryUser{
+			{Username: "alex", FullName: "Alex", Password: charPassword},
+			{Username: "ghost", Password: charGhostPassword},
+		},
+		SessionTTL: ttl,
 	}
-	registry, err := users.NewRegistry(cfgs)
-	require.NoError(t, err)
-	sessions := session.NewStore(ttl)
-
-	krStore, err := keyring.Open(filepath.Join(dir, "keyring.db"))
+	if passkeys {
+		cfg.RPID, cfg.RPOrigins = charRPID, []string{charOrigin}
+	}
+	bin := authtest.StartBinary(t, cfg)
+	client, err := authclient.New(authclient.Options{URL: bin.URL, Token: bin.Token, CACertPEM: bin.CertPEM})
 	require.NoError(t, err)
-	t.Cleanup(func() { _ = krStore.Close() })
-	kr := keyring.NewService(krStore, keyring.NewCache())
 
-	waStore, err := webauthn.Open(filepath.Join(dir, "webauthn.db"))
+	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
 	require.NoError(t, err)
-	t.Cleanup(func() { _ = waStore.Close() })
-	wa, err := webauthn.NewService(charRPID, "Miranda Test", []string{charOrigin}, waStore, webauthn.NewCeremonyStore(time.Minute), registry)
-	require.NoError(t, err)
-
-	d := authlocal.Deps{
-		Users:     registry,
-		Passwords: authlocal.NewPasswords(cfgs),
-		Sessions:  sessions,
-		Keyring:   kr,
-		Logger:    testLogger(),
-	}
-	if passkeys { // left a nil interface when disabled
-		d.WebAuthn = wa
-	}
-	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil,
-		authlocal.NewAuthenticator(d), authlocal.NewSessionValidator(sessions, registry, kr), authlocal.NewPasskeys(d),
-		registry, "ru", "", testLogger())
+	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, client, client, client, registry, "ru", "", testLogger())
 	require.NoError(t, err)
-	return &charStack{handler: h, sessions: sessions, keyring: kr, krStore: krStore, webauthn: wa, waStore: waStore}
+	return &charStack{handler: h, bin: bin, client: client}
 }
 
 func (s *charStack) serve(req *http.Request) *httptest.ResponseRecorder {
@@ -110,16 +96,32 @@ func (s *charStack) passwordLogin(username, password string) *httptest.ResponseR
 	return s.serve(req)
 }
 
+// session logs username in with the service directly (not through the
+// web UI) and returns the token. A password login: it unlocks the key.
+func (s *charStack) session(t *testing.T, username, password string) string {
+	t.Helper()
+	sess, err := s.client.LoginPassword(context.Background(), username, password)
+	require.NoError(t, err)
+	return sess.Token
+}
+
+// valid reports whether miranda-auth still knows token as a live session.
+func (s *charStack) valid(token string) bool {
+	_, err := s.client.Validate(context.Background(), token)
+	return err == nil
+}
+
 // withSession adds the session cookie the browser would send.
 func withSession(req *http.Request, token string) *http.Request {
 	req.AddCookie(&http.Cookie{Name: charCookie, Value: token})
 	return req
 }
 
+// keyUnlocked asks miranda-auth (GET /v1/keys) whether the key is released.
 func (s *charStack) keyUnlocked(username string) bool {
-	key, ok := s.keyring.Get(username)
+	key, err := s.client.Get(context.Background(), username)
 	clear(key)
-	return ok
+	return err == nil
 }
 
 // setCookie returns the Set-Cookie line for name, or "" if none was written.
@@ -154,9 +156,9 @@ func TestChar_PasswordLogin_SetsSessionCookieAndRedirects(t *testing.T) {
 	require.Equal(t, "miranda_lang=en; Path=/; Max-Age=31536000; SameSite=Lax", setCookie(rec, "miranda_lang"),
 		"the first login adopts the account's language")
 
-	username, ok := s.sessions.Validate(sessionToken(t, rec))
-	require.True(t, ok)
-	require.Equal(t, "alex", username)
+	sess, err := s.client.Validate(context.Background(), sessionToken(t, rec))
+	require.NoError(t, err)
+	require.Equal(t, "alex", sess.User.Username)
 }
 
 func TestChar_PasswordLogin_UnlocksKey(t *testing.T) {
@@ -186,8 +188,7 @@ func TestChar_PasswordLogin_FailuresRedirectWithError(t *testing.T) {
 
 func TestChar_LoginPage_RedirectsWhenAlreadyLoggedIn(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 
 	rec := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/login", nil), token))
 
@@ -197,10 +198,8 @@ func TestChar_LoginPage_RedirectsWhenAlreadyLoggedIn(t *testing.T) {
 
 func TestChar_Session_Validation(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	alex, err := s.sessions.Create("alex")
-	require.NoError(t, err)
-	ghost, err := s.sessions.Create("ghost") // a session for a user the registry doesn't know
-	require.NoError(t, err)
+	alex := s.session(t, "alex", charPassword)
+	ghost := s.session(t, "ghost", charGhostPassword) // a session for a user the registry doesn't know
 
 	require.Equal(t, http.StatusNoContent, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), alex)).Code)
 	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodGet, "/api/session", nil)).Code)
@@ -213,9 +212,11 @@ func TestChar_Session_Validation(t *testing.T) {
 }
 
 func TestChar_Session_ExpiredCookieIsRejected(t *testing.T) {
-	s := newCharStack(t, -time.Second, true) // every session is born expired
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	// Phase 5: miranda-auth refuses a non-positive session_ttl, so the
+	// session lives 1 s and the test waits it out (was: born expired).
+	s := newCharStack(t, time.Second, true)
+	token := s.session(t, "alex", charPassword)
+	time.Sleep(1100 * time.Millisecond)
 
 	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
 	require.Equal(t, http.StatusSeeOther, page.Code)
@@ -233,8 +234,7 @@ func TestChar_Logout_LocksKeyClearsCookieAndRedirects(t *testing.T) {
 	require.Equal(t, http.StatusSeeOther, rec.Code)
 	require.Equal(t, "/login", rec.Header().Get("Location"))
 	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
-	_, ok := s.sessions.Validate(token)
-	require.False(t, ok)
+	require.False(t, s.valid(token))
 	require.False(t, s.keyUnlocked("alex"))
 }
 
@@ -266,41 +266,46 @@ func TestChar_Logout_WithoutLiveSessionLeavesKeyUnlocked(t *testing.T) {
 	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(bogus, charCookie))
 	require.True(t, s.keyUnlocked("alex"), "an unknown token: nothing is locked")
 
-	_, ok := s.sessions.Validate(token)
-	require.True(t, ok, "the live session is untouched")
+	require.True(t, s.valid(token), "the live session is untouched")
 }
 
-// Edge E1 (differs from miranda-auth's lock-on-last-session rule): today any
-// logout locks the user's key, even while another session of the same user
-// is still live.
-func TestChar_Logout_OfOneSessionLocksKeyForAll(t *testing.T) {
+// Edge E1, Phase 5: miranda-auth's rule. A logout locks the user's key only
+// when it ends their last live key-bearing session (the in-process stack
+// locked it on any logout, the other session notwithstanding).
+func TestChar_Logout_LocksKeyOnlyWithTheLastSession(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
 	first := sessionToken(t, s.passwordLogin("alex", charPassword))
 	second := sessionToken(t, s.passwordLogin("alex", charPassword))
 
 	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), first))
 
-	_, ok := s.sessions.Validate(second)
-	require.True(t, ok, "the other session survives")
-	require.False(t, s.keyUnlocked("alex"), "but the key is locked anyway")
+	require.True(t, s.valid(second), "the other session survives")
+	require.True(t, s.keyUnlocked("alex"), "and keeps the key unlocked")
+
+	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), second))
+	require.False(t, s.keyUnlocked("alex"), "the last one locks it")
 }
 
-// Edge E2 (differs from miranda-auth): logging out an already-expired
-// session does not lock the key, and expiry alone never locks it.
-func TestChar_Logout_AfterExpiryLeavesKeyUnlocked(t *testing.T) {
-	s := newCharStack(t, -time.Second, true)
+// Edge E2, Phase 5 (production's keys.lock_on_expiry: false): expiry alone
+// never locks the key, as before. Logging out the expired session does
+// lock it now: miranda-auth holds an expired session until its reaper runs
+// (every minute) and ends it like a live one, and it was the user's last
+// key-bearing session (the in-process stack left the key unlocked).
+func TestChar_Logout_AfterExpiryLocksTheKey(t *testing.T) {
+	s := newCharStack(t, time.Second, true) // Phase 5: was born expired, see above
 	token := sessionToken(t, s.passwordLogin("alex", charPassword))
-	require.True(t, s.keyUnlocked("alex"), "the unlock happens before the (already expired) session is created")
+	require.True(t, s.keyUnlocked("alex"))
+	time.Sleep(1100 * time.Millisecond)
+	require.True(t, s.keyUnlocked("alex"), "expiry alone never locks")
 
 	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))
 
-	require.True(t, s.keyUnlocked("alex"))
+	require.False(t, s.keyUnlocked("alex"))
 }
 
 func TestChar_PasskeysDisabled_HidesUIAndRoutes(t *testing.T) {
 	s := newCharStack(t, time.Hour, false)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 
 	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
 	require.Equal(t, http.StatusOK, login.Code)
@@ -321,8 +326,7 @@ func TestChar_PasskeysDisabled_HidesUIAndRoutes(t *testing.T) {
 
 func TestChar_PasskeysEnabled_ShowsUI(t *testing.T) {
 	s := newCharStack(t, time.Hour, true)
-	token, err := s.sessions.Create("alex")
-	require.NoError(t, err)
+	token := s.session(t, "alex", charPassword)
 
 	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
 	require.Contains(t, login.Body.String(), `id="password-divider"`)
~~~

- [ ] **Step 3: Rewire the httpapi tests**

~~~diff
diff --git a/internal/httpapi/characterization_test.go b/internal/httpapi/characterization_test.go
--- a/internal/httpapi/characterization_test.go
+++ b/internal/httpapi/characterization_test.go
@@ -2,8 +2,10 @@ package httpapi
 
 // Characterization tests for authorize(): how a session cookie and the
 // bearer token combine on POST /api/v1/input and GET /ws/logs. Plan B
-// switches authorize() to auth.SessionValidator; these assertions must keep
-// passing unchanged.
+// switched authorize() to auth.SessionValidator; Plan C's Phase 5 runs them
+// over the remote implementation (authclient against the authtest fake of
+// miranda-auth) instead of the deleted in-process session store. No
+// assertion changed.
 
 import (
 	"bytes"
@@ -19,9 +21,7 @@ import (
 
 	"github.com/archer-developer/miranda-llm/llmtest"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
-	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
 )
 
@@ -49,11 +49,11 @@ func postInput(t *testing.T, url, cookie, bearer string, in agentloop.InputReque
 
 func TestChar_Authorize_ExpiredCookieFallsBackToBearer(t *testing.T) {
 	o, historyStore, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
-	sessions := session.NewStore(-time.Second) // born expired
+	sessions := newAuthServer(t, -time.Second) // born expired
 	token, err := sessions.Create("anna")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -69,11 +69,11 @@ func TestChar_Authorize_ExpiredCookieFallsBackToBearer(t *testing.T) {
 
 func TestChar_Authorize_ExpiredCookieWithoutBearerIsUnauthorized(t *testing.T) {
 	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
-	sessions := session.NewStore(-time.Second)
+	sessions := newAuthServer(t, -time.Second)
 	token, err := sessions.Create("anna")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -89,11 +89,11 @@ func TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted(t *testing.T
 	require.NoError(t, err)
 	_, known := registry.Get("ghost")
 	require.False(t, known)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("ghost")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, authlocal.NewSessionValidator(sessions, registry, nil))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -106,11 +106,11 @@ func TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted(t *testing.T
 
 func TestChar_WSLogs_SessionCookieAuthorizes(t *testing.T) {
 	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("anna")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
diff --git a/internal/httpapi/server_test.go b/internal/httpapi/server_test.go
--- a/internal/httpapi/server_test.go
+++ b/internal/httpapi/server_test.go
@@ -14,8 +14,8 @@ import (
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda-llm/llmtest"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
 )
 
@@ -176,11 +176,11 @@ func TestServer_HandleInput_SessionCookieGrantsAccessAndSetsIdentity(t *testing.
 
 	registry, err := users.NewRegistry([]config.UserConfig{{Username: "anna", PasswordHash: "x"}})
 	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("anna")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -189,7 +189,7 @@ func TestServer_HandleInput_SessionCookieGrantsAccessAndSetsIdentity(t *testing.
 	body, _ := json.Marshal(agentloop.InputRequest{Source: "ha_assist", UserID: "someone-else", Text: "привет"})
 	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/input", bytes.NewReader(body))
 	req.Header.Set("Content-Type", "application/json")
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
@@ -214,21 +214,21 @@ func TestServer_HandleInput_SessionCookieIdentityWinsEvenWithOpenBearerAuth(t *t
 
 	registry, err := users.NewRegistry([]config.UserConfig{{Username: "archer", PasswordHash: "x"}})
 	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("archer")
 	require.NoError(t, err)
 
 	// auth_token empty ("LAN-only dev mode" — bearerAuthorized always passes)
 	// must not cause a logged-in dashboard session's identity to be
 	// discarded in favor of the anonymous/default user.
-	server := NewServer(o, o.Hub(), "", nil, nil, registry, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "", nil, nil, registry, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
 	body, _ := json.Marshal(agentloop.InputRequest{Source: "web_ui", Text: "Привет! как меня зовут?"})
 	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/input", bytes.NewReader(body))
 	req.Header.Set("Content-Type", "application/json")
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
@@ -256,11 +256,11 @@ func TestServer_HandleInput_MemoryAndConversationShareSameKeyAcrossChannels(t *t
 		{Username: "archer", PasswordHash: "x", HAUserID: "ha-raw-archer"},
 	})
 	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("archer")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "", nil, nil, registry, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "", nil, nil, registry, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -283,7 +283,7 @@ func TestServer_HandleInput_MemoryAndConversationShareSameKeyAcrossChannels(t *t
 	body2, _ := json.Marshal(agentloop.InputRequest{Source: "web_ui", Text: "помнишь что я люблю?"})
 	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/input", bytes.NewReader(body2))
 	req2.Header.Set("Content-Type", "application/json")
-	req2.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req2.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	resp2, err := http.DefaultClient.Do(req2)
 	require.NoError(t, err)
 	defer resp2.Body.Close()
@@ -303,16 +303,16 @@ func TestServer_HandleInput_MemoryAndConversationShareSameKeyAcrossChannels(t *t
 func TestServer_HandleInput_InvalidSessionCookieIsUnauthorized(t *testing.T) {
 	provider := llmtest.New("local")
 	o, _, _ := newTestOrchestrator(t, provider)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 
-	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
 	body, _ := json.Marshal(agentloop.InputRequest{Source: "web_ui", Text: "hi"})
 	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/input", bytes.NewReader(body))
 	req.Header.Set("Content-Type", "application/json")
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: "not-a-real-token"})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "not-a-real-token"})
 
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
diff --git a/internal/httpapi/server_ws_chat_test.go b/internal/httpapi/server_ws_chat_test.go
--- a/internal/httpapi/server_ws_chat_test.go
+++ b/internal/httpapi/server_ws_chat_test.go
@@ -14,7 +14,7 @@ import (
 
 	"github.com/archer-developer/miranda-llm/llmtest"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
-	"github.com/archer-developer/miranda/internal/session"
+	"github.com/archer-developer/miranda/internal/auth"
 )
 
 // dialChatWS opens /ws/chat/{username} authenticated as sessionCookie's
@@ -25,7 +25,7 @@ func dialChatWS(t *testing.T, wsURL, sessionToken string) *websocket.Conn {
 	t.Helper()
 	header := http.Header{}
 	if sessionToken != "" {
-		header.Set("Cookie", session.CookieName+"="+sessionToken)
+		header.Set("Cookie", auth.CookieName+"="+sessionToken)
 	}
 	conn, _, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPHeader: header}) //nolint:bodyclose // closed via t.Cleanup below; bodyclose doesn't see through closures
 	require.NoError(t, err)
@@ -50,16 +50,16 @@ func TestServer_HandleWSChat_RejectsUnauthenticated(t *testing.T) {
 func TestServer_HandleWSChat_RejectsCrossUserAccess(t *testing.T) {
 	provider := llmtest.New("local")
 	o, _, _ := newTestOrchestrator(t, provider)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("alice")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
 	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/ws/chat/bob", nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
 	defer resp.Body.Close()
@@ -83,11 +83,11 @@ func TestServer_HandleWSChat_RejectsBearerOnlyAuth(t *testing.T) {
 func TestServer_HandleWSChat_ReceivesOwnConversationEvents(t *testing.T) {
 	provider := llmtest.New("local", llmtest.Response{Text: "Привет!"})
 	o, _, _ := newTestOrchestrator(t, provider)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("alice")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
@@ -135,11 +135,11 @@ func TestServer_HandleWSChat_ReceivesOwnConversationEvents(t *testing.T) {
 func TestServer_HandleWSChat_DoesNotLeakOtherUsersEvents(t *testing.T) {
 	provider := llmtest.New("local", llmtest.Response{Text: "hi alice"})
 	o, _, _ := newTestOrchestrator(t, provider)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	bobToken, err := sessions.Create("bob")
 	require.NoError(t, err)
 
-	server := NewServer(o, o.Hub(), "", nil, nil, nil, localSessions(sessions))
+	server := NewServer(o, o.Hub(), "", nil, nil, nil, sessionsOf(t, sessions))
 	ts := httptest.NewServer(server)
 	defer ts.Close()
 
diff --git a/internal/httpapi/testhelpers_test.go b/internal/httpapi/testhelpers_test.go
--- a/internal/httpapi/testhelpers_test.go
+++ b/internal/httpapi/testhelpers_test.go
@@ -3,6 +3,7 @@ package httpapi
 import (
 	"path/filepath"
 	"testing"
+	"time"
 
 	"github.com/stretchr/testify/require"
 
@@ -11,23 +12,36 @@ import (
 	"github.com/archer-developer/miranda-llm/router"
 	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
 	"github.com/archer-developer/miranda/internal/auth"
-	"github.com/archer-developer/miranda/internal/authlocal"
+	"github.com/archer-developer/miranda/internal/authclient"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/hub"
 	"github.com/archer-developer/miranda/internal/mcp"
 	"github.com/archer-developer/miranda/internal/memory"
-	"github.com/archer-developer/miranda/internal/session"
 )
 
-// localSessions wraps a session store in the local auth.SessionValidator,
-// the way cmd/miranda wires it. A nil store stays a true nil interface, so
-// NewServer sees "no session auth" exactly as before.
-func localSessions(store *session.Store) auth.SessionValidator {
-	if store == nil {
+// newAuthServer is the fake miranda-auth (internal/authclient/authtest)
+// with sessions living ttl; its Create makes a session for any username,
+// as the former in-process session store did.
+func newAuthServer(t *testing.T, ttl time.Duration) *authtest.Server {
+	t.Helper()
+	s := authtest.New(t)
+	s.SetSessionTTL(ttl)
+	return s
+}
+
+// sessionsOf is the remote SessionValidator for s, the way cmd/miranda
+// wires it (an authclient.Client). A nil s stays a true nil interface, so
+// NewServer sees "no session auth".
+func sessionsOf(t *testing.T, s *authtest.Server) auth.SessionValidator {
+	t.Helper()
+	if s == nil {
 		return nil
 	}
-	return authlocal.NewSessionValidator(store, nil, nil)
+	c, err := authclient.New(authclient.Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
+	require.NoError(t, err)
+	return c
 }
 
 // selfEscalation configures provider as its own escalation target — mirrors
diff --git a/internal/httpapi/upload_download_test.go b/internal/httpapi/upload_download_test.go
--- a/internal/httpapi/upload_download_test.go
+++ b/internal/httpapi/upload_download_test.go
@@ -14,8 +14,9 @@ import (
 
 	"github.com/archer-developer/miranda-llm/llmtest"
 	"github.com/archer-developer/miranda/internal/attachments"
+	"github.com/archer-developer/miranda/internal/auth"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
 )
 
@@ -29,7 +30,7 @@ func fakeSandboxFiles(t *testing.T, body string) *httptest.Server {
 	}))
 }
 
-func newDownloadTestServer(t *testing.T, registry *users.Registry, sessions *session.Store, authToken string) (*Server, *attachments.Store, string) {
+func newDownloadTestServer(t *testing.T, registry *users.Registry, sessions *authtest.Server, authToken string) (*Server, *attachments.Store, string) {
 	t.Helper()
 
 	provider := llmtest.New("local")
@@ -42,7 +43,7 @@ func newDownloadTestServer(t *testing.T, registry *users.Registry, sessions *ses
 	sandbox := fakeSandboxFiles(t, "file contents")
 	t.Cleanup(sandbox.Close)
 
-	server := NewServer(o, o.Hub(), authToken, nil, nil, registry, localSessions(sessions))
+	server := NewServer(o, o.Hub(), authToken, nil, nil, registry, sessionsOf(t, sessions))
 	server.SetUploadHandler(0)
 
 	return server, store, sandbox.URL
@@ -51,7 +52,7 @@ func newDownloadTestServer(t *testing.T, registry *users.Registry, sessions *ses
 func TestHandleDownload_SessionCookieRejectsAnotherUsersFile(t *testing.T) {
 	registry, err := users.NewRegistry([]config.UserConfig{{Username: "anna", PasswordHash: "x"}, {Username: "archer", PasswordHash: "x"}})
 	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("archer")
 	require.NoError(t, err)
 
@@ -62,7 +63,7 @@ func TestHandleDownload_SessionCookieRejectsAnotherUsersFile(t *testing.T) {
 	defer ts.Close()
 
 	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/files/f1", nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
 	defer resp.Body.Close()
@@ -72,7 +73,7 @@ func TestHandleDownload_SessionCookieRejectsAnotherUsersFile(t *testing.T) {
 func TestHandleDownload_SessionCookieAllowsOwnFile(t *testing.T) {
 	registry, err := users.NewRegistry([]config.UserConfig{{Username: "anna", PasswordHash: "x"}})
 	require.NoError(t, err)
-	sessions := session.NewStore(time.Hour)
+	sessions := newAuthServer(t, time.Hour)
 	token, err := sessions.Create("anna")
 	require.NoError(t, err)
 
@@ -83,7 +84,7 @@ func TestHandleDownload_SessionCookieAllowsOwnFile(t *testing.T) {
 	defer ts.Close()
 
 	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/files/f1", nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	resp, err := http.DefaultClient.Do(req)
 	require.NoError(t, err)
 	defer resp.Body.Close()
~~~

- [ ] **Step 4: Rewire the agent_loop tests**

~~~diff
diff --git a/internal/agent_loop/agent_loop_keyring_test.go b/internal/agent_loop/agent_loop_keyring_test.go
--- a/internal/agent_loop/agent_loop_keyring_test.go
+++ b/internal/agent_loop/agent_loop_keyring_test.go
@@ -1,34 +1,41 @@
 package agentloop
 
 import (
+	"bytes"
 	"context"
 	"encoding/json"
-	"path/filepath"
+	"sync"
 	"testing"
 
 	"github.com/stretchr/testify/require"
 
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda-llm/llmtest"
-	"github.com/archer-developer/miranda/internal/authlocal"
-	"github.com/archer-developer/miranda/internal/keyring"
+	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/mcp/mcptest"
 )
 
-// newTestKeyringService builds a real *keyring.Service (backed by a
-// temp-dir SQLite store) with username's master key already unlocked in
-// its in-memory Cache — what executeTool's KeyProvider reads from (via
-// authlocal.NewKeyProvider), without needing a real login/WebAuthn ceremony
-// in these tests.
-func newTestKeyringService(t *testing.T, username string, key []byte) *keyring.Service {
-	t.Helper()
-	store, err := keyring.Open(filepath.Join(t.TempDir(), "keyring.db"))
-	require.NoError(t, err)
-	t.Cleanup(func() { _ = store.Close() })
+// memKeys is an in-memory auth.KeyProvider: a key per unlocked user,
+// ErrKeyLocked for everyone else. Get returns a copy, as the real ones do.
+type memKeys struct {
+	mu   sync.Mutex
+	keys map[string][]byte
+}
 
-	cache := keyring.NewCache()
-	cache.Unlock(username, key)
-	return keyring.NewService(store, cache)
+// newTestKeys has username's key unlocked — what executeTool's KeyProvider
+// reads, without a real login in these tests.
+func newTestKeys(username string, key []byte) *memKeys {
+	return &memKeys{keys: map[string][]byte{username: bytes.Clone(key)}}
+}
+
+func (m *memKeys) Get(_ context.Context, username string) ([]byte, error) {
+	m.mu.Lock()
+	defer m.mu.Unlock()
+	key, ok := m.keys[username]
+	if !ok {
+		return nil, auth.ErrKeyLocked
+	}
+	return bytes.Clone(key), nil
 }
 
 func TestExecuteTool_InjectsEncryptionKeyForWhitelistedUnlockedServer(t *testing.T) {
@@ -38,7 +45,7 @@ func TestExecuteTool_InjectsEncryptionKeyForWhitelistedUnlockedServer(t *testing
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
+	o.SetKeyProvider(newTestKeys("alex", []byte("01234567890123456789012345678901")[:32]))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -74,7 +81,7 @@ func TestExecuteTool_InjectsUnderServerConfiguredArgName(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
+	o.SetKeyProvider(newTestKeys("alex", []byte("01234567890123456789012345678901")[:32]))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "record_encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -99,7 +106,7 @@ func TestExecuteTool_NeverSendsKeyToNonWhitelistedServer(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, ha)
-	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
+	o.SetKeyProvider(newTestKeys("alex", []byte("01234567890123456789012345678901")[:32]))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0) // "ha" is not in this set
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "is the light on?"})
@@ -120,7 +127,7 @@ func TestExecuteTool_ProceedsWithoutKeyWhenLocked(t *testing.T) {
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
 	// Keyring configured, server whitelisted, but nobody has unlocked "alex"'s key.
-	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "someone-else", []byte("01234567890123456789012345678901")[:32])))
+	o.SetKeyProvider(newTestKeys("someone-else", []byte("01234567890123456789012345678901")))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
@@ -141,7 +148,7 @@ func TestExecuteTool_NeverMutatesRecordedToolCallArguments(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, h, _ := newTestOrchestrator(t, provider, diary)
-	o.SetKeyProvider(authlocal.NewKeyProvider(newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901")[:32])))
+	o.SetKeyProvider(newTestKeys("alex", []byte("01234567890123456789012345678901")[:32]))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
 	resp, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "add a diary entry"})
diff --git a/internal/agent_loop/characterization_keys_test.go b/internal/agent_loop/characterization_keys_test.go
--- a/internal/agent_loop/characterization_keys_test.go
+++ b/internal/agent_loop/characterization_keys_test.go
@@ -1,9 +1,11 @@
 package agentloop
 
 // Characterization test for key injection: Miranda keeps no key cache of its
-// own, so a key locked between two turns is never injected again. Plan B
-// moves injection behind auth.KeyProvider; this must keep passing (the
-// extraction plan's §4.4 forbids a client-side key cache).
+// own, so a key locked between two turns is never injected again (the
+// extraction plan's §4.4 forbids a client-side key cache). Plan B moved
+// injection behind auth.KeyProvider; Plan C's Phase 5 runs it over the
+// remote implementation (authclient against the authtest fake of
+// miranda-auth): a password login unlocks the key, a logout locks it.
 
 import (
 	"context"
@@ -13,7 +15,8 @@ import (
 
 	llm "github.com/archer-developer/miranda-llm"
 	"github.com/archer-developer/miranda-llm/llmtest"
-	"github.com/archer-developer/miranda/internal/authlocal"
+	"github.com/archer-developer/miranda/internal/authclient"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/mcp/mcptest"
 )
 
@@ -26,13 +29,18 @@ func TestChar_KeyIsReadAtCallTime(t *testing.T) {
 		llmtest.Response{Text: "Done again."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	svc := newTestKeyringService(t, "alex", []byte("01234567890123456789012345678901"))
-	o.SetKeyProvider(authlocal.NewKeyProvider(svc))
+	fake := authtest.New(t)
+	fake.AddUser("alex", "Alex", "pw")
+	client, err := authclient.New(authclient.Options{URL: fake.URL, Token: fake.Token, CACertPEM: fake.CertPEM})
+	require.NoError(t, err)
+	sess, err := client.LoginPassword(context.Background(), "alex", "pw")
+	require.NoError(t, err)
+	o.SetKeyProvider(client)
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
-	_, err := o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "first"})
+	_, err = o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "first"})
 	require.NoError(t, err)
-	svc.Lock("alex")
+	require.NoError(t, client.Logout(context.Background(), sess.Token))
 	_, err = o.Handle(context.Background(), InputRequest{Source: "cli", UserID: "alex", Text: "second"})
 	require.NoError(t, err)
 
~~~

- [ ] **Step 5: Run them**

Run: `make test-integration`
Expected: every package `ok`; `go test ./internal/webui/ -run TestChar -v` with `MIRANDA_AUTH_BIN` set shows 21 `--- PASS`, without it 21 `--- SKIP`.

- [ ] **Step 6: Gate**

Run: `make check` and `go mod tidy -diff` (`make check` now ends in `test-integration`: it needs `../miranda-auth`, or `MIRANDA_AUTH_SRC=<path>`, and prints the miranda-auth commit it builds)
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every package `ok` with the tests that need the real service run (they skip only without `MIRANDA_AUTH_BIN`), `go mod tidy -diff` prints nothing.

- [ ] **Step 7: Commit**

```bash
git add internal/authclient/authtest internal/webui/characterization_test.go internal/webui/characterization_passkeys_test.go internal/httpapi internal/agent_loop
git commit -m "Run the characterization tests against miranda-auth" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 16: Web UI unit tests onto authtest; delete the tests of the local passkey stack

**Files:**
- Modify: `internal/webui/webui_test.go`, `internal/webui/notifications_test.go`, `internal/authclient/authtest/authtest.go` (`Live`), `internal/agent_loop/agent_loop_keyring_test.go` (a comment)
- Delete: `internal/webui/webauthn_test.go`

**Dependencies:** Task 15 (same helpers)

`newLocalAuth`/`newHandlerWith` build the handler on an `authclient.Client` against authtest (passkeys off, user `alex`/`555`, as before); `*session.Store` becomes `*authtest.Server` (its `Create` keeps the old call sites working; `Live` replaces `Validate`).

Tests removed because they only tested the deleted local stack (the `authlocal` + fake `webauthn.Service`/`keyring.Service` wiring), with what now covers the behaviour they protected:

| Removed | Tested | Covered now by |
|---|---|---|
| `webui_test.go`: `TestLoginFlow_UnlocksKeyringWithPassword`, `TestLoginFlow_KeyringFailureDoesNotBlockLogin`, `TestLogout_LocksKeyring` (+ `newTestHandlerWithKeyring`, `mustHash`) | `authlocal`'s keyring hooks | miranda-auth (Plan A); `TestRelay_Logout`, `TestMirandaAuth_PasswordLoginUnlocksTheKeyAndLogoutLocksIt`, `TestChar_PasswordLogin_UnlocksKey` |
| `webauthn_test.go` (whole file, 19 tests + `fakeWebAuthnService`, `fakeKeyringService`): routes 404 when disabled; register begin/finish auth, shapes, nickname pass-through, 400 on failure; login begin/finish cookie, PRF unlock, keyring failure tolerated, missing `ceremonyId`, 401 on failure; list/delete scoping and base64url ids; orphaned slot removal; probe begin/finish, `NO_PRF` 422, ceremony error 400 | `authlocal` over fake `webauthn`/`keyring` services | `TestPasskeyRoutes_FollowInfoPerRequest`, `TestRelay_*` (every §5.2 row; base64url ids pinned with the `fb ff` id in `TestRelay_Probe` and `TestRelay_ListAndDelete`), `TestPasskeyLoginFinish_StatusPerCode`, `TestPasskeyCeremonies_OriginNotAllowedIs403`, `TestChar_Passkey*` and `TestMirandaAuth_PasskeyWithPRF` (real miranda-auth); ownership scoping and slot order are miranda-auth's (Plan A) |

- [ ] **Step 1: Rewire and delete**

~~~diff
diff --git a/internal/agent_loop/agent_loop_keyring_test.go b/internal/agent_loop/agent_loop_keyring_test.go
--- a/internal/agent_loop/agent_loop_keyring_test.go
+++ b/internal/agent_loop/agent_loop_keyring_test.go
@@ -126,7 +126,7 @@ func TestExecuteTool_ProceedsWithoutKeyWhenLocked(t *testing.T) {
 		llmtest.Response{Text: "Done."},
 	)
 	o, _, _ := newTestOrchestrator(t, provider, diary)
-	// Keyring configured, server whitelisted, but nobody has unlocked "alex"'s key.
+	// Keys configured, server whitelisted, but nobody has unlocked "alex"'s key.
 	o.SetKeyProvider(newTestKeys("someone-else", []byte("01234567890123456789012345678901")))
 	o.SetMCPServerExtensions(map[string]MCPServerExtension{"diary": {EncryptionKeyArg: "encryption_key"}}, 0)
 
diff --git a/internal/authclient/authtest/authtest.go b/internal/authclient/authtest/authtest.go
--- a/internal/authclient/authtest/authtest.go
+++ b/internal/authclient/authtest/authtest.go
@@ -212,6 +212,14 @@ func (s *Server) Create(username string) (string, error) {
 	return s.createLocked(username, false), nil
 }
 
+// Live reports whether token is a live session.
+func (s *Server) Live(token string) bool {
+	s.mu.Lock()
+	defer s.mu.Unlock()
+	_, ok := s.liveLocked(token)
+	return ok
+}
+
 // Expire makes token's session expired now.
 func (s *Server) Expire(token string) {
 	s.mu.Lock()
diff --git a/internal/webui/notifications_test.go b/internal/webui/notifications_test.go
--- a/internal/webui/notifications_test.go
+++ b/internal/webui/notifications_test.go
@@ -10,13 +10,13 @@ import (
 
 	"github.com/stretchr/testify/require"
 
+	"github.com/archer-developer/miranda/internal/auth"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/notify"
-	"github.com/archer-developer/miranda/internal/session"
 )
 
 // fakeNotify implements Notify with canned results/errors, recording the
-// userID/args each method was called with — mirrors fakeWebAuthnService's
-// shape in webauthn_test.go.
+// userID/args each method was called with.
 type fakeNotify struct {
 	notifications []notify.Notification
 	listErr       error
@@ -68,10 +68,10 @@ func (f *fakeNotify) VAPIDPublicKey() string { return f.vapidKey }
 // enabled (a fakeNotify), one configured user ("alex"/"555"), and returns
 // the handler, its session store, and the fake so tests can set canned
 // responses and assert on recorded calls.
-func newTestHandlerWithNotify(t *testing.T, fake *fakeNotify) (*Handler, *session.Store) {
+func newTestHandlerWithNotify(t *testing.T, fake *fakeNotify) (*Handler, *authtest.Server) {
 	t.Helper()
-	d := newLocalAuth(t, nil, nil)
-	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, fake, d, ""), d.Sessions
+	a := newTestAuth(t)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, fake, a, ""), a
 }
 
 func TestNotificationRoutes_NotRegisteredWhenServiceIsNil(t *testing.T) {
@@ -164,12 +164,12 @@ func TestHandleGetVAPIDKey_ReturnsPublicKey(t *testing.T) {
 // authedRequestWithBody is authedRequest plus a request body — the memory
 // PUT tests (webui_test.go) build this by hand each time; factored out here
 // since the push subscribe/unsubscribe tests below need it three times.
-func authedRequestWithBody(t *testing.T, sessions *session.Store, method, target string, body []byte) *http.Request {
+func authedRequestWithBody(t *testing.T, sessions *authtest.Server, method, target string, body []byte) *http.Request {
 	t.Helper()
 	token, err := sessions.Create("alex")
 	require.NoError(t, err)
 	req := httptest.NewRequest(method, target, bytes.NewReader(body))
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	return req
 }
 
diff --git a/internal/webui/webui_test.go b/internal/webui/webui_test.go
--- a/internal/webui/webui_test.go
+++ b/internal/webui/webui_test.go
@@ -17,11 +17,12 @@ import (
 
 	"github.com/stretchr/testify/require"
 
-	"github.com/archer-developer/miranda/internal/authlocal"
+	"github.com/archer-developer/miranda/internal/auth"
+	"github.com/archer-developer/miranda/internal/authclient"
+	"github.com/archer-developer/miranda/internal/authclient/authtest"
 	"github.com/archer-developer/miranda/internal/config"
 	"github.com/archer-developer/miranda/internal/history"
 	"github.com/archer-developer/miranda/internal/replyformat"
-	"github.com/archer-developer/miranda/internal/session"
 	"github.com/archer-developer/miranda/internal/users"
 )
 
@@ -86,83 +87,60 @@ func (f *fakeTurnTracker) TurnStatus(userID string) (bool, time.Time) {
 	return f.inProgress, f.startedAt
 }
 
-func mustHash(t *testing.T, password string) string {
+// newTestAuth is the auth backend the handler tests run on: the fake
+// miranda-auth (internal/authclient/authtest), passkeys off, with one user,
+// "alex"/"555".
+func newTestAuth(t *testing.T) *authtest.Server {
 	t.Helper()
-	hash, err := authlocal.HashPassword(password)
-	require.NoError(t, err)
-	return hash
+	a := authtest.New(t)
+	a.AddUser("alex", "Alex", "555")
+	a.SetWebAuthn(false)
+	return a
 }
 
-// newLocalAuth is the auth stack the handler tests run on: the local
-// implementation (internal/authlocal) over a real session store (1h) and
-// one configured user, "alex"/"555". wa nil disables passkeys; kr nil
-// means a fakeKeyringService.
-func newLocalAuth(t *testing.T, wa authlocal.WebAuthn, kr authlocal.Keyring) authlocal.Deps {
+// newHandlerWith builds a Handler over an authclient.Client for a, the way
+// cmd/miranda wires it, with "alex" in the registry.
+func newHandlerWith(t *testing.T, hist History, mem Memory, turns TurnTracker, notifySvc Notify, a *authtest.Server, avatarsDir string) *Handler {
 	t.Helper()
-	cfgs := []config.UserConfig{{Username: "alex", PasswordHash: mustHash(t, "555"), FullName: "Alex"}}
-	registry, err := users.NewRegistry(cfgs)
+	client, err := authclient.New(authclient.Options{URL: a.URL, Token: a.Token, CACertPEM: a.CertPEM})
 	require.NoError(t, err)
-	if kr == nil {
-		kr = &fakeKeyringService{}
-	}
-	return authlocal.Deps{
-		Users:     registry,
-		Passwords: authlocal.NewPasswords(cfgs),
-		Sessions:  session.NewStore(time.Hour),
-		Keyring:   kr,
-		WebAuthn:  wa,
-		Logger:    testLogger(),
-	}
-}
-
-// newHandlerWith builds a Handler over the local auth implementation d.
-func newHandlerWith(t *testing.T, hist History, mem Memory, turns TurnTracker, notifySvc Notify, d authlocal.Deps, avatarsDir string) *Handler {
-	t.Helper()
-	h, err := New(hist, mem, turns, notifySvc,
-		authlocal.NewAuthenticator(d), authlocal.NewSessionValidator(d.Sessions, d.Users, d.Keyring), authlocal.NewPasskeys(d),
-		d.Users, "ru", avatarsDir, testLogger())
+	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex"}})
+	require.NoError(t, err)
+	h, err := New(hist, mem, turns, notifySvc, client, client, client, registry, "ru", avatarsDir, testLogger())
 	require.NoError(t, err)
 	return h
 }
 
 // newTestHandler builds a Handler with one configured user ("alex"/"555")
-// and returns it alongside its session store so tests can create sessions
-// directly without going through the login form.
-func newTestHandler(t *testing.T, fake *fakeHistory) (*Handler, *session.Store) {
+// and returns it alongside the fake auth service so tests can create
+// sessions directly without going through the login form.
+func newTestHandler(t *testing.T, fake *fakeHistory) (*Handler, *authtest.Server) {
 	t.Helper()
 	h, sessions, _ := newTestHandlerWithMemory(t, fake)
 	return h, sessions
 }
 
-func newTestHandlerWithMemory(t *testing.T, fake *fakeHistory) (*Handler, *session.Store, *fakeMemory) {
+func newTestHandlerWithMemory(t *testing.T, fake *fakeHistory) (*Handler, *authtest.Server, *fakeMemory) {
 	t.Helper()
-	d := newLocalAuth(t, nil, nil)
+	a := newTestAuth(t)
 	mem := newFakeMemory()
-	return newHandlerWith(t, fake, mem, nil, nil, d, ""), d.Sessions, mem
+	return newHandlerWith(t, fake, mem, nil, nil, a, ""), a, mem
 }
 
 // newTestHandlerWithTurns is newTestHandler plus a fakeTurnTracker, for
 // tests covering GET /api/turn-status.
-func newTestHandlerWithTurns(t *testing.T, turns *fakeTurnTracker) (*Handler, *session.Store) {
+func newTestHandlerWithTurns(t *testing.T, turns *fakeTurnTracker) (*Handler, *authtest.Server) {
 	t.Helper()
-	d := newLocalAuth(t, nil, nil)
-	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), turns, nil, d, ""), d.Sessions
+	a := newTestAuth(t)
+	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), turns, nil, a, ""), a
 }
 
-// newTestHandlerWithKeyring is newTestHandler plus a fakeKeyringService, for
-// tests covering the password-login/logout keyring hooks (no WebAuthn).
-func newTestHandlerWithKeyring(t *testing.T, keyringFake *fakeKeyringService) (*Handler, *session.Store) {
-	t.Helper()
-	d := newLocalAuth(t, nil, keyringFake)
-	return newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, d, ""), d.Sessions
-}
-
-func authedRequest(t *testing.T, sessions *session.Store, method, target string) *http.Request {
+func authedRequest(t *testing.T, sessions *authtest.Server, method, target string) *http.Request {
 	t.Helper()
 	token, err := sessions.Create("alex")
 	require.NoError(t, err)
 	req := httptest.NewRequest(method, target, nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	return req
 }
 
@@ -225,7 +203,7 @@ func TestLoginFlow_CorrectCredentialsGrantsSession(t *testing.T) {
 	cookies := rec.Result().Cookies()
 	var sessionCookie *http.Cookie
 	for _, c := range cookies {
-		if c.Name == session.CookieName {
+		if c.Name == auth.CookieName {
 			sessionCookie = c
 		}
 	}
@@ -246,7 +224,7 @@ func TestLoginFlow_WrongPasswordRedirectsWithError(t *testing.T) {
 	require.Equal(t, "/login?error=1", rec.Header().Get("Location"))
 
 	for _, c := range rec.Result().Cookies() {
-		require.NotEqual(t, session.CookieName, c.Name)
+		require.NotEqual(t, auth.CookieName, c.Name)
 	}
 }
 
@@ -257,60 +235,14 @@ func TestLogout_DestroysSession(t *testing.T) {
 	require.NoError(t, err)
 
 	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 	rec := httptest.NewRecorder()
 	h.ServeHTTP(rec, req)
 
 	require.Equal(t, http.StatusSeeOther, rec.Code)
 	require.Equal(t, "/login", rec.Header().Get("Location"))
 
-	_, ok := sessions.Validate(token)
-	require.False(t, ok, "session should be destroyed after logout")
-}
-
-func TestLoginFlow_UnlocksKeyringWithPassword(t *testing.T) {
-	keyringFake := &fakeKeyringService{}
-	h, _ := newTestHandlerWithKeyring(t, keyringFake)
-
-	form := url.Values{"username": {"alex"}, "password": {"555"}}
-	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
-	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
-	rec := httptest.NewRecorder()
-	h.ServeHTTP(rec, req)
-
-	require.Equal(t, http.StatusSeeOther, rec.Code)
-	require.Equal(t, "alex", keyringFake.gotUnlockPasswordUsername)
-	require.Equal(t, "555", keyringFake.gotUnlockPasswordPassword)
-}
-
-func TestLoginFlow_KeyringFailureDoesNotBlockLogin(t *testing.T) {
-	keyringFake := &fakeKeyringService{unlockPasswordErr: errBoom}
-	h, _ := newTestHandlerWithKeyring(t, keyringFake)
-
-	form := url.Values{"username": {"alex"}, "password": {"555"}}
-	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
-	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
-	rec := httptest.NewRecorder()
-	h.ServeHTTP(rec, req)
-
-	require.Equal(t, http.StatusSeeOther, rec.Code)
-	require.Equal(t, "/", rec.Header().Get("Location"), "a keyring error must never turn into a login failure")
-}
-
-func TestLogout_LocksKeyring(t *testing.T) {
-	keyringFake := &fakeKeyringService{}
-	h, sessions := newTestHandlerWithKeyring(t, keyringFake)
-
-	token, err := sessions.Create("alex")
-	require.NoError(t, err)
-
-	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
-	rec := httptest.NewRecorder()
-	h.ServeHTTP(rec, req)
-
-	require.Equal(t, http.StatusSeeOther, rec.Code)
-	require.Equal(t, "alex", keyringFake.gotLockUsername)
+	require.False(t, sessions.Live(token), "session should be destroyed after logout")
 }
 
 func TestHandleStatic_ServesCompiledStylesheetWithoutAuth(t *testing.T) {
@@ -341,7 +273,7 @@ func TestServesLocalAvatarFiles(t *testing.T) {
 	dir := t.TempDir()
 	require.NoError(t, os.WriteFile(filepath.Join(dir, "alex.png"), []byte("fake-png-bytes"), 0o644))
 
-	h := newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, newLocalAuth(t, nil, nil), dir)
+	h := newHandlerWith(t, &fakeHistory{}, newFakeMemory(), nil, nil, newTestAuth(t), dir)
 
 	req := httptest.NewRequest(http.MethodGet, "/static/avatars/alex.png", nil)
 	rec := httptest.NewRecorder()
@@ -490,7 +422,7 @@ func TestHandleMemory_PutOverwritesCurrentUsersContent(t *testing.T) {
 	token, err := sessions.Create("alex")
 	require.NoError(t, err)
 	req := httptest.NewRequest(http.MethodPut, "/api/memory", bytes.NewReader(body))
-	req.AddCookie(&http.Cookie{Name: session.CookieName, Value: token})
+	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
 
 	rec := httptest.NewRecorder()
 	h.ServeHTTP(rec, req)
~~~

```bash
git rm internal/webui/webauthn_test.go
```

- [ ] **Step 2: Check nothing but the code being deleted still imports it from a test**

```bash
grep -rln 'internal/authlocal\|internal/session"\|internal/keyring"\|internal/webauthn"' --include='*_test.go' .
```
Expected: only `cmd/miranda/auth_wiring_test.go`, `internal/oauth2/crypto_compat_test.go` and the packages' own tests under `internal/authlocal/` — all removed in Task 17.

- [ ] **Step 3: Gate**

Run: `make check` and `go mod tidy -diff` (`make check` now ends in `test-integration`: it needs `../miranda-auth`, or `MIRANDA_AUTH_SRC=<path>`, and prints the miranda-auth commit it builds)
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every package `ok` with the tests that need the real service run (they skip only without `MIRANDA_AUTH_BIN`), `go mod tidy -diff` prints nothing.

- [ ] **Step 4: Commit**

```bash
git add internal/authclient/authtest/authtest.go internal/webui internal/agent_loop/agent_loop_keyring_test.go
git commit -m "Run the web UI tests against the fake miranda-auth" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 17: Delete the local implementation

**Files:**
- Delete: `internal/authlocal/`, `internal/session/`, `internal/keyring/`, `internal/webauthn/` (with their `CLAUDE.md`), `cmd/hashpw/`, `internal/oauth2/crypto_compat_test.go`
- Modify: `cmd/miranda/auth_wiring.go`, `cmd/miranda/auth_wiring_test.go`, `cmd/miranda/main.go`, `internal/config/config.go`, `internal/config/auth_config_test.go`, `config/config.yaml.dist`, `go.mod`, `go.sum`, comments in `internal/{auth,authclient,httpapi,notify,oauth2,users,webui,agent_loop}`, `PasswordHash` in nine test files

**Dependencies:** Tasks 13a, 14, 15, 16

What goes and what stays, checked against every importer on `master` (`grep -rln 'miranda/internal/<pkg>"'`):

| Package / config | Importers outside the auth code | Fate |
|---|---|---|
| `internal/authlocal` | `cmd/miranda`, `cmd/hashpw`, tests | **deleted** |
| `internal/session` | `cmd/miranda`, `authlocal`, tests | **deleted** (`session.CookieName` was an alias of `auth.CookieName`, which stays) |
| `internal/webauthn` | `cmd/miranda`, `authlocal`, tests | **deleted**; with it the `github.com/go-webauthn/webauthn` lines and the indirect modules only it needed leave `go.mod`/`go.sum` (`go mod tidy`, removals only) |
| `internal/keyring` | `internal/oauth2/store.go` (`Wrap`/`Unwrap`), `cmd/miranda`, `authlocal`, tests | **deleted** after Task 14 moved `Wrap`/`Unwrap` into `internal/oauth2` |
| `cmd/hashpw` | — | **deleted**: miranda-auth has its own `hashpw` |
| `internal/users` | `httpapi`, `agent_loop`, `webui`, `telegram`, `cmd/miranda` | **stays**: HA, Telegram and display-name mappings (§3) |
| `internal/auth`, `internal/authclient`, `authtest` | everything | **stay** |
| `config.UserConfig.PasswordHash`, `config.WebAuthnConfig` (`webauthn:`) | only the deleted code | **removed** from the structs, `config/config.yaml.dist` (the section and its cross-references; the `users:` comment no longer names `password_hash`) and the docs (Task 18). The owner deletes them from the production config (Task 13b; owner decision 7, no start-up warning in Part 2). Should any be left behind, loading still works (Miranda's loader isn't strict): `TestLoad_ConfigWithoutTheRemovedAuthKeys` and `TestLoad_LeftoverRemovedAuthKeysAreIgnored` pin both. |
| `storage.keyring_sqlite_path`, `storage.webauthn_sqlite_path` | `internal/backup` | **stay, re-documented**: they now point at miranda-auth's database files, which Miranda never opens but its backup snapshots (`VACUUM INTO`, safe while miranda-auth has them open). Without this, nothing would back up the keyring after the cutover (decision D8). |
| `auth.mode` | `cmd/miranda` | **stays, remote only** (decision D9): default `remote`, `local` fails start-up with "auth.mode local was removed … redeploy the release tagged miranda-last-local-auth", anything else is rejected. `url` and `ca_cert` get loopback defaults. |

Tests removed with the deleted packages (they tested only that code): every `_test.go` under `internal/authlocal/` (`authenticator_test.go`, `helpers_test.go`, `keys_test.go`, `passkeys_test.go`, `passwords_test.go`, `sessions_test.go`), `internal/session/session_test.go`, `internal/keyring/{cache,crypto,service,store}_test.go`, `internal/webauthn/{ceremony,service,store}_test.go`, `internal/oauth2/crypto_compat_test.go`; in `cmd/miranda/auth_wiring_test.go` `TestBuildAuth_LocalModeIsAuthlocal` (with its nil-WebAuthn `Info` check from Task 8's review) and `TestWarnUnusedPasswordHashes`; in `internal/config/auth_config_test.go` `TestLoad_AuthLocalIgnoresRemoteFields` (replaced by `TestLoad_AuthLocalModeWasRemoved`).

- [ ] **Step 1: Delete the packages**

```bash
git rm -rq internal/authlocal internal/session internal/keyring internal/webauthn cmd/hashpw internal/oauth2/crypto_compat_test.go
```

- [ ] **Step 2: Drop `PasswordHash` from the test fixtures**

```bash
git grep -o 'PasswordHash: "x"' -- '*_test.go' | wc -l    # expect 44
perl -pi -e 's/, PasswordHash: "x"//g; s/PasswordHash: "x", //g' \
  internal/agent_loop/agent_loop_oauth_test.go internal/agent_loop/calendar_tools_test.go \
  internal/agent_loop/orchestrator_test.go internal/agent_loop/system_prompt_cache_test.go \
  internal/httpapi/characterization_test.go internal/httpapi/server_test.go \
  internal/httpapi/telegram_test.go internal/httpapi/upload_download_test.go internal/users/users_test.go
git grep -c 'PasswordHash' -- '*_test.go' ':!cmd/miranda'   # expect no output
```

- [ ] **Step 3: Config, wiring and comments**

`warnMissingAuthDatabases` (Task 8) stays, with both of its warnings ("does not exist", "cannot be read"), and loses its remote-mode check (there is no other mode); its doc comment loses "in remote mode", `TestWarnMissingAuthDatabases` loses its local-mode half and `TestWarnMissingAuthDatabases_UnreadableIsAWarn` its `cfg.Auth.Mode = config.AuthModeRemote` line (now the default).

`internal/webui/auth.go` drops the comments that describe the local implementation, among them the end of `handleLoginSubmit`'s doc comment (Task 9: "ErrInternal from the backend included (the local implementation returns it only if crypto/rand fails …)" becomes "miranda-auth's INTERNAL (ErrInternal) included").

~~~diff
diff --git a/cmd/miranda/auth_wiring.go b/cmd/miranda/auth_wiring.go
--- a/cmd/miranda/auth_wiring.go
+++ b/cmd/miranda/auth_wiring.go
@@ -7,26 +7,13 @@ import (
 	"io/fs"
 	"log/slog"
 	"os"
-	"slices"
 	"time"
 
 	"github.com/archer-developer/miranda/internal/auth"
 	"github.com/archer-developer/miranda/internal/authclient"
-	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/keyring"
-	"github.com/archer-developer/miranda/internal/session"
-	"github.com/archer-developer/miranda/internal/users"
-	"github.com/archer-developer/miranda/internal/webauthn"
 )
 
-// sessionTTL is how long a web UI login stays valid in local auth mode
-// (miranda-auth has its own session_ttl). Long-lived on purpose: this is a
-// home dashboard on a trusted LAN, not a public multi-tenant service, and
-// re-entering a password on every visit isn't worth the marginal security
-// gain here.
-const sessionTTL = 30 * 24 * time.Hour
-
 // usersCheckTimeout bounds the start-up GET /v1/users call.
 const usersCheckTimeout = 5 * time.Second
 
@@ -39,23 +26,14 @@ type authBackend struct {
 	keys     auth.KeyProvider
 }
 
-// buildAuth constructs the backend auth.mode selects. cleanup closes what
-// local mode opened (always safe to call).
-func buildAuth(cfg config.Config, registry *users.Registry, logger *slog.Logger) (backend authBackend, cleanup func(), err error) {
-	if cfg.Auth.Mode == config.AuthModeRemote {
-		backend, err := buildRemoteAuth(cfg.Auth, os.Getenv, logger)
-		return backend, func() {}, err
-	}
-	return buildLocalAuth(cfg, registry, logger)
-}
-
-// buildRemoteAuth builds the miranda-auth client. One *authclient.Client
-// is all four interfaces, so the Authenticator and the SessionValidator
-// share one introspection cache and Logout evicts from it (B-19).
-func buildRemoteAuth(cfg config.AuthConfig, getenv func(string) string, logger *slog.Logger) (authBackend, error) {
+// buildAuth builds the miranda-auth client. One *authclient.Client is all
+// four interfaces, so the Authenticator and the SessionValidator share one
+// introspection cache and Logout evicts from it (B-19). It makes no
+// network call: Miranda starts while miranda-auth is down.
+func buildAuth(cfg config.AuthConfig, getenv func(string) string, logger *slog.Logger) (authBackend, error) {
 	token := getenv(cfg.TokenEnv)
 	if token == "" {
-		return authBackend{}, fmt.Errorf("main: auth.mode remote: environment variable %s (auth.token_env) is empty", cfg.TokenEnv)
+		return authBackend{}, fmt.Errorf("main: environment variable %s (auth.token_env) is empty", cfg.TokenEnv)
 	}
 	caPEM, err := os.ReadFile(cfg.CACert)
 	if err != nil {
@@ -65,81 +43,12 @@ func buildRemoteAuth(cfg config.AuthConfig, getenv func(string) string, logger *
 		URL: cfg.URL, Token: token, CACertPEM: caPEM, CertSHA256: cfg.CertSHA256, Logger: logger,
 	})
 	if err != nil {
-		return authBackend{}, fmt.Errorf("main: auth.mode remote: %w", err)
+		return authBackend{}, fmt.Errorf("main: auth: %w", err)
 	}
 	logger.Info("auth: using miranda-auth", "url", cfg.URL, "cert_pinned", cfg.CertSHA256 != "")
 	return authBackend{authn: client, sessions: client, passkeys: client, keys: client}, nil
 }
 
-// buildLocalAuth is the in-process implementation: exactly Miranda's
-// behaviour before miranda-auth (internal/authlocal).
-func buildLocalAuth(cfg config.Config, registry *users.Registry, logger *slog.Logger) (backend authBackend, cleanup func(), err error) {
-	var closers []func()
-	cleanup = func() {
-		for _, c := range slices.Backward(closers) {
-			c()
-		}
-	}
-	defer func() {
-		if err != nil {
-			cleanup()
-		}
-	}()
-
-	// webauthnSvc stays a true nil interface (not a nil *webauthn.Service)
-	// when disabled, so authlocal's "WebAuthn != nil" check (which drives
-	// auth.Info.WebAuthnEnabled, and with it whether webui's passkey routes
-	// answer or 404) actually works — assigning a nil *webauthn.Service to
-	// an interface variable would produce a non-nil interface wrapping a nil
-	// pointer, the classic Go footgun.
-	var webauthnSvc authlocal.WebAuthn
-	if cfg.WebAuthn.Enabled {
-		if cfg.WebAuthn.RPID == "" || len(cfg.WebAuthn.RPOrigins) == 0 {
-			return authBackend{}, cleanup, fmt.Errorf("main: webauthn.enabled is true but rp_id/rp_origins are not configured")
-		}
-		webauthnStore, err := webauthn.Open(cfg.Storage.WebAuthnSQLitePath)
-		if err != nil {
-			return authBackend{}, cleanup, err
-		}
-		closers = append(closers, func() { _ = webauthnStore.Close() })
-
-		svc, err := webauthn.NewService(
-			cfg.WebAuthn.RPID, cfg.WebAuthn.RPDisplayName, cfg.WebAuthn.RPOrigins,
-			webauthnStore, webauthn.NewCeremonyStore(webauthnCeremonyTTL), registry,
-		)
-		if err != nil {
-			return authBackend{}, cleanup, fmt.Errorf("main: configure webauthn: %w", err)
-		}
-		webauthnSvc = svc
-	}
-
-	// The keyring is always on (no config toggle — see internal/keyring) so
-	// that a user's data-encryption key is available from their very first
-	// login, regardless of when this feature shipped relative to their
-	// account's creation.
-	keyringStore, err := keyring.Open(cfg.Storage.KeyringSQLitePath)
-	if err != nil {
-		return authBackend{}, cleanup, fmt.Errorf("main: configure keyring: %w", err)
-	}
-	closers = append(closers, func() { _ = keyringStore.Close() })
-	keyringService := keyring.NewService(keyringStore, keyring.NewCache())
-
-	deps := authlocal.Deps{
-		Users:     registry,
-		Passwords: authlocal.NewPasswords(cfg.Users),
-		Sessions:  session.NewStore(sessionTTL),
-		Keyring:   keyringService,
-		WebAuthn:  webauthnSvc,
-		Logger:    logger,
-	}
-	return authBackend{
-		authn:    authlocal.NewAuthenticator(deps),
-		sessions: authlocal.NewSessionValidator(deps.Sessions, deps.Users, deps.Keyring),
-		passkeys: authlocal.NewPasskeys(deps),
-		keys:     authlocal.NewKeyProvider(keyringService),
-	}, cleanup, nil
-}
-
 // checkAuthUsers logs a Warn for every users.yaml user the auth backend
 // doesn't know: they can't log in (extraction plan §3). Never fatal, and a
 // failed call is a Warn too, so Miranda starts while miranda-auth is down.
@@ -162,35 +71,14 @@ func checkAuthUsers(ctx context.Context, authn auth.Authenticator, configured []
 	}
 }
 
-// warnUnusedPasswordHashes logs, in remote mode, the users.yaml users that
-// still carry a password_hash: miranda-auth checks passwords now, so the
-// hash is ignored (and goes stale once a password changes there).
-func warnUnusedPasswordHashes(cfg config.Config, logger *slog.Logger) {
-	if cfg.Auth.Mode != config.AuthModeRemote {
-		return
-	}
-	var stale []string
-	for _, u := range cfg.Users {
-		if u.PasswordHash != "" {
-			stale = append(stale, u.Username)
-		}
-	}
-	if len(stale) > 0 {
-		logger.Warn("auth: users.yaml password_hash is ignored in auth.mode remote; remove it", "usernames", stale)
-	}
-}
-
-// warnMissingAuthDatabases logs, in remote mode, each of
-// storage.keyring_sqlite_path and storage.webauthn_sqlite_path that is set
-// but names no file or one Miranda cannot stat. In remote mode they point
-// at miranda-auth's databases only so that Miranda's backup snapshots them
-// (decision D8), and the backup skips a source it cannot stat without a
-// word: a typo in the path, or a data directory Miranda's user may not
-// read, would quietly stop backing up the keyring. Never fatal.
+// warnMissingAuthDatabases logs each of storage.keyring_sqlite_path and
+// storage.webauthn_sqlite_path that is set but names no file or one Miranda
+// cannot stat. They point at miranda-auth's databases only so that
+// Miranda's backup snapshots them (decision D8), and the backup skips a
+// source it cannot stat without a word: a typo in the path, or a data
+// directory Miranda's user may not read, would quietly stop backing up the
+// keyring. Never fatal.
 func warnMissingAuthDatabases(cfg config.Config, logger *slog.Logger) {
-	if cfg.Auth.Mode != config.AuthModeRemote {
-		return
-	}
 	for _, db := range []struct{ setting, path string }{
 		{"storage.keyring_sqlite_path", cfg.Storage.KeyringSQLitePath},
 		{"storage.webauthn_sqlite_path", cfg.Storage.WebAuthnSQLitePath},
diff --git a/cmd/miranda/auth_wiring_test.go b/cmd/miranda/auth_wiring_test.go
--- a/cmd/miranda/auth_wiring_test.go
+++ b/cmd/miranda/auth_wiring_test.go
@@ -13,9 +13,7 @@ import (
 
 	"github.com/archer-developer/miranda/internal/authclient"
 	"github.com/archer-developer/miranda/internal/authclient/authtest"
-	"github.com/archer-developer/miranda/internal/authlocal"
 	"github.com/archer-developer/miranda/internal/config"
-	"github.com/archer-developer/miranda/internal/users"
 )
 
 func bufferLogger() (*slog.Logger, *bytes.Buffer) {
@@ -32,9 +30,9 @@ func remoteConfig(t *testing.T, s *authtest.Server) config.AuthConfig {
 }
 
 // B-19: in remote mode all four interfaces are the one client.
-func TestBuildRemoteAuth_OneClientForAllFour(t *testing.T) {
+func TestBuildAuth_OneClientForAllFour(t *testing.T) {
 	s := authtest.New(t)
-	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
+	backend, err := buildAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
 	require.NoError(t, err)
 
 	client, ok := backend.authn.(*authclient.Client)
@@ -46,10 +44,10 @@ func TestBuildRemoteAuth_OneClientForAllFour(t *testing.T) {
 
 // The wired Authenticator's logout is seen by the wired SessionValidator
 // at once, end to end through the fake service.
-func TestBuildRemoteAuth_LogoutIsSeenByTheValidator(t *testing.T) {
+func TestBuildAuth_LogoutIsSeenByTheValidator(t *testing.T) {
 	s := authtest.New(t)
 	s.AddUser("alex", "Alex", "pw")
-	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
+	backend, err := buildAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
 	require.NoError(t, err)
 
 	sess, err := backend.authn.LoginPassword(context.Background(), "alex", "pw")
@@ -61,44 +59,23 @@ func TestBuildRemoteAuth_LogoutIsSeenByTheValidator(t *testing.T) {
 	require.Error(t, err)
 }
 
-func TestBuildRemoteAuth_Errors(t *testing.T) {
+func TestBuildAuth_Errors(t *testing.T) {
 	s := authtest.New(t)
 	cfg := remoteConfig(t, s)
 
-	_, err := buildRemoteAuth(cfg, func(string) string { return "" }, discardLogger())
+	_, err := buildAuth(cfg, func(string) string { return "" }, discardLogger())
 	require.ErrorContains(t, err, "TEST_MIRANDA_AUTH_TOKEN")
 
 	missing := cfg
 	missing.CACert = filepath.Join(t.TempDir(), "nope.pem")
-	_, err = buildRemoteAuth(missing, func(string) string { return "t" }, discardLogger())
+	_, err = buildAuth(missing, func(string) string { return "t" }, discardLogger())
 	require.ErrorContains(t, err, "auth.ca_cert")
 }
 
-func TestBuildAuth_LocalModeIsAuthlocal(t *testing.T) {
-	cfg := config.Default()
-	cfg.Storage.KeyringSQLitePath = filepath.Join(t.TempDir(), "keyring.db")
-	registry, err := users.NewRegistry(nil)
-	require.NoError(t, err)
-
-	backend, cleanup, err := buildAuth(cfg, registry, discardLogger())
-	require.NoError(t, err)
-	t.Cleanup(cleanup)
-	_, ok := backend.authn.(*authlocal.Authenticator)
-	require.True(t, ok)
-	_, ok = backend.keys.(*authlocal.KeyProvider)
-	require.True(t, ok)
-
-	// Passkeys are off by default: the WebAuthn dependency must be a true
-	// nil interface, not a nil *webauthn.Service, or Info reports them on.
-	info, err := backend.authn.Info(context.Background())
-	require.NoError(t, err)
-	require.False(t, info.WebAuthnEnabled)
-}
-
 func TestCheckAuthUsers_WarnsForUsersTheServiceLacks(t *testing.T) {
 	s := authtest.New(t)
 	s.AddUser("alex", "Alex", "pw")
-	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
+	backend, err := buildAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
 	require.NoError(t, err)
 	logger, logs := bufferLogger()
 
@@ -110,7 +87,7 @@ func TestCheckAuthUsers_WarnsForUsersTheServiceLacks(t *testing.T) {
 
 func TestCheckAuthUsers_OutageIsAWarnNotFatal(t *testing.T) {
 	s := authtest.New(t)
-	backend, err := buildRemoteAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
+	backend, err := buildAuth(remoteConfig(t, s), func(string) string { return s.Token }, discardLogger())
 	require.NoError(t, err)
 	s.SetDown(true)
 	logger, logs := bufferLogger()
@@ -121,19 +98,6 @@ func TestCheckAuthUsers_OutageIsAWarnNotFatal(t *testing.T) {
 	require.NotContains(t, logs.String(), "username=alex")
 }
 
-func TestWarnUnusedPasswordHashes(t *testing.T) {
-	cfg := config.Default()
-	cfg.Users = []config.UserConfig{{Username: "alex", PasswordHash: "$2a$x"}, {Username: "anna"}}
-
-	logger, logs := bufferLogger()
-	warnUnusedPasswordHashes(cfg, logger)
-	require.Empty(t, logs.String(), "local mode uses the hashes")
-
-	cfg.Auth.Mode = config.AuthModeRemote
-	warnUnusedPasswordHashes(cfg, logger)
-	require.Contains(t, logs.String(), "usernames=[alex]")
-}
-
 func TestWarnMissingAuthDatabases(t *testing.T) {
 	dir := t.TempDir()
 	keyring := filepath.Join(dir, "keyring.db")
@@ -144,10 +108,6 @@ func TestWarnMissingAuthDatabases(t *testing.T) {
 
 	logger, logs := bufferLogger()
 	warnMissingAuthDatabases(cfg, logger)
-	require.Empty(t, logs.String(), "local mode opens (and creates) its own files")
-
-	cfg.Auth.Mode = config.AuthModeRemote
-	warnMissingAuthDatabases(cfg, logger)
 	require.Contains(t, logs.String(), "level=WARN")
 	require.Contains(t, logs.String(), "setting=storage.webauthn_sqlite_path")
 	require.Contains(t, logs.String(), "does not exist")
@@ -173,7 +133,6 @@ func TestWarnMissingAuthDatabases_UnreadableIsAWarn(t *testing.T) {
 	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
 
 	cfg := config.Default()
-	cfg.Auth.Mode = config.AuthModeRemote
 	cfg.Storage.KeyringSQLitePath = keyring
 	cfg.Storage.WebAuthnSQLitePath = ""
 
diff --git a/cmd/miranda/main.go b/cmd/miranda/main.go
--- a/cmd/miranda/main.go
+++ b/cmd/miranda/main.go
@@ -69,11 +69,6 @@ const scheduleSweepInterval = time.Minute
 // due-task checks do, so this runs far less often (see sweepAnomalies).
 const anomalySweepInterval = time.Hour
 
-// webauthnCeremonyTTL bounds how long a pending passkey registration/login
-// ceremony (the gap between its begin and finish HTTP calls) stays valid —
-// comfortably above the WebAuthn library's own ~60s ceremony timeout.
-const webauthnCeremonyTTL = 2 * time.Minute
-
 // mcpConnectTimeout bounds a single MCP connection attempt (the initial
 // handshake), so a server that accepts the TCP connection but never answers
 // "initialize" can't hang mcp.Manager.KeepConnected's retry loop forever.
@@ -277,9 +272,9 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	// format-rule name fails the boot rather than surfacing on the first
 	// message that would have been masked. A nil redactor (redaction turned
 	// off) is a working pass-through, so every SetRedactor call below is
-	// unconditional. Note this is the *opposite* of the webauthnSvc case
-	// in auth_wiring.go's buildLocalAuth: there a nil pointer in an interface is a footgun, here it
-	// is the intended design — (*redact.Redactor).Redact has a nil-receiver
+	// unconditional. Note this is the *opposite* of the notifyForWebUI case
+	// further down: there a nil pointer in an interface is a footgun, here
+	// it is the intended design — (*redact.Redactor).Redact has a nil-receiver
 	// path, so the non-nil interface wrapping a nil pointer behaves exactly
 	// as a disabled redactor should.
 	redactor, err := redact.New(redact.Config(cfg.Redact))
@@ -353,19 +348,16 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 	if usersRegistry.Empty() {
 		logger.Warn("no users configured — the web UI is unreachable until config.yaml lists at least one account under `users:`")
 	}
-	warnUnusedPasswordHashes(cfg, logger)
 	warnMissingAuthDatabases(cfg, logger)
 
-	// auth.mode picks who verifies logins, validates sessions, manages
-	// passkeys and releases keys: in-process (local) or miranda-auth
-	// (remote, one authclient.Client for all four interfaces, so the
-	// Authenticator and SessionValidator share one introspection cache and
-	// Logout evicts from it — see internal/auth's package doc).
-	authStack, closeAuth, err := buildAuth(cfg, usersRegistry, logger)
+	// miranda-auth verifies logins, validates sessions, manages passkeys
+	// and releases keys: one authclient.Client for all four interfaces, so
+	// the Authenticator and SessionValidator share one introspection cache
+	// and Logout evicts from it (see internal/auth's package doc).
+	authStack, err := buildAuth(cfg.Auth, os.Getenv, logger)
 	if err != nil {
 		return err
 	}
-	defer closeAuth()
 	checkAuthUsers(ctx, authStack.authn, cfg.Users, logger)
 
 	tgClient, tgChats, tgSecret, err := setupTelegram(cfg.Telegram, cfg.Storage, logger)
@@ -386,8 +378,7 @@ func run(cfg config.Config, logger *slog.Logger, eventHub *hub.Hub, configDir st
 		return err
 	}
 	// notifyForWebUI stays a true nil interface (not a nil *notify.Service)
-	// when disabled — same footgun webauthnSvc's doc comment in
-	// auth_wiring.go explains: assigning a nil *notify.Service to a webui.Notify variable
+	// when disabled: assigning a nil *notify.Service to a webui.Notify variable
 	// directly would produce a non-nil interface wrapping a nil pointer,
 	// and webui.New's "notifySvc != nil" check to skip registering
 	// /api/notifications and /api/push/* would then never see it as nil.
@@ -1014,8 +1005,7 @@ func setupNotify(cfg config.NotifyConfig, storageCfg config.StorageConfig, logge
 // a nil Store/Service when cfg.Enabled is false — callers gate all other
 // OAuth2 wiring on that same flag rather than a nil check, mirroring
 // setupTelegram's shape. The Store is returned separately (rather than only
-// the Service) so run() can defer closing it, the same reason keyring.Open's
-// result is kept in run() directly instead of behind a similar helper.
+// the Service) so run() can defer closing it.
 func setupOAuth(cfg config.OAuthConfig, storageCfg config.StorageConfig, logger *slog.Logger) (*oauth2.Store, *oauth2.Service, error) {
 	if !cfg.Enabled {
 		return nil, nil, nil
diff --git a/config/config.yaml.dist b/config/config.yaml.dist
--- a/config/config.yaml.dist
+++ b/config/config.yaml.dist
@@ -57,27 +57,25 @@ server:
 storage:
   sqlite_path: "./data/miranda.db"
   memory_dir: "./data/memory"
-  # Separate small SQLite file for passkey credentials (see webauthn:
-  # below) — kept apart so wiping/backing up dialog history never touches
-  # registered passkeys, and vice versa. Only used if webauthn.enabled.
+  # miranda-auth's passkey database (<miranda-auth dir>/data/webauthn.db).
+  # Miranda never opens it; only backup: snapshots it (a missing file is
+  # skipped).
   webauthn_sqlite_path: "./data/webauthn.db"
-  # Separate SQLite file for scheduled tasks (see schedule: below) — same
-  # reasoning as webauthn_sqlite_path. Only used if schedule.enabled.
+  # Separate SQLite file for scheduled tasks (see schedule: below), kept
+  # apart from sqlite_path. Only used if schedule.enabled.
   schedule_sqlite_path: "./data/schedule.db"
-  # Separate SQLite file holding every user's wrapped master-key slots (see
-  # internal/keyring, docs/encryption.md — the keyring itself is always on,
-  # no config toggle). Unlike the other optional SQLite files above, losing
-  # this one is data-loss-equivalent to losing every piece of data
-  # encrypted under it — back it up at least as carefully as sqlite_path,
-  # not as an afterthought.
+  # miranda-auth's keyring database (<miranda-auth dir>/data/keyring.db),
+  # every user's wrapped master-key slots. Miranda never opens it; backup:
+  # snapshots it. Losing it is data-loss-equivalent to losing every piece of
+  # data encrypted under it, so point this at miranda-auth's real file.
   keyring_sqlite_path: "./data/keyring.db"
   # Separate SQLite file holding encrypted OAuth2 access/refresh tokens
   # (internal/oauth2, docs/adr/oauth2-layer.md) — one row per (username,
   # provider). Only used when oauth.enabled below is true.
   oauth_sqlite_path: "./data/oauth.db"
   # Separate SQLite file holding both the notification feed (see notify:
-  # below) and registered Web Push browser subscriptions — same isolation
-  # reasoning as webauthn_sqlite_path. The feed table is used whenever
+  # below) and registered Web Push browser subscriptions, kept apart from
+  # sqlite_path. The feed table is used whenever
   # notify.enabled; the subscriptions table only matters on top of that
   # when notify.web_push.enabled is also true.
   notify_sqlite_path: "./data/notify.db"
@@ -301,11 +299,11 @@ notify:
   # Optional Web Push (RFC 8291) delivery leg on top of the feed, so a
   # notification also reaches a subscribed browser as a real OS
   # notification — even with the tab/PWA closed. Off by default, same
-  # reasoning as webauthn/telegram above: the VAPID keypair is
+  # reasoning as telegram above: the VAPID keypair is
   # deployment-specific and there's no safe default to silently generate
   # (an auto-generated, unpersisted key would orphan every existing
   # subscription on the next restart). Needs HTTPS (or localhost), same as
-  # webauthn — front Miranda with a reverse proxy, or use server.tls above.
+  # passkeys — front Miranda with a reverse proxy, or use server.tls above.
   # Generate a keypair once with `go run ./cmd/miranda vapid-keys`; the
   # private half goes in the WEBPUSH_VAPID_PRIVATE_KEY environment
   # variable (see .env / README), never here.
@@ -315,7 +313,7 @@ notify:
     subject: "mailto:you@example.com" # or an https: URL
 
 # Periodic database + config backups (internal/backup) — off by default,
-# same reasoning as webauthn/telegram/oauth: dir is deployment-specific
+# same reasoning as telegram/oauth: dir is deployment-specific
 # (often an external disk mount), so there's no safe default to silently
 # start writing to. When enabled, every tick:
 #   - snapshots every storage.*_sqlite_path file that currently exists on
@@ -356,7 +354,7 @@ backup:
   retention_count: 7 # keep the 7 most recent daily archives; 0 = keep all
 
 # Optional generic OAuth2 authorization layer (internal/oauth2,
-# docs/adr/oauth2-layer.md) — off by default, same reasoning as webauthn/
+# docs/adr/oauth2-layer.md) — off by default, same reasoning as
 # telegram above: there's no safe auto-detected public_base_url. Lets
 # household members connect their own third-party account (Google Calendar
 # first) via the oauth_authorize tool + a callback route. The google_calendar
@@ -434,9 +432,8 @@ mcp:
       description: "Code execution sandbox (bash/python): calculations, file processing, PDF generation."
     # Example: a diary MCP server (github.com/archer-developer/miranda-diary)
     # that supports per-user encryption — encryption_key_allowed lets
-    # executeTool inject the calling user's unwrapped master key (see
-    # internal/keyring, docs/encryption.md — the keyring itself is always
-    # on) as a tool-call argument on every call to *this*
+    # executeTool inject the calling user's unwrapped master key (released
+    # by miranda-auth, see docs/adr/encryption.md) as a tool-call argument on every call to *this*
     # server specifically, and only this server; it's rejected at startup
     # (config.validateEncryptionKeyServers) unless url is "https://", since
     # sending real key material over plaintext HTTP would defeat the whole
@@ -551,22 +548,9 @@ web_ui:
   # which a Secure cookie would break.
   cookie_secure: false
 
-webauthn:
-  # Optional passwordless/biometric ("passkey") login — off by default,
-  # since there's no safe auto-detected rp_id/rp_origins for a given
-  # deployment. WebAuthn is a browser API that only works in a secure
-  # context (HTTPS, or http://localhost) — plain http://<lan-ip> will not
-  # work, even with this enabled; front Miranda with a reverse proxy that
-  # terminates TLS and point rp_id/rp_origins at *that* hostname, not at
-  # server.http_addr.
-  enabled: false
-  rp_id: "" # bare hostname, no scheme/port, e.g. "miranda.example.com" — changing this later orphans every registered passkey
-  rp_display_name: "Miranda"
-  rp_origins: [] # full origins the browser may reach Miranda through, e.g. ["https://miranda.example.com"]
-
 telegram:
-  # Optional Telegram bot channel — off by default, same reasoning as
-  # webauthn above: there's no safe auto-detected public_base_url. Needs
+  # Optional Telegram bot channel — off by default: there's no safe
+  # auto-detected public_base_url. Needs
   # HTTPS too; front Miranda with a reverse proxy and point public_base_url
   # at *that* hostname. Also needs TELEGRAM_BOT_TOKEN (from @BotFather) set
   # in the environment — see .env / README — and each household member who
@@ -696,29 +680,25 @@ redact:
   extra_patterns: []
   # - 'ACME-(\d{6})'
 
-# Who verifies logins, validates sessions, manages passkeys and releases
-# encryption keys.
-#   local  — in-process: users[].password_hash below, Miranda's own session
-#            store, data/keyring.db and data/webauthn.db (the default).
-#   remote — miranda-auth over HTTPS (a separate service on the same host).
-#            users[].password_hash and the webauthn section are then unused:
-#            the hashes, passkeys and keys live in miranda-auth.
+# miranda-auth (a separate service on the same host) verifies passwords and
+# passkeys, holds login sessions and releases encryption keys; Miranda keeps
+# its login page and cookie and relays to it over HTTPS. See
+# docs/adr/auth-service.md.
 auth:
-  mode: local
-  # remote only:
+  mode: remote   # the only mode ("local" was removed)
   url: "https://127.0.0.1:8795"         # miranda-auth's http_addr, https only
   token_env: MIRANDA_AUTH_CLIENT_TOKEN  # env var holding Miranda's client token
   # miranda-auth's self-signed data/tls/cert.pem, copied here. Its SANs must
   # include the host in url (127.0.0.1 and localhost by default).
-  ca_cert: "data/tls/miranda-auth-cert.pem"
+  ca_cert: "./data/tls/miranda-auth-cert.pem"
   # Optional second pin: SHA-256 of the certificate's DER bytes, hex
   # (`openssl x509 -in cert.pem -outform DER | sha256sum`). Empty = off.
   cert_sha256: ""
 
 # Web UI login is mandatory — with no users listed here, the dashboard is
-# unreachable (fails closed by design, not a bug). Generate a password hash
-# with `go run ./cmd/hashpw <password>`; plaintext passwords are never
-# stored anywhere.
+# unreachable (fails closed by design, not a bug). Passwords and passkeys
+# live in miranda-auth's own config and databases, not here; every username
+# here must also be one of miranda-auth's users.
 #
 # Username doubles as the canonical identity for history/memory
 # (data/memory/<username>.md). ha_user_id, if set, maps a Home Assistant
@@ -727,12 +707,9 @@ auth:
 # session — find it under that HA user's profile, or log the raw value
 # Miranda receives from HA and copy it here. telegram_name (only relevant
 # when telegram.enabled) does the same job for the Telegram channel: it's
-# this person's Telegram @username, with or without the leading "@". The
-# example hashes below are both for the password "555" — change them before
-# exposing this to anything but your own LAN.
+# this person's Telegram @username, with or without the leading "@".
 users:
   - username: alex
-    password_hash: "$2a$10$6MwP/mihjsXkugdv4NtBOezKCw0fHnOgepn9LJOPQyWkEr0WA8w2e" # "555"
     full_name: "Alex"
     avatar: "" # https URL, or a path served under /static/avatars/
     ha_user_id: ""
@@ -740,7 +717,6 @@ users:
     language: "be"
     timezone: "Europe/Minsk" # IANA timezone for scheduled tasks; defaults to server's local timezone
   - username: anna
-    password_hash: "$2a$10$cR6srtGvKY2swOq0Nd.lvuuplR.Retvj3PBX6PyLiFIzMBVE10FLi" # "555"
     full_name: "Anna"
     avatar: ""
     ha_user_id: ""
diff --git a/internal/config/auth_config_test.go b/internal/config/auth_config_test.go
--- a/internal/config/auth_config_test.go
+++ b/internal/config/auth_config_test.go
@@ -15,10 +15,13 @@ func loadYAML(t *testing.T, content string) (Config, error) {
 	return Load(path)
 }
 
-func TestDefault_AuthModeIsLocal(t *testing.T) {
-	cfg := Default()
-	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
-	require.Equal(t, "MIRANDA_AUTH_CLIENT_TOKEN", cfg.Auth.TokenEnv)
+func TestDefault_AuthIsRemoteOnLoopback(t *testing.T) {
+	require.Equal(t, AuthConfig{
+		Mode:     AuthModeRemote,
+		URL:      "https://127.0.0.1:8795",
+		TokenEnv: "MIRANDA_AUTH_CLIENT_TOKEN",
+		CACert:   "./data/tls/miranda-auth-cert.pem",
+	}, Default().Auth)
 }
 
 func TestLoad_AuthRemote(t *testing.T) {
@@ -42,11 +45,10 @@ auth:
 func TestLoad_AuthRejectsBadConfig(t *testing.T) {
 	for name, yaml := range map[string]string{
 		"unknown mode": "auth: {mode: ldap}",
-		"no url":       "auth: {mode: remote, ca_cert: c.pem}",
-		"plain http":   `auth: {mode: remote, url: "http://127.0.0.1:8795", ca_cert: c.pem}`,
-		"no host":      `auth: {mode: remote, url: "https://", ca_cert: c.pem}`,
-		"no token_env": `auth: {mode: remote, url: "https://127.0.0.1:8795", ca_cert: c.pem, token_env: ""}`,
-		"no ca_cert":   `auth: {mode: remote, url: "https://127.0.0.1:8795"}`,
+		"plain http":   `auth: {url: "http://127.0.0.1:8795"}`,
+		"no host":      `auth: {url: "https://"}`,
+		"no token_env": `auth: {token_env: ""}`,
+		"no ca_cert":   `auth: {ca_cert: ""}`,
 	} {
 		_, err := loadYAML(t, yaml)
 		require.Error(t, err, name)
@@ -54,8 +56,73 @@ func TestLoad_AuthRejectsBadConfig(t *testing.T) {
 	}
 }
 
-func TestLoad_AuthLocalIgnoresRemoteFields(t *testing.T) {
-	cfg, err := loadYAML(t, `auth: {mode: local, url: "not a url"}`)
+// Phase 5: local mode is gone, and a config that still asks for it fails
+// loudly with the way back, instead of quietly running remote.
+func TestLoad_AuthLocalModeWasRemoved(t *testing.T) {
+	_, err := loadYAML(t, `auth: {mode: local}`)
+	require.ErrorContains(t, err, "auth.mode local was removed")
+	require.ErrorContains(t, err, "miranda-last-local-auth")
+}
+
+// loadDir writes files into a fresh config directory and loads every
+// *.yaml in it in name order, as cmd/miranda does.
+func loadDir(t *testing.T, files map[string]string) (Config, error) {
+	t.Helper()
+	dir := t.TempDir()
+	for name, content := range files {
+		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
+	}
+	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
+	require.NoError(t, err)
+	return Load(paths...)
+}
+
+const strippedUsersYAML = `
+users:
+  - username: alex
+    full_name: "Alex"
+  - username: anna
+    telegram_name: "anna"
+`
+
+// Phase 5 removed users[].password_hash and the webauthn: section: a
+// production config directory stripped of them (the runbook's last step)
+// loads and keeps its users.
+func TestLoad_ConfigWithoutTheRemovedAuthKeys(t *testing.T) {
+	cfg, err := loadDir(t, map[string]string{
+		"config.yaml": "auth: {mode: remote}\n",
+		"users.yaml":  strippedUsersYAML,
+	})
+	require.NoError(t, err)
+	require.Equal(t, []UserConfig{
+		{Username: "alex", FullName: "Alex"},
+		{Username: "anna", TelegramName: "anna"},
+	}, cfg.Users)
+}
+
+// Leftover password_hash lines and a webauthn: section (in its own file or
+// in config.yaml) don't break loading: the loader isn't strict, so they are
+// ignored and the result equals the stripped directory's.
+func TestLoad_LeftoverRemovedAuthKeysAreIgnored(t *testing.T) {
+	stripped, err := loadDir(t, map[string]string{
+		"config.yaml": "auth: {mode: remote}\n",
+		"users.yaml":  strippedUsersYAML,
+	})
+	require.NoError(t, err)
+
+	leftover, err := loadDir(t, map[string]string{
+		"config.yaml": "auth: {mode: remote}\nwebauthn:\n  enabled: true\n  rp_id: \"miranda.example.com\"\n",
+		"users.yaml": `
+users:
+  - username: alex
+    full_name: "Alex"
+    password_hash: "$2a$10$abcdefghijklmnopqrstuuJ8eJ5Vb8fH3m8b7c1n0Q0yQ8a9j6G7y"
+  - username: anna
+    password_hash: ""
+    telegram_name: "anna"
+`,
+		"webauthn.yaml": "webauthn:\n  enabled: true\n  rp_origins: [\"https://miranda.example.com\"]\n",
+	})
 	require.NoError(t, err)
-	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
+	require.Equal(t, stripped, leftover)
 }
diff --git a/internal/config/config.go b/internal/config/config.go
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -27,7 +27,6 @@ type Config struct {
 	Tavily     TavilyConfig     `yaml:"tavily"`
 	TTS        TTSConfig        `yaml:"tts"`
 	WebUI      WebUIConfig      `yaml:"web_ui"`
-	WebAuthn   WebAuthnConfig   `yaml:"webauthn"`
 	Telegram   TelegramConfig   `yaml:"telegram"`
 	Notify     NotifyConfig     `yaml:"notify"`
 	Schedule   ScheduleConfig   `yaml:"schedule"`
@@ -39,22 +38,17 @@ type Config struct {
 	Users      []UserConfig     `yaml:"users"`
 }
 
-// Auth modes (AuthConfig.Mode).
-const (
-	// AuthModeLocal verifies logins in-process: password_hash from
-	// users.yaml, Miranda's own session store, keyring and passkeys
-	// (internal/authlocal).
-	AuthModeLocal = "local"
-	// AuthModeRemote delegates them to miranda-auth over HTTPS
-	// (internal/authclient).
-	AuthModeRemote = "remote"
-)
+// AuthModeRemote is the only auth mode: miranda-auth over HTTPS
+// (internal/authclient). The in-process "local" mode was removed in Plan C's
+// Phase 5; to run it, redeploy the release tagged miranda-last-local-auth.
+const AuthModeRemote = "remote"
 
-// AuthConfig selects who verifies logins, validates sessions, manages
-// passkeys and releases encryption keys (docs: the miranda-auth extraction
-// plan, Phase 3). Only Mode matters in local mode.
+// AuthConfig points Miranda at miranda-auth, which verifies logins,
+// validates sessions, manages passkeys and releases encryption keys
+// (docs/adr/auth-service.md).
 type AuthConfig struct {
-	// Mode is "local" (default) or "remote".
+	// Mode must be "remote" (the default). "local" is rejected with a
+	// pointer to the rollback tag instead of being silently ignored.
 	Mode string `yaml:"mode"`
 	// URL is miranda-auth's base URL, e.g. "https://127.0.0.1:8795".
 	// Must be https: passwords, PRF outputs and master keys cross it.
@@ -77,13 +71,12 @@ type AuthConfig struct {
 // user_id key regardless of whether a turn arrives via an authenticated web
 // UI session or via Home Assistant (in which case HAUserID, if set, is used
 // to map HA's speaker-recognition user id back to this Username — see
-// internal/users). Only Username and PasswordHash are required; the rest
-// are optional profile fields. PasswordHash is read by the local auth
-// implementation (internal/authlocal), not by internal/users.
+// internal/users). Only Username is required; the rest are optional
+// profile fields. Passwords and passkeys live in miranda-auth, which must
+// know every username listed here (start-up warns about any it doesn't).
 type UserConfig struct {
-	Username     string `yaml:"username"`
-	PasswordHash string `yaml:"password_hash"` // bcrypt, see internal/authlocal.HashPassword
-	FullName     string `yaml:"full_name,omitempty"`
+	Username string `yaml:"username"`
+	FullName string `yaml:"full_name,omitempty"`
 	// Avatar is either an http(s) URL, or a bare filename that must exist in
 	// StorageConfig.AvatarsDir (served at /static/avatars/<filename>).
 	Avatar   string `yaml:"avatar,omitempty"`
@@ -134,7 +127,7 @@ type ServerConfig struct {
 // TLSConfig optionally has Miranda terminate TLS itself, on its own
 // listener (Addr), in addition to — never instead of — the plain-HTTP
 // listener on ServerConfig.HTTPAddr; both run concurrently whenever TLS is
-// enabled. Off by default (like WebAuthnConfig/TelegramConfig): most
+// enabled. Off by default (like TelegramConfig): most
 // deployments that need a *trusted* certificate (for WebAuthn's RPOrigins,
 // a Telegram webhook, or a browser without a manual trust step) already
 // front Miranda with a reverse proxy that terminates one. This exists for
@@ -168,10 +161,10 @@ type StorageConfig struct {
 	MemoryDir  string `yaml:"memory_dir"`
 	// AvatarsDir is served at /static/avatars/ — see UserConfig.Avatar.
 	AvatarsDir string `yaml:"avatars_dir"`
-	// WebAuthnSQLitePath is a separate small SQLite file for passkey
-	// credentials (internal/webauthn) — kept apart from SQLitePath so
-	// changing/wiping the dialog history never touches registered passkeys
-	// (and vice versa). Only used when WebAuthnConfig.Enabled is true.
+	// WebAuthnSQLitePath is miranda-auth's passkey database
+	// (<miranda-auth dir>/data/webauthn.db). Miranda never opens it: only
+	// internal/backup snapshots it (VACUUM INTO, safe while miranda-auth
+	// has it open). A missing file is skipped.
 	WebAuthnSQLitePath string `yaml:"webauthn_sqlite_path"`
 	// TelegramChatsPath is a small JSON file mapping each Miranda username to
 	// the Telegram chat id learned the first time they message the bot (see
@@ -186,14 +179,12 @@ type StorageConfig struct {
 	// a household's pending reminders (and vice versa). Only used when
 	// ScheduleConfig.Enabled is true.
 	ScheduleSQLitePath string `yaml:"schedule_sqlite_path"`
-	// KeyringSQLitePath is a separate SQLite file holding every user's
-	// wrapped master-key slots (see internal/keyring). Unlike the other
-	// optional SQLite files above, losing this one is data-loss-equivalent
-	// to losing every piece of data encrypted under it — back it up at
-	// least as carefully as SQLitePath, not as an afterthought like
-	// ScheduleSQLitePath/WebAuthnSQLitePath. The keyring itself is always
-	// on (no config toggle — see internal/keyring), so this path is always
-	// in use.
+	// KeyringSQLitePath is miranda-auth's keyring database
+	// (<miranda-auth dir>/data/keyring.db), holding every user's wrapped
+	// master-key slots. Miranda never opens it: only internal/backup
+	// snapshots it. Losing it is data-loss-equivalent to losing every piece
+	// of data encrypted under it, so point this at miranda-auth's file:
+	// Miranda's backup is what keeps a copy.
 	KeyringSQLitePath string `yaml:"keyring_sqlite_path"`
 	// OAuthSQLitePath is a separate SQLite file for encrypted OAuth2
 	// access/refresh tokens (internal/oauth2) — kept apart from other stores
@@ -211,32 +202,6 @@ type StorageConfig struct {
 	NotifySQLitePath string `yaml:"notify_sqlite_path"`
 }
 
-// WebAuthnConfig controls optional FIDO2/passkey ("biometric") login,
-// implemented by internal/webauthn. Opt-in (Enabled defaults false)
-// because RPID/RPOrigins are inherently deployment-specific — there's no
-// safe auto-detected default, and getting them wrong doesn't just fail
-// gracefully: a stale RPID orphans every previously-registered passkey.
-//
-// WebAuthn is a browser API that only works in a secure context (HTTPS, or
-// http://localhost) — it does not work over plain HTTP on a LAN IP, even
-// with this enabled. Miranda does not terminate TLS itself; front it with a
-// reverse proxy (or similar) that does, and point RPID/RPOrigins at that
-// proxy's hostname, not Miranda's own http_addr.
-type WebAuthnConfig struct {
-	Enabled bool `yaml:"enabled"`
-	// RPID is the bare hostname passkeys are bound to — no scheme, no port
-	// (e.g. "miranda.example.com"). Changing this later orphans every
-	// credential registered under the old value.
-	RPID string `yaml:"rp_id"`
-	// RPDisplayName is shown to the user by their browser/OS during the
-	// registration and login ceremonies (e.g. "Miranda").
-	RPDisplayName string `yaml:"rp_display_name"`
-	// RPOrigins lists every full origin (scheme+host+port) browsers may
-	// legitimately reach Miranda through, e.g. ["https://miranda.example.com"].
-	// Must be non-empty for WebAuthn to work at all if Enabled.
-	RPOrigins []string `yaml:"rp_origins"`
-}
-
 // TelegramConfig controls the optional Telegram bot channel (see
 // internal/telegram and internal/httpapi's webhook handler). Incoming
 // messages arrive via a webhook Miranda registers with Telegram at startup,
@@ -244,12 +209,12 @@ type WebAuthnConfig struct {
 // forwarded to the same agent loop every other channel uses; replies go
 // back through the Bot API (Telegram never reads the webhook's HTTP
 // response body), not the HTTP response. Opt-in (Enabled defaults false)
-// for the same reason as WebAuthnConfig: PublicBaseURL is deployment-
-// specific and there's no safe default to guess.
+// because PublicBaseURL is deployment-specific and there's no safe default
+// to guess.
 //
 // Telegram requires an HTTPS webhook URL — Miranda does not terminate TLS
-// itself, so front it with a reverse proxy (the same one WebAuthnConfig
-// needs) and point PublicBaseURL at that proxy's hostname.
+// itself, so front it with a reverse proxy (the same one passkeys need)
+// and point PublicBaseURL at that proxy's hostname.
 //
 // The bot token (from @BotFather) is read from the TELEGRAM_BOT_TOKEN
 // environment variable, never config.yaml — same convention as
@@ -329,7 +294,7 @@ type NotifyConfig struct {
 // keypair once with `go run ./cmd/miranda vapid-keys`.
 //
 // Web Push only works in a secure browser context (HTTPS, or
-// http://localhost), same requirement as WebAuthnConfig — and on iOS
+// http://localhost), same requirement as passkeys — and on iOS
 // Safari specifically, only once the PWA has actually been added to the
 // home screen (iOS 16.4+); there is no code-level workaround for either
 // platform limitation.
@@ -713,7 +678,7 @@ type MCPServer struct {
 	TokenEnv string `yaml:"token_env,omitempty"`
 	Enabled  bool   `yaml:"enabled"`
 	// EncryptionKeyAllowed opts this server into receiving the calling
-	// user's unwrapped master key (see internal/keyring) as
+	// user's unwrapped master key (released by miranda-auth) as
 	// a tool-call argument — e.g. a diary MCP server that encrypts entries
 	// at rest. Only takes effect when URL is "https://" (see
 	// EncryptionKeyPermitted) — validated at config-load time
@@ -955,7 +920,7 @@ type TavilyConfig struct {
 
 // WebSearchToolConfig controls the web_search tool (internal/tools). Opt-in
 // (Enabled defaults false) since it needs a real Tavily API key, same
-// posture as TelegramConfig/WebAuthnConfig.
+// posture as TelegramConfig.
 type WebSearchToolConfig struct {
 	Enabled bool `yaml:"enabled"`
 	// MaxResults bounds how many results Tavily returns per search — kept
@@ -1206,7 +1171,7 @@ func Default() Config {
 			Servers: nil,
 		},
 		// Disabled by default — needs a real Tavily API key, same posture as
-		// TelegramConfig/WebAuthnConfig below.
+		// TelegramConfig below.
 		Tavily: TavilyConfig{
 			APIKeyEnv: "TAVILY_API_KEY",
 			WebSearch: WebSearchToolConfig{Enabled: false, MaxResults: 5},
@@ -1234,11 +1199,6 @@ func Default() Config {
 			LLMLogMaxBlocks: 20,
 			DefaultLanguage: "be",
 		},
-		// Disabled by default — see WebAuthnConfig's doc comment for why
-		// there's no safe auto-detected RPID/RPOrigins.
-		WebAuthn: WebAuthnConfig{
-			Enabled: false,
-		},
 		// Disabled by default — see TelegramConfig's doc comment for why
 		// there's no safe auto-detected PublicBaseURL.
 		Telegram: TelegramConfig{
@@ -1355,8 +1315,10 @@ func Default() Config {
 			ExtraPatterns: nil,
 		},
 		Auth: AuthConfig{
-			Mode:     AuthModeLocal,
+			Mode:     AuthModeRemote,
+			URL:      "https://127.0.0.1:8795",
 			TokenEnv: "MIRANDA_AUTH_CLIENT_TOKEN",
+			CACert:   "./data/tls/miranda-auth-cert.pem",
 		},
 		// No default Users: web UI login is mandatory and fails closed until
 		// config.yaml lists at least one account (see internal/users).
@@ -1474,25 +1436,26 @@ func Load(paths ...string) (Config, error) {
 	return cfg, nil
 }
 
-// validateAuth rejects an unknown auth.mode and an incomplete remote
+// validateAuth rejects a removed or unknown auth.mode and an incomplete
 // config at startup, instead of failing every login later.
 func validateAuth(a AuthConfig) error {
 	switch a.Mode {
-	case AuthModeLocal:
-		return nil
 	case AuthModeRemote:
+	case "local":
+		return fmt.Errorf("config: auth.mode local was removed; Miranda only runs against miranda-auth now " +
+			"(set auth.mode: remote). To run the in-process auth again, redeploy the release tagged miranda-last-local-auth")
 	default:
-		return fmt.Errorf("config: auth.mode %q is not one of %q, %q", a.Mode, AuthModeLocal, AuthModeRemote)
+		return fmt.Errorf("config: auth.mode %q is not %q", a.Mode, AuthModeRemote)
 	}
 	u, err := url.Parse(a.URL)
 	if err != nil || u.Scheme != "https" || u.Host == "" {
-		return fmt.Errorf("config: auth.mode remote needs auth.url as https://host:port, got %q", a.URL)
+		return fmt.Errorf("config: auth.url must be https://host:port, got %q", a.URL)
 	}
 	if a.TokenEnv == "" {
-		return fmt.Errorf("config: auth.mode remote needs auth.token_env")
+		return fmt.Errorf("config: auth.token_env is empty")
 	}
 	if a.CACert == "" {
-		return fmt.Errorf("config: auth.mode remote needs auth.ca_cert (miranda-auth's data/tls/cert.pem)")
+		return fmt.Errorf("config: auth.ca_cert is empty (miranda-auth's data/tls/cert.pem)")
 	}
 	return nil
 }
~~~


The two new config tests (end of `auth_config_test.go` above) load a config directory the way `cmd/miranda` does (every `*.yaml` in name order): one stripped of the removed keys, one with leftover `password_hash` lines and `webauthn:` sections in `config.yaml` and in a `webauthn.yaml` of its own.

Run: `go test ./internal/config/ -run 'TestLoad_(ConfigWithout|Leftover)' -v`
Expected: two `--- PASS`. They pass on the first run (they pin the non-strict loader); to see them fail, decode strictly in `Load` (`dec := yaml.NewDecoder(bytes.NewReader(data)); dec.KnownFields(true)`): `TestLoad_LeftoverRemovedAuthKeysAreIgnored` fails with `field webauthn not found in type config.Config`. Revert.

~~~diff
diff --git a/internal/agent_loop/agent_loop_keyprovider_test.go b/internal/agent_loop/agent_loop_keyprovider_test.go
--- a/internal/agent_loop/agent_loop_keyprovider_test.go
+++ b/internal/agent_loop/agent_loop_keyprovider_test.go
@@ -25,8 +25,7 @@ func (s *stubKeyProvider) Get(context.Context, string) ([]byte, error) {
 }
 
 // An unreachable auth service must fail an encrypted tool call outright,
-// never dispatch it without the key (extraction plan §4.4). The local
-// KeyProvider never returns such an error; Plan C's remote one can.
+// never dispatch it without the key (extraction plan §4.4).
 func TestExecuteTool_KeyServiceUnavailableFailsTheCall(t *testing.T) {
 	for _, keyErr := range []error{auth.ErrUnavailable, auth.Wrap(auth.ErrInternal, nil)} {
 		diary := mcptest.New("diary", llm.ToolDef{Name: "add_entry"}).WithResult("add_entry", "ok")
diff --git a/internal/agent_loop/orchestrator.go b/internal/agent_loop/orchestrator.go
--- a/internal/agent_loop/orchestrator.go
+++ b/internal/agent_loop/orchestrator.go
@@ -551,8 +551,8 @@ func (o *Orchestrator) Hub() *hub.Hub {
 
 // SetKeyProvider wires in where per-user data-encryption keys come from
 // (internal/auth.KeyProvider), mirroring SetTelegram/SetSchedule's
-// post-construction style — cmd/miranda always calls this once at startup,
-// since the keyring has no config toggle (see internal/keyring). Leaving it
+// post-construction style — cmd/miranda always calls this once at startup
+// with its miranda-auth client. Leaving it
 // uncalled — only ever true in tests that don't need it — means executeTool
 // never injects an encryption_key argument into any MCP tool call, even for
 // a whitelisted, https-only server — see docs/encryption.md. Pass untyped
diff --git a/internal/auth/auth.go b/internal/auth/auth.go
--- a/internal/auth/auth.go
+++ b/internal/auth/auth.go
@@ -1,19 +1,16 @@
 // Package auth is the seam between Miranda and whatever verifies its users:
 // password and passkey login, session validation, passkey management and
 // per-user encryption keys. internal/webui, internal/httpapi and
-// internal/agent_loop depend only on the interfaces here, never on
-// internal/session, internal/keyring or internal/webauthn.
+// internal/agent_loop depend only on the interfaces here.
 //
 // The interfaces are shaped after the miranda-auth HTTP contract (extraction
 // plan §4.2): opaque session tokens and ceremony ids, raw JSON for WebAuthn
 // options and credentials, key_bearing and expires_at on every session, and
-// one sentinel error per contract error code (see errors.go). Two
-// implementations exist; config auth.mode picks one:
-//   - internal/authlocal (local): in-process, wrapping Miranda's own
-//     packages with exactly the behaviour Miranda had before this seam;
-//   - internal/authclient (remote): miranda-auth over HTTPS.
+// one sentinel error per contract error code (see errors.go). The
+// implementation is internal/authclient: miranda-auth over HTTPS. (The
+// in-process internal/authlocal was removed in Plan C's Phase 5.)
 //
-// Requirement on the remote implementation: its Authenticator and
+// Requirement on the implementation: its Authenticator and
 // SessionValidator are built from one client sharing one introspection
 // cache, and Authenticator.Logout evicts the token from that cache. Two
 // clients, or two caches, would let a logged-out cookie keep validating
@@ -21,11 +18,10 @@
 // construction: one *authclient.Client implements all four interfaces.
 //
 // Callers pass the browser's WebAuthn JSON through unchanged, Miranda's
-// sibling fields (ceremonyId, nickname, credentialId) included. The local
-// implementation hands it to internal/webauthn as before; the remote one
-// (internal/authclient) strips those fields before sending the credential.
+// sibling fields (ceremonyId, nickname, credentialId) included;
+// internal/authclient strips those fields before sending the credential.
 //
-// This package imports nothing from Miranda, so both can depend on it.
+// This package imports nothing from Miranda.
 package auth
 
 import (
diff --git a/internal/auth/errors.go b/internal/auth/errors.go
--- a/internal/auth/errors.go
+++ b/internal/auth/errors.go
@@ -8,8 +8,7 @@ import (
 
 // One sentinel per miranda-auth error code (extraction plan §4.2), plus
 // ErrUnavailable for transport failures, which have no code. Callers test
-// them with errors.Is. An implementation that has no counterpart for a code
-// (the local one has no rate limit, for example) simply never returns it.
+// them with errors.Is.
 var (
 	ErrUnauthorizedClient = errors.New("auth: client not authorized")                  // UNAUTHORIZED_CLIENT
 	ErrForbidden          = errors.New("auth: forbidden for this client")              // FORBIDDEN
diff --git a/internal/authclient/keys.go b/internal/authclient/keys.go
--- a/internal/authclient/keys.go
+++ b/internal/authclient/keys.go
@@ -12,7 +12,7 @@ import (
 
 var _ auth.KeyProvider = (*Client)(nil)
 
-// keySize is a master key's length (internal/keyring: AES-256).
+// keySize is a master key's length (AES-256, miranda-auth's keyring).
 const keySize = 32
 
 // Get implements auth.KeyProvider: GET /v1/keys/{username}, on every call
diff --git a/internal/httpapi/auth_seam_test.go b/internal/httpapi/auth_seam_test.go
--- a/internal/httpapi/auth_seam_test.go
+++ b/internal/httpapi/auth_seam_test.go
@@ -1,8 +1,7 @@
 package httpapi
 
 // What authorize() does when the auth backend can't answer a session check
-// (ErrUnavailable, ErrInternal, ErrRateLimited), which the local
-// implementation never reports and Plan C's remote client will.
+// (ErrUnavailable, ErrInternal, ErrRateLimited).
 
 import (
 	"bytes"
diff --git a/internal/httpapi/server.go b/internal/httpapi/server.go
--- a/internal/httpapi/server.go
+++ b/internal/httpapi/server.go
@@ -257,8 +257,7 @@ var errUnauthorized = errors.New("httpapi: unauthorized")
 // writeAuthError answers an authorize failure: 401 for errUnauthorized,
 // 502 for a failed session check (extraction plan §4.4: an outage must not
 // look like a logout to the browser), logged with its error — never the
-// token, which no auth error carries. The local implementation only ever
-// fails a session check with auth.ErrInvalidSession.
+// token, which no auth error carries.
 func (s *Server) writeAuthError(w http.ResponseWriter, err error) {
 	if errors.Is(err, errUnauthorized) {
 		http.Error(w, "unauthorized", http.StatusUnauthorized)
diff --git a/internal/notify/store.go b/internal/notify/store.go
--- a/internal/notify/store.go
+++ b/internal/notify/store.go
@@ -73,7 +73,7 @@ type Store struct {
 }
 
 // Open creates (if needed) and opens the SQLite database at path, applying
-// the schema. Mirrors internal/schedule.Open/internal/webauthn.Open's shape.
+// the schema. Mirrors internal/schedule.Open's shape.
 func Open(path string) (*Store, error) {
 	if dir := filepath.Dir(path); dir != "." {
 		if err := os.MkdirAll(dir, 0o755); err != nil {
diff --git a/internal/oauth2/cache.go b/internal/oauth2/cache.go
--- a/internal/oauth2/cache.go
+++ b/internal/oauth2/cache.go
@@ -6,8 +6,7 @@ import (
 )
 
 // Cache holds each user's currently-valid access token in memory only, for
-// the current process's lifetime — mirrors internal/keyring/cache.go's
-// in-memory-only shape. Unlike keyring's Cache (which has no expiry
+// the current process's lifetime. Unlike a keyring cache (no expiry
 // concept at all, since a master key doesn't expire), Get here treats an
 // expired entry the same as a missing one: callers must never be handed a
 // token the provider will reject.
diff --git a/internal/oauth2/crypto.go b/internal/oauth2/crypto.go
--- a/internal/oauth2/crypto.go
+++ b/internal/oauth2/crypto.go
@@ -12,9 +12,9 @@ import (
 // tag appended) and the nonce. aad binds the ciphertext to its row (see
 // tokenAAD), so a row spliced into another's identity fails to open.
 //
-// A copy of internal/keyring's wrap, made when the keyring moved to
-// miranda-auth (extraction plan §3): the stored format is byte-for-byte the
-// same, so data/oauth.db written before the move still opens.
+// A copy of the former internal/keyring's Wrap, made when the keyring moved
+// to miranda-auth (extraction plan §3): the stored format is byte-for-byte
+// the same, so data/oauth.db written before the move still opens.
 func wrap(key, plaintext, aad []byte) (ciphertext, nonce []byte, err error) {
 	gcm, err := newGCM(key)
 	if err != nil {
diff --git a/internal/oauth2/masterkey.go b/internal/oauth2/masterkey.go
--- a/internal/oauth2/masterkey.go
+++ b/internal/oauth2/masterkey.go
@@ -6,8 +6,8 @@ import (
 	"os"
 )
 
-// masterKeySize is 32 bytes (AES-256), matching internal/keyring's own
-// master key size.
+// masterKeySize is 32 bytes (AES-256), the same size as a user's master
+// key in miranda-auth's keyring.
 const masterKeySize = 32
 
 // LoadMasterKey reads a base64-standard-encoded 32-byte AES-256 key from the
diff --git a/internal/oauth2/provider.go b/internal/oauth2/provider.go
--- a/internal/oauth2/provider.go
+++ b/internal/oauth2/provider.go
@@ -4,7 +4,7 @@
 // Calendar first, more later) can be wired in by adding one Provider entry
 // and one config.MCPServer.OAuthProvider reference — no new Go code per
 // provider. See docs/adr/oauth2-layer.md for the full design and the two
-// deliberate divergences from internal/keyring's per-user model: tokens are
+// deliberate divergences from the per-user keyring model: tokens are
 // encrypted under a server-held master key (not gated on keyring unlock, so
 // background refresh and scheduled tasks keep working), and MCP sessions are
 // multiplexed per (server, user) rather than sharing one connection with a
diff --git a/internal/oauth2/service.go b/internal/oauth2/service.go
--- a/internal/oauth2/service.go
+++ b/internal/oauth2/service.go
@@ -18,8 +18,8 @@ import (
 const defaultRefreshMargin = 5 * time.Minute
 
 // Service is the single entry point internal/httpapi and internal/mcp call
-// for everything OAuth2-related — mirrors internal/keyring.Service's role
-// of orchestrating a Store and a Cache behind one API.
+// for everything OAuth2-related, orchestrating a Store and a Cache behind
+// one API.
 type Service struct {
 	store         *Store
 	cache         *Cache
diff --git a/internal/oauth2/store.go b/internal/oauth2/store.go
--- a/internal/oauth2/store.go
+++ b/internal/oauth2/store.go
@@ -23,9 +23,9 @@ type Token struct {
 }
 
 // Store is a SQLite-backed persistence layer for encrypted OAuth2 tokens,
-// mirroring internal/keyring/store.go's exact Open/migrate/upsert pattern.
-// Kept in its own database file (config.StorageConfig.OAuthSQLitePath) for
-// the same isolation reasoning as keyring's own store: losing it is
+// with the same Open/migrate/upsert pattern as the other stores. Kept in
+// its own database file (config.StorageConfig.OAuthSQLitePath) for the same
+// isolation reasoning as the keyring's own store: losing it is
 // data-loss-equivalent to every household member having to re-authorize
 // every OAuth-gated MCP server.
 type Store struct {
@@ -86,8 +86,8 @@ func (s *Store) migrate(ctx context.Context) error {
 }
 
 // tokenAAD binds a wrapped token field to its own row identity (username,
-// provider, field name) as AES-GCM associated data — same reasoning as
-// internal/keyring's slotAAD: without this, a spliced ciphertext from a
+// provider, field name) as AES-GCM associated data — same reasoning as the
+// keyring's slot AAD (now miranda-auth's): without this, a spliced ciphertext from a
 // different row or field would decrypt undetected given the right key;
 // with AAD bound to identity, Unwrap fails loudly instead.
 func tokenAAD(username, provider, field string) []byte {
diff --git a/internal/users/users.go b/internal/users/users.go
--- a/internal/users/users.go
+++ b/internal/users/users.go
@@ -2,8 +2,8 @@
 // identity for history/memory: the same Username is used as the user_id
 // key in internal/history and internal/memory regardless of whether a turn
 // arrives via an authenticated web UI session or via Home Assistant — see
-// Registry.ResolveUserID. Password verification is not here: it lives
-// behind internal/auth (locally: internal/authlocal.Passwords).
+// Registry.ResolveUserID. Password verification is not here: miranda-auth
+// does it, behind internal/auth.
 package users
 
 import (
diff --git a/internal/webui/auth.go b/internal/webui/auth.go
--- a/internal/webui/auth.go
+++ b/internal/webui/auth.go
@@ -60,7 +60,7 @@ const errAuthUnavailableText = "auth service unavailable"
 // (extraction plan §4.4). Never a 401 or a redirect, which auth-fetch.js
 // treats as "logged out", so an outage doesn't throw every user back to the
 // login page. It logs the error (never the token: no auth error carries
-// it). The local implementation only ever returns ErrInvalidSession.
+// it).
 func (h *Handler) sessionCheckFailed(w http.ResponseWriter, err error) bool {
 	if errors.Is(err, auth.ErrInvalidSession) {
 		return false
@@ -225,9 +225,8 @@ const (
 // or oversized form, which never reaches the backend) with ?error=1, the
 // wrong-password message; a RATE_LIMITED refusal with
 // ?error=rate_limited&retry=N (minutes); every other failure with
-// ?error=unavailable ("auth service unavailable"), ErrInternal from the
-// backend included (the local implementation returns it only if
-// crypto/rand fails, which in practice it doesn't).
+// ?error=unavailable ("auth service unavailable"), miranda-auth's
+// INTERNAL (ErrInternal) included.
 func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
 	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormBytes)
 	if err := r.ParseForm(); err != nil {
@@ -295,8 +294,7 @@ func parseRetryMinutes(v string) int {
 // dropOrphanSession logs out a session the auth backend issued for a user
 // Miranda's registry doesn't know (a config mismatch; extraction plan
 // §5.2), so no session, and no unlocked key, is left behind that nothing
-// uses. Unreachable with the local implementation, which only knows
-// registry users.
+// uses.
 func (h *Handler) dropOrphanSession(ctx context.Context, sess auth.Session) {
 	h.logger.Warn("auth: login for a user missing from users.yaml, session dropped", "username", sess.User.Username)
 	if err := h.authn.Logout(ctx, sess.Token); err != nil {
@@ -359,8 +357,8 @@ func cookieMaxAge(expiresAt time.Time) int {
 // logged out.
 func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
 	if cookie, err := r.Cookie(auth.CookieName); err == nil {
-		// Logout also locks the user's master key (see
-		// authlocal.Authenticator.Logout for the exact rule).
+		// Logout also locks the user's master key when it ends their last
+		// key-bearing session (miranda-auth's rule).
 		if err := h.authn.Logout(r.Context(), cookie.Value); err != nil && !errors.Is(err, auth.ErrInvalidSession) {
 			h.logger.Warn("auth: logout failed, session kept", "error", err)
 			http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
diff --git a/internal/webui/auth_seam_test.go b/internal/webui/auth_seam_test.go
--- a/internal/webui/auth_seam_test.go
+++ b/internal/webui/auth_seam_test.go
@@ -1,10 +1,9 @@
 package webui
 
-// Tests for what the web UI does with the auth seam's answers that the
-// local implementation never gives (ErrUnavailable and the other backend
-// errors, a failing Info, a session for a user the registry doesn't know)
-// — Plan C's remote client will — plus the cookie lifetime and the login
-// options splice.
+// Tests for what the web UI does with the auth seam's failure answers
+// (ErrUnavailable and the other backend errors, a failing Info, a session
+// for a user the registry doesn't know), plus the cookie lifetime and the
+// login options splice.
 
 import (
 	"context"
diff --git a/internal/webui/view.go b/internal/webui/view.go
--- a/internal/webui/view.go
+++ b/internal/webui/view.go
@@ -120,8 +120,8 @@ type loginPageData struct {
 	StringsJSON template.JS
 	Error       bool
 	// Expired distinguishes a bounce-back from auth-fetch.js's global 401/403
-	// handler (session died server-side, e.g. a process restart wiped
-	// internal/session.Store's in-memory map) from a wrong-password Error —
+	// handler (session died server-side, e.g. a miranda-auth restart wiped
+	// its in-memory sessions) from a wrong-password Error —
 	// same alert box, a message that doesn't imply the user typed something
 	// wrong.
 	Expired bool
diff --git a/internal/webui/webauthn.go b/internal/webui/webauthn.go
--- a/internal/webui/webauthn.go
+++ b/internal/webui/webauthn.go
@@ -326,7 +326,7 @@ func (h *Handler) parseProbeRequest(w http.ResponseWriter, r *http.Request) (tok
 }
 
 // handleWebAuthnRegisterProbeBegin starts the follow-up assertion ceremony
-// (see internal/webauthn.Service.BeginKeyProbe) that captures a
+// (miranda-auth's POST /v1/webauthn/register/probe-begin) that captures a
 // just-registered passkey's PRF output, since registration alone doesn't
 // reliably return it across every browser/authenticator. Called by
 // webauthn.js's registerPasskey() immediately after register/finish
diff --git a/internal/webui/webui.go b/internal/webui/webui.go
--- a/internal/webui/webui.go
+++ b/internal/webui/webui.go
@@ -237,7 +237,7 @@ func New(h History, mem Memory, turns TurnTracker, notifySvc Notify, authn auth.
 	// passkey from the profile screen); login is of course the one pair
 	// that must be reachable while unauthenticated — it *is* a login
 	// mechanism. The probe pair is the PRF-capture follow-up ceremony (see
-	// internal/webauthn.Service.BeginKeyProbe). Every route is registered
+	// handleWebAuthnRegisterProbeBegin). Every route is registered
 	// always and gated per request by requirePasskeys (auth Info).
 	passkeyAPI := func(next http.HandlerFunc) http.Handler {
 		return handler.requirePasskeys(handler.requireAuthAPI(next))
~~~

- [ ] **Step 4: Tidy the module (removals only)**

```bash
go mod tidy
git diff --stat go.mod go.sum
```
Expected: only the go-webauthn lines (and the indirect modules only it needed) leave `go.mod`/`go.sum`; no other change: nothing is added, no version moves. On `master` `f831f67` that is `github.com/go-webauthn/webauthn` (direct) and the indirect `go-viper/mapstructure/v2`, `go-webauthn/x`, `google/go-tpm`, `philhofer/fwd`, `tinylib/msgp` in `go.mod`, and their `go.sum` lines plus the `google/go-tpm-tools` and `go.uber.org/mock` checksum lines tidy no longer needs. Check with `git diff go.mod go.sum | grep '^+[^+]'`: no output. This is the only `go.mod` change in the plan and it only removes.

- [ ] **Step 5: No reference to the deleted code is left**

```bash
grep -rnE 'internal/(keyring|session|webauthn|authlocal)\b|authlocal|keyring\.|session\.Store|hashpw|webauthn\.Service|webauthnSvc|AuthModeLocal' \
  --include='*.go' . | grep -v 'removed internal/session.Store.Create\|former internal/keyring\|removed in Plan C'
```
Expected: only `internal/config/config.go` (the storage paths' comments and default, which name miranda-auth's `keyring.db`), `internal/oauth2/masterkey.go` ("miranda-auth's keyring"), `cmd/miranda/auth_wiring.go` and `auth_wiring_test.go` (the missing-backup-source warning's comment and its test's `keyring.db`), `internal/authclient/authtest/binary.go` and `internal/backup/backup_test.go` (database file names).

- [ ] **Step 6: Gate**

Run: `make check` and `go mod tidy -diff` (`make check` now ends in `test-integration`: it needs `../miranda-auth`, or `MIRANDA_AUTH_SRC=<path>`, and prints the miranda-auth commit it builds)
Expected: exit status 0; gofmt/goimports change nothing (`git status` lists only this task's files), `golangci-lint` reports `0 issues.`, govulncheck reports `Your code is affected by 0 vulnerabilities.`, every package `ok` with the tests that need the real service run (they skip only without `MIRANDA_AUTH_BIN`), `go mod tidy -diff` prints nothing (after Step 4).

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -m "Remove the in-process auth implementation" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

### Task 18: Docs, the ADR, final verification and deploy

**Files:**
- Create: `docs/adr/auth-service.md`
- Modify: `README.md`, `docs/adr/encryption.md`, `docs/adr/oauth2-layer.md`, `internal/mcp/CLAUDE.md`, `internal/notify/CLAUDE.md`

**Dependencies:** Task 17 (Steps 1–4). Step 5, the Part 2 deploy, also needs Task 13b (the owner's production-config cleanup) and checks it mechanically first.

The README diff below also rewrites "Restoring from a backup" (review finding): after the cutover the archive's `keyring.db`/`webauthn.db` are miranda-auth's and are restored into `~/miranda-auth/data` with miranda-auth stopped (0600 files, 0700 directory, journals removed, then a restart that locks every key), and miranda-auth's own `config/config.yaml` and `.env` come from the owner's off-server copy (Task 12 Step 7), since the archive does not hold them. Its "Auth service" section also says that a session Miranda checked in the last 60 s keeps working during an outage, and names both of miranda-auth's login rate limits (the per-user one and `per_client_global_max`, 10 in this deployment) with the way out (passkey login; a miranda-auth restart); both points came from the final review of Part 1.

- [ ] **Step 1: The ADR**

`docs/adr/auth-service.md`:

```markdown
# Auth service (miranda-auth)

> Status: implemented. Miranda's side: `../../internal/auth` (the seam),
> `../../internal/authclient` (the client), `../../internal/webui` (the
> relays), `../../cmd/miranda/auth_wiring.go`. The service:
> [miranda-auth](https://github.com/archer-developer/miranda-auth). Design:
> the miranda-auth extraction plan and Plans A, B and C in the
> `miranda-baby-terminal` repository's `docs/plans/`.

## Decision

Passwords, passkeys, login sessions and the per-user keyring moved out of
Miranda into miranda-auth, a separate service on the same host, so the baby
terminal logs in with the same passwords and passkeys and the household has
one key store. It is not single sign-on: each app keeps its own login page
and its own host-only cookie (`miranda_session` here).

- **Trusted backends, static tokens.** Miranda calls miranda-auth over HTTPS
  with its own client token (`auth.token_env`), pinning miranda-auth's
  self-signed certificate (`auth.ca_cert`, optionally `auth.cert_sha256`).
  Browsers never talk to miranda-auth.
- **miranda-auth verifies every proof.** Miranda relays the password form
  and the browser's WebAuthn JSON (stripping its own `ceremonyId`,
  `nickname`, `credentialId` sibling fields) and never asserts a login
  itself.
- **One client, one cache.** One `*authclient.Client` implements
  `Authenticator`, `SessionValidator`, `PasskeyService` and `KeyProvider`.
  Positive introspections are cached 60 s; `Logout` evicts the token first,
  so a logged-out cookie stops working at once. `GET /v1/info` is cached
  60 s. Keys are never cached: every encrypted tool call asks
  `GET /v1/keys/{username}`.
- **Outages are not logouts.** Any session-check failure other than an
  inactive session answers `502` and keeps the cookie; the login page
  renders with "auth service unavailable" (status `502`), a password login
  redirects to `?error=unavailable`, and an encrypted tool call fails with
  "сервис авторизации недоступен" instead of running without the key. A
  cookie checked in the last 60 s keeps working through an outage.
- **Error codes.** Every contract code maps to its `internal/auth` sentinel.
  Codes that mean Miranda itself is misconfigured (`UNAUTHORIZED_CLIENT`,
  `FORBIDDEN`, `BAD_REQUEST`, `NOT_FOUND`) are also `ErrUnavailable` and are
  logged at Error, so a wrong client token never reads as a wrong password.
  The web UI shows `RATE_LIMITED` as "too many attempts, try again in N
  min" (N from `Retry-After`, rounded up), `LAST_KEY_SLOT` as `409` with a
  profile-screen message, `ORIGIN_NOT_ALLOWED` as `403`,
  `UNKNOWN_CREDENTIAL` as `404`.
- **Users.** `users.yaml` keeps the identity fields (HA, Telegram, display
  name, language, timezone); `password_hash` is miranda-auth's. Start-up
  lists miranda-auth's users and warns about any Miranda user it lacks.
- **Backups.** `storage.keyring_sqlite_path` and
  `storage.webauthn_sqlite_path` point at miranda-auth's database files;
  Miranda never opens them, its backup snapshots them (`VACUUM INTO`, safe
  while miranda-auth has them open).

## Consequences

- A miranda-auth restart locks every user's key (sessions and unlocked keys
  live in its memory). Until someone logs in to the web UI again, encrypted
  tools fail in every channel. A Miranda restart no longer locks keys.
- With production's `keys.lock_on_expiry: false`, a key stays unlocked from
  login until the logout of the user's last key-bearing session (also an
  expired one the reaper, every minute, hasn't removed yet; a session it
  already removed locks nothing) or a miranda-auth restart. Logging out of
  one of two live sessions no longer locks the key.
- Five wrong passwords for one user lock that user's password login for 15
  minutes; 10 failures across all users (unknown usernames included) lock
  every Miranda password login until the oldest of them is 15 minutes old
  (miranda-auth's `login_rate_limit.per_client_global_max: 10` for the
  `miranda` client). Passkey login is not rate-limited.
- The in-process implementation was removed. `auth.mode` stays in the
  config and accepts only `remote`; `local` fails start-up with a pointer
  to the rollback tag `miranda-last-local-auth`. Rolling back means
  redeploying that release (see Plan C's runbook), not a config flip.

## Tests

- `../../internal/authclient`: transport, pinning, error mapping, cache,
  relay shapes, against `authclient/authtest` (an in-memory fake of the
  HTTP contract with miranda-auth's strict decoding).
- `../../internal/webui/relay_test.go`: every §5.2 relay row end to end.
- Characterization tests (`../../internal/webui/characterization*_test.go`)
  and `../../test/integration/miranda_auth_test.go` run against the real
  miranda-auth binary: `make test-integration` (and `make check`, which
  runs it) builds it from the sibling repository and fails without it;
  plain `make test` skips them.
```

- [ ] **Step 2: The other docs**

~~~diff
diff --git a/README.md b/README.md
--- a/README.md
+++ b/README.md
@@ -483,21 +483,19 @@ with a reverse proxy instead and point those features at *its* hostname.
 
 Signing in is mandatory — no anonymous access, no opt-out. With no `users`
 configured, the dashboard is simply unreachable (fail-closed by design).
+Passwords and passkeys are checked by
+[miranda-auth](https://github.com/archer-developer/miranda-auth) (see
+below), which must list every user named here:
 
 ```yaml
 users:
   - username: alex
-    password_hash: "$2a$10$..." # go run ./cmd/hashpw <password>
     full_name: "Alex"
     ha_user_id: "" # links this account to HA's speaker recognition — see below
     telegram_name: "" # see Telegram bot
     language: "ru" # ru | be | en
 ```
 
-```bash
-go run ./cmd/hashpw 'your-password'
-```
-
 **Username is the canonical identity** — the same memory file and history
 rows are used whether someone talks to Miranda by logging into the web UI
 or by speaking through HA. `ha_user_id` bridges the two: HA sends its own
@@ -507,47 +505,46 @@ find the right value).
 
 ### Auth service (miranda-auth)
 
-By default (`auth.mode: local`) Miranda checks passwords, keeps login
-sessions, passkeys and the encryption keyring itself. With
-`auth.mode: remote` all of that lives in
-[miranda-auth](https://github.com/archer-developer/miranda-auth), a separate
-service on the same host that the baby terminal shares; Miranda keeps its
-login page and cookie and relays every login, session check, passkey call
-and key lookup to it over HTTPS:
+Passwords, passkeys, login sessions and the encryption keyring live in
+[miranda-auth](https://github.com/archer-developer/miranda-auth), a
+separate service on the same host that the baby terminal shares. Miranda
+keeps its login page and cookie and relays every login, session check,
+passkey call and key lookup to it over HTTPS:
 
 ```yaml
 auth:
-  mode: remote
   url: "https://127.0.0.1:8795"
   token_env: MIRANDA_AUTH_CLIENT_TOKEN   # Miranda's client token, in .env
-  ca_cert: "data/tls/miranda-auth-cert.pem"  # miranda-auth's data/tls/cert.pem
+  ca_cert: "./data/tls/miranda-auth-cert.pem"  # miranda-auth's data/tls/cert.pem
   cert_sha256: ""                        # optional extra pin
+storage:
+  # miranda-auth's databases: Miranda never opens them, its backup
+  # snapshots them.
+  keyring_sqlite_path: "/path/to/miranda-auth/data/keyring.db"
+  webauthn_sqlite_path: "/path/to/miranda-auth/data/webauthn.db"
 ```
 
-In remote mode `users[].password_hash` and the `webauthn` section are
-unused (passwords and passkeys are miranda-auth's), and every user in
-`users` must also exist in miranda-auth: start-up logs a warning for any
-that doesn't. While miranda-auth is unreachable, nobody can log in,
-pages answer `502` without logging anyone out, and encrypted tool calls
-fail instead of running without the key. A miranda-auth restart locks every
-user's key until they log in to the web UI again.
+Every user in `users` must also exist in miranda-auth: start-up logs a
+warning for any that doesn't. While miranda-auth is unreachable, nobody can
+log in, pages answer `502` without logging anyone out (a session Miranda
+checked in the last 60 seconds keeps working until that check expires), and
+encrypted tool calls fail instead of running without the key. A
+miranda-auth restart locks every user's key until they log in to the web UI
+again. Five wrong passwords for one user lock that user's password login
+for 15 minutes, and `login_rate_limit.per_client_global_max` failed
+password logins through Miranda (10 in this deployment), for any usernames,
+lock every password login until the oldest of them is 15 minutes old
+(miranda-auth's rate limits; a miranda-auth restart clears them). Passkey
+login is not limited.
 
 ### Passkey (WebAuthn) login
 
 Passwordless sign-in — Face ID, Touch ID, a phone's screen lock, a USB key —
-alongside the password form:
-
-```yaml
-webauthn:
-  enabled: true
-  rp_id: "miranda.example.com" # bare hostname, no scheme/port
-  rp_display_name: "Miranda"
-  rp_origins: ["https://miranda.example.com"]
-```
-
-Needs a secure context — HTTPS, or `http://localhost` for local dev — so
-these must point at whatever actually terminates TLS in front of Miranda.
-**Changing `rp_id` later orphans every registered passkey.**
+alongside the password form. Configured in miranda-auth (`webauthn.enabled`,
+`rp_id`, `rp_origins`); Miranda shows the passkey button whenever
+miranda-auth reports passkeys on. Needs a secure context — HTTPS, or
+`http://localhost` for local dev. **Changing `rp_id` later orphans every
+registered passkey.**
 
 Register from the web UI's profile screen; the login page then leads with
 whichever method (password or passkey) last worked on that browser,
@@ -558,8 +555,8 @@ tucking the other one behind a single click.
 Always-on per-user encryption for data handed to external MCP tools —
 today the [miranda-diary](https://github.com/archer-developer/miranda-diary)
 tool, but not tied to it specifically. Builds on passkey login above: a
-random master key is generated once per user and unlocked in memory at
-login, via a registered passkey's WebAuthn PRF output and/or your password
+random master key is generated once per user and unlocked in miranda-auth's
+memory at login, via a registered passkey's WebAuthn PRF output and/or your password
 as a fallback — never via the same hash your password is checked against.
 There's nothing to turn on for the keyring itself; what you do configure is
 which MCP servers are allowed to receive the key:
@@ -881,18 +878,39 @@ in scope for this pass.
 ### Restoring from a backup
 
 ```bash
+mkdir -m 700 /tmp/restore
 tar xzf miranda-20261009-120000.tar.gz -C /tmp/restore
 cat /tmp/restore/manifest.json          # sanity-check what's inside
 sqlite3 /tmp/restore/miranda.db 'PRAGMA integrity_check'  # should print "ok"
 
 systemctl --user stop miranda           # on the server: stop the running process first
-cp /tmp/restore/miranda.db ~/miranda/data/miranda.db
-cp /tmp/restore/webauthn.db ~/miranda/data/webauthn.db   # repeat per store that exists in the archive
+cp /tmp/restore/miranda.db ~/miranda/data/miranda.db     # repeat per Miranda store in the archive
 cp /tmp/restore/.env ~/miranda/.env
 cp -r /tmp/restore/config/. ~/miranda/config/
 systemctl --user start miranda
 ```
 
+`keyring.db` and `webauthn.db` in the archive are **miranda-auth's**
+databases (`storage.keyring_sqlite_path` and `storage.webauthn_sqlite_path`
+point at its files; Miranda never opens them). Restore them into
+miranda-auth's data directory with miranda-auth stopped, removing any
+journal left next to the old files first:
+
+```bash
+systemctl --user stop miranda-auth
+rm -f ~/miranda-auth/data/keyring.db-journal ~/miranda-auth/data/webauthn.db-journal
+install -m 600 /tmp/restore/keyring.db  ~/miranda-auth/data/keyring.db
+install -m 600 /tmp/restore/webauthn.db ~/miranda-auth/data/webauthn.db
+chmod 700 ~/miranda-auth/data
+systemctl --user start miranda-auth     # locks every key: everyone logs in once
+```
+
+The archive does not hold miranda-auth's own `config/config.yaml` (the
+users' password hashes, the clients, miranda-auth's `webauthn.rp_id`) or
+its `.env` (the client tokens): keep a copy of both outside the server
+(mode 600, in encrypted storage) and restore them from there. Without them
+the restored databases can't be used.
+
 ### Manual backups
 
 `miranda backup` runs one backup cycle and exits, without starting the full
diff --git a/docs/adr/encryption.md b/docs/adr/encryption.md
--- a/docs/adr/encryption.md
+++ b/docs/adr/encryption.md
@@ -1,5 +1,16 @@
 # Data encryption (keyring)
 
+> **Moved (Plan C, Phase 5):** the keyring, WebAuthn PRF plumbing and login
+> sessions now live in the separate miranda-auth service; see
+> [`auth-service.md`](auth-service.md). The design below is unchanged and
+> is what miranda-auth implements, but the `../../internal/keyring`,
+> `../../internal/webauthn` and `../../internal/session` paths it cites are
+> now that repository's `internal/keyring`, `internal/webauthn` and
+> `internal/sessions`. Miranda keeps only the injection side
+> (`Orchestrator.SetKeyProvider` with its miranda-auth client, below), and
+> `storage.keyring_sqlite_path` now points at miranda-auth's `keyring.db`
+> purely so Miranda's backup snapshots it.
+
 Optional per-user encryption of data Miranda's agent loop hands off to
 external tools — today the diary MCP tool
 ([miranda-diary](https://github.com/archer-developer/miranda-diary)), but
@@ -8,9 +19,9 @@ deep-dive; see `../../CLAUDE.md`'s "Data encryption (keyring)" section for a sho
 pointer back here, and `../../README.md`'s "Data encryption" subsection for the
 user-facing config walkthrough.
 
-Always on — no config toggle. Unlike `webauthn.enabled`/`telegram.enabled`
-(deliberate opt-in, since those need a deployment-specific secret/URL to be
-safe to turn on), the keyring itself needs nothing deployment-specific to
+Always on — no config toggle. Unlike miranda-auth's `webauthn.enabled` or
+`telegram.enabled` (deliberate opt-in, since those need a deployment-specific
+secret/URL to be safe to turn on), the keyring itself needs nothing deployment-specific to
 default on safely; what stays opt-in is which MCP servers are trusted to
 receive the unwrapped key (`mcp.servers[].encryption_key_allowed`, below).
 An earlier version gated the whole feature behind `keyring.enabled` — off
@@ -52,7 +63,7 @@ wrapped_password = AES-256-GCM(Argon2id(password, salt), K)
 - **Fallback unlock**: a KDF (Argon2id) over the user's plaintext password,
   which is only ever available transiently during a login POST and is never
   persisted, in any form, anywhere. Critically, this **must never reuse**
-  `config.UserConfig.PasswordHash` (the bcrypt hash `internal/authlocal.Passwords.Verify`
+  the bcrypt `password_hash` (now in miranda-auth's config, which verifies it
   checks logins against, persisted in config) — if an attacker with disk
   access could use that persisted hash to also unlock encrypted data, the
   whole point of a second factor would be defeated. The Argon2id derivation
@@ -168,7 +179,7 @@ memory=64MiB, parallelism=4, keyLen=32`. Deliberately **not** exposed as a
 config knob — this is security-sensitive and easy to misconfigure into
 uselessness (e.g. an admin setting `time=0`), with no real per-deployment
 reason to differ, unlike genuinely deployment-specific settings like
-`webauthn.rp_id`.
+miranda-auth's `webauthn.rp_id`.
 
 ## In-memory cache (`../../internal/keyring/cache.go`)
 
@@ -179,10 +190,11 @@ access, not a live memory-dump attacker), a key staying resident for as
 long as a user is logged in — anywhere, since the same K then becomes
 usable by HA voice/Telegram/scheduled-task turns for that same username,
 not just requests that happen to arrive through the web UI — is an
-accepted risk. Only two things ever clear an entry: explicit logout
-(`Service.Lock`, called from `../../internal/authlocal/authenticator.go`'s `Logout`,
-which `../../internal/webui/auth.go`'s `handleLogout` calls) or a
-process restart. There is deliberately no auto-lock sweep/ticker.
+accepted risk. Only two things ever clear an entry: the logout of the
+user's last key-bearing session (miranda-auth's `POST /v1/logout`, which
+`../../internal/webui/auth.go`'s `handleLogout` relays) or a miranda-auth
+restart. With production's `keys.lock_on_expiry: false` there is no
+auto-lock on expiry.
 
 ## WebAuthn PRF plumbing (`../../internal/webauthn`)
 
@@ -304,8 +316,9 @@ dispatch time.
 
 ## Injection at dispatch time (`../../internal/httpapi/agent_loop.go`)
 
-`Orchestrator.SetKeyProvider(auth.KeyProvider)` (cmd/miranda passes
-`authlocal.NewKeyProvider(*keyring.Service)`) and
+`Orchestrator.SetKeyProvider(auth.KeyProvider)` (cmd/miranda passes its
+`*authclient.Client`, which asks miranda-auth's `GET /v1/keys/{username}`
+on every call) and
 `Orchestrator.SetEncryptionKeyAllowedServers(map[string]string)` wire the
 feature in, mirroring `SetTelegram`/`SetSchedule`'s post-construction,
 config-gated style. Inside `executeTool`, immediately before the MCP call:
@@ -392,8 +405,8 @@ user's encryption gets turned on there, every call starts failing "must be
 
 | Field | Default | Notes |
 |---|---|---|
-| `storage.keyring_sqlite_path` | `./data/keyring.db` | Back up at least as carefully as `storage.sqlite_path`. |
-| `mcp.servers[].encryption_key_allowed` | `false` | Requires the same server's `url` to start with `https://`, checked at both config-load and connection time. Still independent of `webauthn.enabled` — a deployment can run passkeys without any server marked `encryption_key_allowed`, or vice versa (though PRF-based unlock obviously needs a registered passkey too). |
+| `storage.keyring_sqlite_path` | `./data/keyring.db` | Point it at miranda-auth's `data/keyring.db`: Miranda never opens it, only its backup snapshots it. Back it up at least as carefully as `storage.sqlite_path`. |
+| `mcp.servers[].encryption_key_allowed` | `false` | Requires the same server's `url` to start with `https://`, checked at both config-load and connection time. Still independent of miranda-auth's `webauthn.enabled` — a deployment can run passkeys without any server marked `encryption_key_allowed`, or vice versa (though PRF-based unlock obviously needs a registered passkey too). |
 | `mcp.servers[].encryption_key_arg` | `"encryption_key"` | The tool-call argument name that server's schema actually expects the key under (always sent lowercase hex-encoded, 64 chars for a 32-byte key). Only meaningful alongside `encryption_key_allowed: true`. The `miranda-diary` repo's tools expect `record_encryption_key`, not the default. |
 
 ## Known limitations / open risks
@@ -404,8 +417,8 @@ user's encryption gets turned on there, every call starts failing "must be
   login — worth a UI hint on the profile/security screen ("log in with
   your password once to enable encryption").
 - **No "change password" flow exists anywhere in this codebase today**
-  (passwords are set via `config.yaml`'s `password_hash`/`go run
-  ./cmd/hashpw`, not a web UI flow). Whoever adds one later must hook it to
+  (passwords are set via miranda-auth's `users[].password_hash` and its
+  `hashpw`, not a web UI flow). Whoever adds one later must hook it to
   re-wrap K under the new password-derived key (requires the cache to
   already be warm, same constraint `AddPasskeySlot` has) — otherwise a
   password change silently strands the password slot, and if it was the
diff --git a/docs/adr/oauth2-layer.md b/docs/adr/oauth2-layer.md
--- a/docs/adr/oauth2-layer.md
+++ b/docs/adr/oauth2-layer.md
@@ -1,7 +1,11 @@
 # Универсальный слой OAuth2-авторизации
 
 > Статус: реализовано (`../../internal/oauth2`, `../../internal/mcp`, `../../internal/httpapi`,
-> `../../internal/config`, `../../internal/keyring`, `../../internal/httpx`, `../../cmd/miranda`).
+> `../../internal/config`, `../../internal/httpx`, `../../cmd/miranda`).
+>
+> После выноса keyring в miranda-auth (Plan C, Phase 5) `Wrap`/`Unwrap`
+> скопированы в `../../internal/oauth2/crypto.go` (тот же формат, байт в
+> байт); упоминания `internal/keyring` ниже — история решения.
 > Первый потребитель — Google Calendar, но слой не завязан на Google:
 > подключение нового OAuth2-провайдера — это одна запись `oauth.providers` в
 > конфиге, без нового Go-кода для самого слоя авторизации (потребитель
diff --git a/internal/mcp/CLAUDE.md b/internal/mcp/CLAUDE.md
--- a/internal/mcp/CLAUDE.md
+++ b/internal/mcp/CLAUDE.md
@@ -13,7 +13,8 @@ whichever of the three behaviors apply:
    real `encryption_key` argument is injected server-side right before
    dispatch, on a local variable only — never mutating the `tc` that
    `history`/`llmtrace` already recorded. Server-wide grant. See
-   `internal/keyring/CLAUDE.md` and `docs/adr/encryption.md`.
+   `docs/adr/encryption.md` (the keyring itself lives in miranda-auth,
+   see `docs/adr/auth-service.md`).
 
 2. **Session-id injection** (`MCPServer.SessionIDTools`): Miranda's
    resolved conversation id is injected under `SessionIDArg()`,
diff --git a/internal/notify/CLAUDE.md b/internal/notify/CLAUDE.md
--- a/internal/notify/CLAUDE.md
+++ b/internal/notify/CLAUDE.md
@@ -74,7 +74,7 @@ two tools' zones of responsibility don't overlap.
 `/api/notifications*`/`/api/push/*` route. Watch the classic Go footgun here:
 `cmd/miranda`'s `notifyForWebUI` must stay a true nil interface, not a
 nil `*notify.Service` wrapped in one — see that variable's doc comment in
-`main.go`, same reasoning `webauthnSvc`'s already documents.
+`main.go`.
 
 Routes (`notifications.go`), all scoped to `currentUser(r)`, never a
 client-supplied id:
~~~

- [ ] **Step 3: Final verification**

Run: `make check` and `go mod tidy -diff`
Expected: as in every gate (exit status 0, vulncheck and the real-service tests included).

```bash
grep -rnE 'internal/authlocal|authlocal|cmd/hashpw|auth\.mode: local|webauthnSvc|internal/keyring/CLAUDE' \
  --include='*.md' --include='*.go' --include='*.yaml.dist' --include=Makefile . | grep -v 'removed\|Removed\|docs/adr/encryption.md:[0-9]:'
```
Expected: no output.

```bash
grep -n -E 'password_hash|^webauthn:|hashpw' config/config.yaml.dist
grep -rn -E '`webauthn\.(enabled|rp_id|rp_origins)`' --include='*.md' . | grep -v "miranda-auth's \`webauthn\|miranda-auth (\`webauthn\|docs/plans/"
```
Expected: no output (the removed keys are gone from the shipped config; where a doc still names a `webauthn.*` setting it is miranda-auth's).

- [ ] **Step 4: Commit**

```bash
git add docs/adr/auth-service.md README.md docs/adr/encryption.md docs/adr/oauth2-layer.md internal/mcp/CLAUDE.md internal/notify/CLAUDE.md
git commit -m "Document the auth service and drop local-auth docs" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

- [ ] **Step 5: Deploy Part 2 (the owner, after review and merge; needs Task 13b)**

On the host, the mechanical pre-deploy check that Task 13b was done (the new binary would load leftovers without complaint, Task 17's tests pin that, but they must not be there):

```bash
grep -rn -E 'password_hash|^webauthn:|^[[:space:]]+rp_(id|origins|display_name):' <MIRANDA_DIR>/config/   # must print nothing
grep -rn -E '^auth:|mode: remote|keyring_sqlite_path|webauthn_sqlite_path' <MIRANDA_DIR>/config/        # must list all four
```
If the first prints anything, do Task 13b first; do not deploy. Then (local) `./scripts/deploy.sh`.

- [ ] **Step 6: Post-deploy checks**

Note `since="$(date '+%Y-%m-%d %H:%M:%S')"` just before the deploy (Step 5), then:
```bash
journalctl --user -u miranda --since "$since" --no-pager | grep -i -e 'auth' -e fatal
```
Expected: one line containing `auth: using miranda-auth`; no `auth.mode local was removed`, and none of Task 12 Step 10's "must not appear" lines (`msg=fatal`, `unknown to the auth service`, `could not list the auth service's users`, `session check failed`, `the database file this setting names does not exist` / `cannot be read`, `authclient: miranda-auth refused Miranda's request`).

The deploy restarted Miranda, **not** miranda-auth, so this time nobody has to log in again: an encrypted diary call from Telegram works right after the deploy, without a new web login (R2). Then repeat Task 12 Step 11, items 1, 2, 3, 6 and 9, and the mandatory backup check:

```bash
cd <MIRANDA_DIR>
grep -rn -E '^[[:space:]]*(keyring|webauthn)_sqlite_path:' config/    # both under <MIRANDA_AUTH_DIR>/data/
./miranda backup
tar tzf "$(ls -t <BACKUP_DIR>/miranda-*.tar.gz | head -1)" | grep -cE '(^|/)(keyring|webauthn)\.db$'    # must print 2
```

- [ ] **Step 7: Sign-off and retention cleanup (the owner)** — **PENDING the owner's sign-off** (not done as of 2026-12-12; rule: not before several days of normal operation in remote mode)

When the owner is satisfied with Part 2 in production, the owner signs off in writing. Only then:
- Remove Miranda's own stale `<MIRANDA_DIR>/data/keyring.db` and `webauthn.db` (and any `-journal` next to them): copies of the keyring as of the cutover, which nothing reads any more (the storage paths point at miranda-auth's files). `rm -f <MIRANDA_DIR>/data/keyring.db* <MIRANDA_DIR>/data/webauthn.db*`; on an SSD `shred` gives no real guarantee, so rely on the disk's encryption where it has one. Never start a local-mode Miranda against new, empty paths afterwards: its keyring would start from nothing.
- Then, and not before, `~/precutover-<ts>`, `~/before-rollback-<ts2>` (if any) and `~/pre-phase5-config-<ts3>` may be deleted. Keep `<MIRANDA_DIR>/miranda.last-local-auth`, the `miranda-last-local-auth` tag and the off-server copy of miranda-auth's config and `.env` (Task 12 Step 7).

Deleting `~/precutover-<ts>` ends every rollback to local mode: it is the only local-mode config with the users' `password_hash` and `webauthn:` (Task 12 Step 13, point of no return).

---

## Decisions taken

Owner decisions (2026-12-11):
- **Phase 5 is in this plan, without a soak period** (executed 2026-12-12), gated on the owner's explicit confirmation after testing remote mode on the server (header, Task 12 Step 14, Part 2 banner).
- **Rollback after Phase 5** is redeploying the tagged release (`miranda-last-local-auth`, Task 13a) plus the config backup and copying the databases back, not a config flip.

Decisions taken in this plan (each can be revisited in review):
- **D1. One `*authclient.Client` implements all four interfaces.** B-19 then holds by construction; `cmd/miranda` wires that one value, and `TestBuildRemoteAuth_OneClientForAllFour` (renamed `TestBuildAuth_OneClientForAllFour` in T17) checks the four are the same value.
- **D2. Trust is `auth.ca_cert` (required) plus an optional `auth.cert_sha256` leaf pin.** miranda-auth's certificate is self-signed with `IsCA: true` and SANs `127.0.0.1`, `localhost`, so verifying against it as the only root works without `InsecureSkipVerify`. The pin adds a second check (and survives a CA file swapped on disk only together with the config). A regenerated certificate (miranda-auth regenerates only when its `tls.hosts` change) needs Task 12 Step 8 again.
- **D3. The login page during an outage renders the form with status 502 and the "unavailable" banner** (Plan B rendered the plain form for a failed cookie check, and bare text when `Info` failed). The passkey button is hidden then. A cookie whose state is unknown is kept.
- **D4. Misconfiguration codes are `ErrUnavailable`** (plus their own sentinel and an Error log), so a wrong or missing client token, a missing `key_release` or a version mismatch shows "auth service unavailable", never "wrong password" or a logout.
- **D5. No negative caching**, cache keys are SHA-256 of the token, values carry no token; a login primes the cache; `Info` is cached 60 s. A generation counter keeps an introspection that raced a logout from caching the logged-out token (`Logout` evicts before and after its call; `Validate` stores only if no evict happened since it started), and an `INVALID_SESSION` answer to any token-bearing call evicts that token, so the page guard and the API agree at once.
- **D6. The token variable is `MIRANDA_AUTH_CLIENT_TOKEN`**, not `MIRANDA_AUTH_TOKEN`, which is already `server.auth_token_env`'s default (Miranda's own bearer token).
- **D7. The real service runs as a subprocess (`MIRANDA_AUTH_BIN`), not as a Go dependency.** miranda-auth's packages are `internal/`, a module dependency would change `go.mod`, and a process with its own TLS and config is the deployment. `make test-integration` (and so `make check`, owner decision 2) builds it from `../miranda-auth` and fails without it; under plain `make test` those tests skip.
- **D8. Miranda's backup keeps covering the keyring.** From the cutover on, `storage.keyring_sqlite_path` and `storage.webauthn_sqlite_path` point at miranda-auth's files; Miranda never opens them in remote mode, and `internal/backup` snapshots them with `VACUUM INTO` (consistent while miranda-auth has them open). Without this, the cutover would silently stop backing up the only live keyring. Part 2 keeps both fields for exactly this. The owner confirmed it: miranda-auth gets no backup of its own (owner decision 1). The backup's connection opens miranda-auth's live files read-write with `busy_timeout` 5000 ms for the `VACUUM INTO`; at these sizes that is milliseconds and harmless to miranda-auth. Guards against a wrong path, which the backup would skip without a word: Miranda warns at start-up when either path names no file in remote mode (Task 8, `warnMissingAuthDatabases`), and `tar tzf` on a fresh archive is a mandatory runbook check (Task 12 Step 11, Task 13b Step 4, Task 18 Step 6). **Handled gap:** miranda-auth's own `config/config.yaml` (password hashes, clients, `rp_id`) and `.env` (client tokens) are not in Miranda's archive; the owner keeps a copy of both off the server in encrypted storage (Task 12 Step 7, with the restore procedure; README "Restoring from a backup", Task 18). miranda-auth itself is not changed.
- **D9. `auth.mode` stays after Part 2, accepting only `remote`** (now the default, with loopback defaults for `url` and `ca_cert`). `local` fails start-up with a message naming the rollback tag, instead of being silently ignored by the non-strict loader.
- **D10. `RATE_LIMITED` is shown in whole minutes, rounded up, 1–1440**, via `?error=rate_limited&retry=N`; the unverified username is never logged.
- **D11. E2 is pinned to miranda-auth's real behaviour**: logging out an expired session that the reaper (every minute) hasn't removed yet locks the key when it was the last key-bearing one; a session the reaper already removed locks nothing. The extraction plan's wording was updated to match (owner decision 6).
- **D12. `authtest` is an exported test-helper package** (`internal/authclient/authtest`), used by tests only; it imports nothing from Miranda (no cycle with `authclient`'s in-package tests). Its `Create` accepts any username so the former session-store call sites keep their shape.

## Decisions taken (owner, 2026-12-11)

The owner's answers to the open questions of the first draft, numbered as those questions were:

1. **Backups of miranda-auth's data:** no separate backup for miranda-auth. Decision D8 stands: Miranda's backup keeps snapshotting miranda-auth's `keyring.db`/`webauthn.db` through `storage.keyring_sqlite_path`/`storage.webauthn_sqlite_path`.
2. **The real-service tests:** `make check` runs `make test-integration` (Task 10 changes the `check` target to `fmt lint vulncheck test-integration`; `test-integration` already runs the whole `make test` suite). Without the sibling repository, `make check` and `make test-integration` **fail** with a message naming `MIRANDA_AUTH_SRC` (chosen over skipping, so that after Part 2 no one can pass `make check` without the web UI characterization tests); `make test` still runs without it and skips those tests.
3. **Login page status 502 during an outage (D3):** accepted as written.
4. **An ordinary 200 login page while `Info` is still cached during an outage, the error shown on submit:** accepted as written.
5. **The 60 s introspection cache (R4):** accepted as written; a session ended outside Miranda keeps working in Miranda for up to 60 s, keys are always checked live.
6. **E2 wording:** updated to miranda-auth's real behaviour, here (edge table E2, D11, Task 15) and in the extraction plan (§4.1, §4.2 logout row, §4.3): logging out an expired session that the reaper (every minute) hasn't removed yet **does** lock the key when it was the user's last key-bearing session; only a session the reaper has already removed locks nothing.
7. **Leftover YAML keys:** removed, not warned about. Task 17 removes `password_hash` and `webauthn:` from the config structs, `config.yaml.dist` and the docs, and pins that a config directory loads both without them and with leftovers (non-strict parsing); Task 13b is the owner's runbook for deleting them from the production config (backup first, restart check). No extra warning in Part 2. Part 1's start-up warning about leftover `password_hash` lines (Task 8, `warnUnusedPasswordHashes`) stays as it is, since Part 1 still has local mode.
8. **The global rate limit:** lowered from 50 to 10. It is miranda-auth's `login_rate_limit.per_client_global_max`, set in its config in Task 12 Step 6 (`max_failures` stays 5); the test helper's generated config (`authtest.BinaryConfig`, Task 10) uses 10 too. Consequence, checked against miranda-auth's `internal/ratelimit` and `internal/api/login.go`: 10 failed password logins through Miranda within a sliding 15 min window, across all usernames (unknown ones included), refuse every Miranda password login until the oldest of them is 15 min old; passkey login is unaffected (only the password-login handler uses the limiter); the baby terminal's client has its own count. miranda-auth's shipped default stays 50 unless the owner changes it in that repository (Task 12 Step 6 says where).

---

## Self-review

**Contract coverage:**

| Contract | Tasks / tests |
|---|---|
| C-1 | T3/T4 (`var _ auth.X = (*Client)(nil)`), T3 `TestLogout_EvictsTheCachedSession`, `TestLogout_FailureStillEvicts`, `TestLogout_EvictsBeforeTheCall`, `TestLogout_RacingIntrospectionIsNotCached` (+ mutation steps), T8 `TestBuildRemoteAuth_OneClientForAllFour`, `TestBuildRemoteAuth_LogoutIsSeenByTheValidator`, T9 `TestRelay_Logout` |
| C-2 | T3 `TestNew_ValidatesOptions`, `TestTLS_UntrustedCertificateIsUnavailable`, `TestTLS_FingerprintPin`, `TestDo_RedirectIsNotFollowed` (+ mutation); T1 `TestLoad_AuthRejectsBadConfig` (plain http); T10 `TestMirandaAuth_CertificatePin` (the real certificate, + mutation) |
| C-3 | T3 `TestErrors_EveryCodeMapsToItsSentinel`, `TestErrors_MisconfigurationIsLoggedWithoutSecrets`, `TestErrors_RateLimitedCarriesRetryAfter`, `TestErrors_UnusableResponsesAreUnavailable`, `TestErrors_ConnectionRefusedIsUnavailable`, `TestErrors_TimeoutIsUnavailable`, `TestErrors_EmptyMessageKeepsANonEmptyError`, `TestNew_NonPositiveTimeoutIsTheDefault` |
| C-4 | T3 `TestValidate_IntrospectsOnceThenUsesTheCache`, `TestValidate_CacheExpiresAfterTheTTL`, `TestValidate_InactiveAndEmptyAreInvalidSession`, `TestValidate_OutageIsUnavailableButTheCacheStillAnswers`, `TestInfo_IsCachedAndFailuresAreNot`, `TestCache_ConcurrentUseIsSafe`, `TestLogout_RacingIntrospectionIsNotCached`; T4 `TestPasskeys_InvalidSessionEvictsTheCachedSession` (+ mutation), `TestGet_ReturnsTheUnlockedKeyOnEveryCall`, `TestGet_EscapesTheUsername`, `TestGet_EmptyUsernameIsLockedWithoutACall` (+ mutations); T10 `TestMirandaAuth_KeyLookupEscapesTheUsername` |
| C-5 | T3 `TestPasskeyLogin_RelayShapes`; T4 `Test*_RelayShape(s)`; T9 `TestRelay_*` (every §5.2 row, exact-body `JSONEq` assertions, credential id `fb ff` so base64url and standard base64 differ, mutation steps); T10 `TestMirandaAuth_PasskeyWithPRF` (real service, + mutation) |
| C-6 | T1 `TestDefault_AuthModeIsLocal`, `TestLoad_AuthRemote`, `TestLoad_AuthRejectsBadConfig`; T8 `TestBuildRemoteAuth_Errors`, `TestBuildAuth_LocalModeIsAuthlocal`; T11 smoke |
| C-7 | T8 `TestCheckAuthUsers_WarnsForUsersTheServiceLacks`, `TestCheckAuthUsers_OutageIsAWarnNotFatal`, `TestWarnUnusedPasswordHashes`, `TestWarnMissingAuthDatabases`, `TestWarnMissingAuthDatabases_UnreadableIsAWarn`; T10 `TestMirandaAuth_UsersListsTheConfiguredUsers`; T11 smoke |
| C-8 | T7 `TestPasswordLogin_RateLimitedRedirectsWithTheMinutes`, `TestPasswordLogin_OnlyInvalidCredentialsIsAWrongPassword`, `TestLoginPage_RateLimitedText`, `TestPasskeyLoginFinish_StatusPerCode`, `TestPasskeyEndpoints_WebAuthnDisabledSinceInfoWasAnswered`, `TestPasskeyCeremonies_OriginNotAllowedIs403`, `TestProbeBegin_UnknownCredentialIs404`, `TestDeleteCredential_LastKeySlotIs409`, `TestLastKeySlotMessage_IsTranslated` (+ mutations M1–M5), the `auth-fetch.js` check script; T9 relay rows and `TestRelay_PasswordLogin_OversizedNeverReachesTheService`; T10 rate limit (with the page text) and origin (with the body) against the real service |
| C-9 | T5 `TestSessionCheckFailure_LogsTheErrorNeverTheToken`, `TestSessionCheck_InvalidSessionIsNotLogged`; T6 `TestAuthorize_SessionCheckFailureIsLoggedWithoutTheToken`; T3 `TestErrors_MisconfigurationIsLoggedWithoutSecrets`; T10 `requireNoSecrets` on Miranda's and miranda-auth's logs; T11 smoke; T12 Step 11 |
| C-10 | T5 `TestLoginPage_OutageShowsTheUnavailableBanner`, `TestLoginPage_DeadCookieIsAnOrdinaryLoginPage`, changed `TestSessionCheckFailure_Is502NeverALogout`; T10 `TestMirandaAuth_Outage` |
| C-11 | T10 (nine `TestMirandaAuth_*`, `TestStartBinary_RetriesWhenThePortIsTaken`; the `check` target, its missing-sibling failure and a real `make check` exit 0, Step 2); stubbed outages in T3, T4, T8, T9 |
| C-12 | T12 (Step 5 checked copy, Step 6: `allowed_origins` = Miranda's `rp_origins`, `per_client_global_max: 10` and the lockout note, Step 7 off-server copy of miranda-auth's config, Step 9 effective storage paths, Step 10 log of the current run and the failure → log line table, Step 11 per-origin checks with where a refusal shows, the archive compared with miranda-auth's live files, Step 13 exact rollback, point of no return) |
| C-13 | header, T12 Step 14, Part 2 banner, T13a; T17 `TestLoad_AuthLocalModeWasRemoved` |
| C-14 | T14 (`TestCrypto_CompatibleWithKeyring` before deletion), T17 (what-goes/what-stays table, `TestLoad_ConfigWithoutTheRemovedAuthKeys`, `TestLoad_LeftoverRemovedAuthKeysAreIgnored` + mutation, Step 5 grep), T18 Step 3 greps, T13b (production config), T18 Step 5 pre-deploy grep |
| C-15 | T15 (changed-assertion table), T16 (removed-test table), T17 (removed with packages) |
| C-16 | the gate step of every task (`make check`, which passes on `master` `f831f67`); T17 Step 4 (only the go-webauthn lines and the indirect modules only it needed leave) |

**Placeholders:** none in code. Every new file is given whole and every modified file as the exact diff from the verified scratch run; T17's fixture edit is a `perl` one-liner with its expected count (44) and a grep that must come back empty. The runbook uses only the placeholders listed in the header.

**Host details:** none. `grep -nE '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+|@[a-z0-9-]+\.' docs/plans/2026-12-11-miranda-auth-remote-client-plan.md` finds only loopback and test addresses (`127.0.0.1`), and the example domain `miranda.example.com` used by the tests.

**Flake check:** the race tests in T3 hold a request at a fixed point with channels (no sleeps), and `pause` releases it in `t.Cleanup` too, so a failed assertion leaves no goroutine blocked; the never-logged checks use strings that can't occur by accident (`Zq7-correct-horse-battery`, `secret-token-Zq7`, `cookie-secret-Zq7`); the expiry tests use a 1 s TTL and a 1.1 s wait with a 1-minute reaper (no race with the reaper); the cache-TTL tests move the client's clock instead of sleeping; ports for the real service come from the kernel (`127.0.0.1:0`), and a port another process took in between is retried on a new one (up to three starts, T10; checked with `-count=3` runs of three packages in parallel); the binary's readiness waits for its certificate and `/healthz` (20 s budget). One pre-existing flake is not this plan's: `internal/oauth2`'s `TestService_StartRefresher_RefreshesDueTokens` waits 1 s for a background refresh and failed twice under the full parallel `go test ./... -race` load of the replay (at T1 and at T16, neither of which touches `internal/oauth2`); re-run alone it passes, at those commits and on `master` `f831f67`.

**Type consistency, checked across tasks:**
- `authclient.{Client, Options, New, DefaultTimeout, SessionCacheTTL, InfoCacheTTL}`; unexported `do`, `responseError`, `retryAfter`, `pinnedTLS`, `configCodes`, `sessionCache{get,put,putIfCurrent,putLocked,current,evict}`, `doSession`, `infoCache`, `withoutField`, `tokenRequest`, `credentialRequest`, `optionsResponse`, `loginResponse`, `userJSON`, `keySize`; test-only `pause(t, c, path, before)` → `*pausing{arrived, unblock}` (T3), `recording`/`record` (T4);
- `authtest.{Server (URL, CertPEM, Token), New, Request, Response, AddUser, SetWebAuthn, SetSessionTTL, SetPasskeyUser, Respond, SetDown, Requests, Calls, Create, Live (T16), Expire, KeyUnlocked, Key, BinaryEnv, BinaryUser, BinaryConfig (SessionTTL from T15), Binary, StartBinary, Stop, Logs}`, unexported `startBinary`, `startAttempts`, `errPortTaken`, `pickPort` (T10);
- `config.{AuthConfig, AuthModeLocal (T1–T16), AuthModeRemote}`, `validateAuth`; test-only `loadYAML`, `loadDir`, `strippedUsersYAML` (T17);
- `cmd/miranda`: `authBackend`, `buildAuth`, `buildRemoteAuth`/`buildLocalAuth` (T8–T16; T17 folds them into `buildAuth(cfg.Auth, getenv, logger)`), `checkAuthUsers`, `warnUnusedPasswordHashes` (T8–T16), `warnMissingAuthDatabases` (T8; its remote-mode check is dropped in T17);
- `webui`: `(*Handler).sessionCheckFailed`, `passkeyLoginStatus`, `retryMinutes`, `parseRetryMinutes`, `maxRetryMinutes`, `loginPageData.{RateLimited, RateLimitedText}`, `maxLoginFormBytes`, `maxLoginUsernameBytes`, `maxLoginPasswordBytes` (T9); `auth-fetch.js` `requestPath`, `meansSessionExpired` (T7); test-only `bannerUnavailable`, `bannerWrongPassword`, `withLogs`, `liveStub`, `relayStack`, `charStack{handler, bin, client}` (T15), `newTestAuth`, `newHandlerWith(…, *authtest.Server, …)` (T16);
- `httpapi`: `(*Server).writeAuthError`; test-only `newAuthServer`, `sessionsOf` (T15);
- `oauth2`: `wrap`, `unwrap`, `newGCM` (T14);
- `test/integration`: `authStack{logs, bin, client, server, provider, diary}`, `lockedBuffer`, `(*authStack).requireNoSecrets` (T10);
- i18n keys `login_rate_limited` (`{minutes}`), `profile_passkey_last_slot`, `profile_passkey_origin_not_allowed` (T7).

**Ordering:** config and the fake first (T1, T2), the client bottom-up (T3, T4), the web UI and httpapi changes on stubs (T5–T7, independent of the client), then wiring (T8), relay tests over the real client (T9), the real service (T10), docs (T11), the owner's cutover (T12), the gate. Part 2: the rollback anchor first (T13a), the owner's production-config cleanup (T13b, before T18's deploy), the one live use of `internal/keyring` moved (T14), tests moved off the local stack (T15, T16) **before** anything is deleted (T17), docs last (T18).

**Hygiene:** `errors.AsType` (Go 1.26) where an error's type is read (`handleLoginSubmit`); no `go.mod`/`go.sum` change in Part 1; in Part 2 only the go-webauthn lines (and the indirect modules only it needed) leave `go.mod`/`go.sum`, nothing is added or bumped; deferred closes use `defer func() { _ = x.Close() }()`; `bodyclose` is satisfied (`//nolint:bodyclose` only where the WebSocket dial's response is closed later, as in the existing tests); every commit was gofmt/goimports-clean and lint-clean in the scratch run.

**Size:** 18 tasks, Task 13 in two parts (Tasks 12 and 13b are the owner's alone), under the ~25 limit. The largest are T17 (~4,800 deleted lines, ~200 changed) and T15 (~250 changed lines in tests).

## Execution record (Part 2)

Executed on Miranda `master` on 2026-12-12 (repository `miranda`); the cutover (Task 12) and Tasks 13a/13b ran the same day and Part 2 was deployed at `770c0d1`. The tag `miranda-last-local-auth` points at `b468ab2` (Part 1's tip, the last release that still has the local implementation). Where the code blocks of Tasks 14-18 above differ from these commits, the commits win. Each row's follow-up is what it changed relative to the plan's text for that task, read from `git show`.

| Task | Commits | Follow-up relative to the plan |
|---|---|---|
| 13a | tag `miranda-last-local-auth` -> `b468ab2` | The tag only; no code change. |
| 14 | `f8bcc9a`, follow-up `4995806` | `4995806` adds `TestUnwrap_GoldenVectorFromTheKeyringEra` to `internal/oauth2/crypto_test.go`: a vector produced by the keyring-era `Wrap`, never to be regenerated, so a self-consistent change to `wrap`/`unwrap` fails there instead of on tokens already in `data/oauth.db`. It survives Task 17 (that commit only rewords its comment). |
| 15 | `68e0ec6`, follow-up `d877a16` | `d877a16` makes the characterization helpers strict: `valid(t, ...)` and `keyUnlocked(t, ...)` fail the test on any error except `ErrInvalidSession` / `ErrKeyLocked` respectively, so an outage can no longer make a negative assertion pass; adds two authtest tests (`TestServer_CreatedUserHasNoPassword`: a `Create`d user logs in with neither `""` nor a password and has a locked key; `TestServer_CreateRejectsAnEmptyUsername`: `Create("")` is an error); the header comment now names the edges "E1, E2, E6, E7". |
| 16 | `756922d`, follow-up `ae0c313` | `ae0c313` adds the assertion `sessions.Live(token)` is true before the logout in `webui_test.go`, and three relay cases in `relay_test.go` that need no real binary: `login/finish` without a `ceremonyId` is 400 `missing ceremonyId` and sends no request; a `register/finish` service error (`REGISTRATION_FAILED`) is 400 `registration failed: m`; `DELETE /api/webauthn/credentials/!!` (not base64url) is 400 `invalid credential id` and sends no request. |
| 17 | `3cfa70e` | The deletion (75 files, `go.mod`/`go.sum` only lose lines). Beyond the plan: extra config tests (`TestDefault_AuthIsRemoteOnLoopback`, `TestLoad_AuthLocalModeWasRemoved`, `TestLoad_ConfigWithoutTheRemovedAuthKeys`, `TestLoad_LeftoverRemovedAuthKeysAreIgnored`, `TestLoad_ProductionShapedConfig`, helper `loadDir`) in `internal/config/auth_config_test.go`; comment-only deviations in `internal/webui/webui.go`, the JS files and the login template, `config/config.yaml.dist`, `internal/config/config.go` and `internal/oauth2/crypto_test.go` (the golden vector's comment now says "the former internal/keyring's Wrap"). |
| 18 | `71bf215`, follow-up `770c0d1` | See below. |

**Task 18, `71bf215`** (README, `docs/adr/auth-service.md`, `docs/adr/encryption.md`, `docs/adr/oauth2-layer.md`, `internal/mcp/CLAUDE.md`, `internal/notify/CLAUDE.md`, plus `internal/schedule/CLAUDE.md`, `internal/backup/backup.go`, `internal/config/config.go`). The commit message is only a subject line; the corrections below were found by diffing the plan's Task 18 text against the commit. Statements of the plan's text that were false for the code and were corrected:
- the ADR said the client "pins" the certificate; it trusts only `auth.ca_cert`, with `auth.cert_sha256` an optional extra pin, and `auth.token_env` defaults to `MIRANDA_AUTH_CLIENT_TOKEN`;
- the introspection cache entry lives 60 s or until the session expires, if sooner, and `Logout` evicts before and after its call (not only first);
- the outage banner reads "sign-in service is unavailable", not "auth service unavailable";
- `RATE_LIMITED` is shown on the login page as "too many failed sign-in attempts, try again in N min";
- `keys.lock_on_expiry` is `true` in miranda-auth's built-in default (production sets `false`);
- the rate limits refuse (not "lock") password logins in a sliding 15-minute window, `per_client_global_max` is 50 as shipped and 10 in this deployment, and a miranda-auth restart clears the counts;
- a miranda-auth restart also ends every session; a Miranda restart locks nothing;
- the start-up warning for a storage path, and the fact that miranda-auth's own `config/config.yaml` and `.env` are not in the archive, are stated in the ADR; the README gets `mkdir -m 700 /tmp/restore`, restores miranda-auth's two databases with `install -m 600` and `chmod 700`, and says the archive's `keyring.db`/`webauthn.db` are miranda-auth's;
- the rollback paragraph names the real procedure (copy the databases back with `cmp` and `integrity_check`, restore the config directory, redeploy the tagged release, check the journal no longer shows `auth: using miranda-auth`, only then disable miranda-auth) instead of "redeploy that release".
Extra stale-comment fixes: `internal/config/config.go` (two comments that cited `WebAuthnSQLitePath`), `internal/backup/backup.go` (the `sources` comment), `internal/notify/CLAUDE.md`, and `internal/schedule/CLAUDE.md` (it still named WebAuthn as an opt-in feature).

**Task 18, `770c0d1`** (six accuracy fixes D1-D6 from the final review; the commit message is a subject line only, so the D numbers are the order of the diff's fixes, not labels taken from the commit):
- D1 `README.md`: a paragraph that the archive does not hold miranda-auth's certificate (`data/tls/cert.pem`, `key.pem`) nor Miranda's copy (`auth.ca_cert`), and that on a new host `auth.ca_cert` and `auth.cert_sha256` stop matching unless the certificate is kept with the off-server copy or the new `cert.pem` is copied over and the pin updated.
- D2 `docs/adr/auth-service.md`: the outage text is precise about the banner: status `502` when the login page's own session check or `GET /v1/info` fails, status `200` after a password login redirected to `?error=unavailable`, and a normal page for a visit without a cookie while `Info` is still cached (60 s).
- D3 `docs/adr/auth-service.md`: after a miranda-auth restart a user's encrypted tool calls go out without the key (an encryption-aware server such as the diary rejects them; only an outage stops the dispatch), and Miranda's 60 s cache can still accept a cookie miranda-auth no longer knows.
- D4 `docs/adr/auth-service.md`, `cmd/miranda/auth_wiring.go`: the start-up warning is `os.Stat`-based ("cannot stat", e.g. a directory Miranda's user may not search); a file that exists but is unreadable passes it and the backup then fails loudly at `VACUUM INTO`.
- D5 `docs/adr/encryption.md`, `config/config.yaml.dist`: with miranda-auth's default `keys.lock_on_expiry: true` the expiry of the last key-bearing session also locks the key; `oauth.db` (not `keyring.db`) is the one encrypted under `OAUTH_MASTER_KEY` in `.env`.
- D6 `docs/adr/encryption.md`: `WebAuthnEnabled` comes from miranda-auth's `webauthn.enabled`.

**Production facts (no hosts, paths or secrets).** The cutover ran with the runbook (Task 12) as written, with these adaptations that other owners must know:
- The live host has no `sqlite3` CLI. `python3`'s `sqlite3` module was used for the `integrity_check` and the archive/live/stale comparisons (Steps 5, 11 and 13 use `sqlite3` in this plan).
- The live Miranda config directory had no `config.yaml`. A new `auth.yaml` holds the `auth:` and `storage:` sections; `webauthn.yaml` was deleted in Task 13b.
- `login_rate_limit.per_client_global_max: 10` was added to miranda-auth's config (Task 12 Step 6, owner decision 8).
- The off-server copy of miranda-auth's `config/config.yaml` and `.env` was made (Task 12 Step 7).
Placeholders for every real value stay `<MIRANDA_HOST>`, `<SSH_LOGIN>`, `<MIRANDA_DIR>`, `<MIRANDA_AUTH_DIR>`.

**Pending (owner):** Task 18 Step 7, the retention cleanup: deleting Miranda's stale `<MIRANDA_DIR>/data/keyring.db` and `webauthn.db`, and later the pre-cutover backups (`~/precutover-<ts>` and the other safety copies). It awaits the owner's sign-off, **not before several days of normal operation** in remote mode. Until then the rollback in Task 13a Step 3 still has everything it needs.

## Review log

2026-12-11: five reviewers (state completeness, blast radius, migration safety, task dependencies, logic) reviewed the first full draft. Every finding was addressed in this revision or consciously accepted:
- **Cache correctness:** a generation counter so a racing introspection can't re-cache a logged-out token, `Logout` evicts before and after its call, and `INVALID_SESSION` from any token-bearing call evicts (T3, T4; tests that fail under the listed mutations).
- **Password login:** only `ErrInvalidCredentials` reads as a wrong password; every other failure is "unavailable" (T7).
- **Backup and restore:** the off-server copy of miranda-auth's config and `.env` (T12 Step 7, D8), the README restore section rewritten (T18), mandatory `tar tzf` checks (T12 Step 11, T13b Step 4, T18 Step 6), the start-up warning for a storage path that names no file (T8), retention and cleanup of Miranda's stale databases (T18 Step 7), the `VACUUM INTO` note (D8).
- **`allowed_origins`** equal to Miranda's `rp_origins`, with a per-origin smoke check (T12 Steps 6 and 11).
- **Rollback:** exact config restore commands and checks before disabling miranda-auth, what the restore reverts and how to merge, `setcap` and the deploy order, the full sequence repeated in T13a Step 3, the point of no return and retention (T12 Step 13, T13a).
- **Abort path** before Step 10; runbook command fixes (token grep and count, trailing newline, `cmp` before `integrity_check`, hard stop on a missing database); the announcement moved before the first restart.
- **Task structure:** Task 13 split into 13a and 13b, the dependencies and File Structure table fixed, the T18 pre-deploy grep.
- **Documentation:** the strict-decoding claims corrected (the credential is a raw JSON value; exact-body assertions pin it), authtest's differences from the real service listed, R4 and Step 12 reworded, the lockout through the shared cap documented with its recovery.
- **Tests:** `StartBinary` retries a port taken in between; `make test-integration` prints the miranda-auth commit it builds.
- **Base:** rebased onto `master` `f831f67` (dependency bump); `make check`, vulncheck included, now passes and is the gate.

Accepted, not changed:
- **No mandatory reverse-proxy `limit_req`** on `POST /login`: it is described as an option (T12 Step 6); the household-wide lockout through the shared cap of 10 stays as owner decision 8 chose it, with passkey login and a miranda-auth restart as the way out.
- **No change to miranda-auth** (its shipped cap of 50, a backup of its own): out of scope; the off-server copy of its config is a runbook step.
- **authtest keeps the credential a raw JSON value**, as miranda-auth does, instead of decoding it strictly: the relay tests' exact-body assertions catch a forgotten sibling field (T9 mutation).
- **`GET /v1/keys` evicts nothing on errors**: it carries no session token.
- Owner decisions 1–8 are unchanged.

2026-12-12: **Part 1 executed** (Tasks 1–11) on Miranda's branch `auth-remote-client`: 19 commits on `master` `f831f67`, tip `b468ab2`, one implementer per task followed by a spec review and a code-quality review, then a final review of the whole branch: **verdict READY**. This revision makes Tasks 1–11 match that branch (each task now shows its end state: the task's commit plus its follow-ups) and re-verifies Part 2 on top of it. The follow-ups, by task:
- **T2** `2abdf83`: authtest rejects trailing data after the body (as miranda-auth's `decodeJSON`); the token test covers a missing header and a lower-case `bearer`; the package doc lists the further deliberate differences from the real service.
- **T3** `a417f18` (and `TestLogout_EvictsBeforeTheCall` in `68912cd`): the client never follows a redirect; an empty error message still gives a non-empty error; a negative `Timeout` is the default; the test helper became `pause(t, c, …)` with `unblock` released in `t.Cleanup`. **Plan text corrected:** Step 5's first mutation fails only `TestLogout_EvictsBeforeTheCall` (the `defer` evict keeps the other two passing); the plan had predicted two other tests.
- **T4** `65a8da9`: `TestGet_EscapesTheUsername` could not fail (authtest records the decoded path); it now checks the path on the wire with `a/b c?d`; `Get("")` is `ErrKeyLocked` without a request. Mutation steps added.
- **T7** `a6c17dc`: a passkey `403` no longer logs the profile screen out (`auth-fetch.js`), `registerPasskey` carries `.status`, `profile.js` shows the new `profile_passkey_origin_not_allowed`; `handleLoginSubmit`'s stale doc comment fixed. `errors.AsType` in place of `errors.As` (the implementer's choice, kept). **Plan text corrected:** the five mutations M1–M5 that the review ran are now Step 5 (the plan had none).
- **T8** `6cecd14`: the local-mode test checks that `Info` reports passkeys off (true nil interface); `warnMissingAuthDatabases` warns on any `stat` error ("cannot be read"), not only a missing file.
- **T9** `df27f4d`: credential ids `fb ff` (`-_8` vs `+/8=`), so a standard-base64 mistake fails; the introspect body is asserted. Mutation steps added.
- **T10** `2914259`: `MIRANDA_AUTH_SRC` quoted in the recipe; `healthy` closes idle connections; the client token checked in miranda-auth's log; the rate-limit page text, the `403` body and the outage page asserted. `TestMirandaAuth_KeyLookupEscapesTheUsername` (from the T4 review) is in `41cd795`. **Plan text corrected:** eight, then nine, `TestMirandaAuth_*` tests (was seven); the recipe's `exit 1` is make's exit status 2; mutation steps added.
- **Final review** `b468ab2`: the login length caps in `handleLoginSubmit` with `TestRelay_PasswordLogin_OversizedNeverReachesTheService` (folded into T9), Miranda's own log searched for secrets and `TestMirandaAuth_CertificatePin` (folded into T10), `handleLoginSubmit`'s doc comment on `ErrInternal`. Its runbook findings are in Task 12: Step 10 greps for `auth: using miranda-auth` (slog's text format), reads only the current run (`--since`, not `-n 50`; also Step 13, Tasks 13a, 13b and 18), lists the "cannot be read" warning and the `authclient: miranda-auth refused Miranda's request` error among the lines that must not appear, and has a failure → log line table; Step 11 says where an origin refusal shows (the login page has only its generic text); Steps 9 and 11 check the effective storage paths and compare the archived databases with miranda-auth's live files (a path never repointed archives Miranda's stale copies, which neither the start-up warning nor `tar tzf` notices). The README note that a session checked in the last 60 s keeps working during an outage went into Task 18's README change (Part 1's README is as executed).

Part 2 on the executed Part 1: T14–T18 were re-applied in order. One conflict: T17 with T8's follow-up in `cmd/miranda/auth_wiring.go` and its test (kept both warnings, dropped the remote-mode check and the local-mode test as before, and the now redundant `cfg.Auth.Mode = config.AuthModeRemote` in `TestWarnMissingAuthDatabases_UnreadableIsAWarn`). One contradiction found and fixed in T17: `handleLoginSubmit`'s doc comment from `b468ab2` described the local implementation's `ErrInternal`. Task 16's table counts 19 tests in `webauthn_test.go` (it said 18) and names the `fb ff` relay tests for the base64url ids. No other Part 2 assertion list changed: Part 1's follow-ups touched none of the characterization, `webui_test.go` or `notifications_test.go` tests that Tasks 15 and 16 move.

Accepted in Part 1's reviews, not changed: the cache's generation counter is shared by all tokens (a junk cookie costs an extra introspection, nothing more); authtest's `GET /v1/keys/a/b` prefix match (documented; the real binary covers it); no process group or parent-death signal for the miranda-auth child (a `go test` timeout panic can leave one running); `authtest.SetSessionTTL` unused until Task 15; the client token is inherited by Miranda's child processes like its other `.env` secrets. Owner decisions 1–8 are unchanged.
