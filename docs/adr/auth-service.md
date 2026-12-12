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
  with its own client token (`auth.token_env`, default
  `MIRANDA_AUTH_CLIENT_TOKEN`), trusting only miranda-auth's self-signed
  certificate (`auth.ca_cert`, optionally pinned by `auth.cert_sha256`).
  Browsers never talk to miranda-auth.
- **miranda-auth verifies every proof.** Miranda relays the password form
  and the browser's WebAuthn JSON (stripping its own `ceremonyId`,
  `nickname`, `credentialId` sibling fields) and never asserts a login
  itself.
- **One client, one cache.** One `*authclient.Client` implements
  `Authenticator`, `SessionValidator`, `PasskeyService` and `KeyProvider`.
  Positive introspections are cached 60 s (or until the session expires, if
  sooner); `Logout` evicts the token before and after its call, so a
  logged-out cookie stops working at once. `GET /v1/info` is cached 60 s.
  Keys are never cached: every encrypted tool call asks
  `GET /v1/keys/{username}`.
- **Outages are not logouts.** Any session-check failure other than an
  inactive session answers `502` and keeps the cookie; the login page
  renders with the "sign-in service is unavailable" banner (status `502`),
  a password login redirects to `?error=unavailable`, and an encrypted tool
  call fails with "сервис авторизации недоступен" instead of running
  without the key. A cookie checked in the last 60 s keeps working through
  an outage.
- **Error codes.** Every contract code maps to its `internal/auth` sentinel.
  Codes that mean Miranda itself is misconfigured (`UNAUTHORIZED_CLIENT`,
  `FORBIDDEN`, `BAD_REQUEST`, `NOT_FOUND`) are also `ErrUnavailable` and are
  logged at Error, so a wrong client token never reads as a wrong password.
  The web UI shows `RATE_LIMITED` on the login page as "too many failed
  sign-in attempts, try again in N min" (N from `Retry-After`, rounded up
  to whole minutes), `LAST_KEY_SLOT` as `409` with a profile-screen
  message, `ORIGIN_NOT_ALLOWED` as `403`, `UNKNOWN_CREDENTIAL` as `404`.
- **Users.** `users.yaml` keeps the identity fields (HA, Telegram, display
  name, language, timezone); `password_hash` is miranda-auth's. Start-up
  lists miranda-auth's users and warns about any Miranda user it lacks.
- **Backups.** `storage.keyring_sqlite_path` and
  `storage.webauthn_sqlite_path` point at miranda-auth's database files;
  Miranda never opens them, its backup snapshots them (`VACUUM INTO`, safe
  while miranda-auth has them open). Start-up warns when either names no
  file or one Miranda cannot read. miranda-auth's own `config/config.yaml`
  and `.env` are not in the archive: the owner keeps a copy off the server.

## Consequences

- A miranda-auth restart ends every session and locks every user's key
  (sessions and unlocked keys live in its memory). Until someone logs in to
  the web UI again, encrypted tools fail in every channel. A Miranda
  restart locks nothing.
- With production's `keys.lock_on_expiry: false` (miranda-auth's built-in
  default is `true`), a key stays unlocked from login until the logout of
  the user's last key-bearing session (also an expired one the reaper,
  every minute, hasn't removed yet; a session it already removed locks
  nothing) or a miranda-auth restart. Logging out of one of two live
  sessions no longer locks the key.
- miranda-auth limits failed password logins per client in a sliding
  15-minute window: five failures for one user refuse that user's password
  login through Miranda until the oldest of them is 15 minutes old, and
  `login_rate_limit.per_client_global_max` failures across all usernames
  (unknown ones included) refuse every Miranda password login the same way.
  Production sets it to 10 for this deployment (miranda-auth's shipped
  default is 50). Passkey login is not rate-limited; a miranda-auth restart
  clears the counts (and locks every key).
- The in-process implementation was removed. `auth.mode` stays in the
  config and accepts only `remote` (the default); `local` fails start-up
  with a pointer to the rollback tag `miranda-last-local-auth`. Rolling
  back is not a config flip: stop miranda-auth and Miranda, copy
  miranda-auth's current `keyring.db`/`webauthn.db` back into Miranda's data
  directory (checked with `cmp` and `PRAGMA integrity_check`), restore the
  pre-cutover config directory, redeploy the tagged release (or the binary
  kept next to Miranda's), check that its journal no longer shows
  `auth: using miranda-auth`, and only then disable miranda-auth. Plan C's
  Task 13a Step 3 has the exact procedure.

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
