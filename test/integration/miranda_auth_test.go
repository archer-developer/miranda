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
