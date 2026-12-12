package webui

// Passkey characterization tests: real miranda-auth ceremonies (see
// characterization_test.go) driven by virtualwebauthn through the HTTP
// endpoints, pinning the browser-facing
// JSON shapes and status codes. virtualwebauthn doesn't produce PRF output
// itself, but PRF results are unsigned client-extension output, so withPRF
// adds them to an assertion the way a PRF-capable browser reports them;
// that pins the probe's key slot and the PRF unlock on passkey login end to
// end.

import (
	"bytes"
	"context"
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

	// The user handle comes from the creation options (user.id), as a
	// browser takes it.
	authenticator := virtualwebauthn.NewAuthenticatorWithOptions(virtualwebauthn.AuthenticatorOptions{UserHandle: []byte(opts.UserID)})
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
	token := s.session(t, "alex", charPassword)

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
	token := s.session(t, "alex", charPassword)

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
	token := s.session(t, "alex", charPassword)
	pk := s.registerPasskey(t, token)
	require.Equal(t, http.StatusOK, pk.finish.Code)
	// Phase 5: the only way to a session is a login, and a password login
	// unlocks the key; log it out so the key is locked again.
	require.NoError(t, s.client.Logout(context.Background(), token))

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
	sess, err := s.client.Validate(context.Background(), sessionToken(t, finish))
	require.NoError(t, err)
	require.Equal(t, "alex", sess.User.Username)
	require.False(t, s.keyUnlocked(t, "alex"), "a passkey login without PRF output unlocks nothing")
}

func TestChar_PasskeyLogin_Failures(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := s.session(t, "alex", charPassword)
	pk := s.registerPasskey(t, token)

	missing := s.post("/api/webauthn/login/finish", "", []byte(`{"id":"x"}`))
	require.Equal(t, http.StatusBadRequest, missing.Code)
	require.Equal(t, "missing ceremonyId\n", missing.Body.String())

	// Edge E6, Phase 5: a body that is no assertion at all is miranda-auth's
	// BAD_CREDENTIAL, a 400 (was 401); an unknown, expired or reused
	// ceremony is still 401 (below).
	unknown := s.post("/api/webauthn/login/finish", "", []byte(`{"ceremonyId":"nope"}`))
	require.Equal(t, http.StatusBadRequest, unknown.Code)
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

// Phase 5: the key slot is miranda-auth's (slot first, then the credential;
// LAST_KEY_SLOT for the last one — pinned by miranda-auth's own tests), so
// this pins what the browser sees: the passkey is gone, and it no longer
// logs in.
func TestChar_PasskeyDelete_RemovesCredential(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword)) // unlocks the key: a password slot exists
	pk := s.registerPasskey(t, token)
	require.Equal(t, http.StatusOK, pk.finish.Code)

	bad := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/!!", nil), token))
	require.Equal(t, http.StatusBadRequest, bad.Code)

	rec := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), nil), token))

	require.Equal(t, http.StatusNoContent, rec.Code)
	list := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token))
	require.Equal(t, "null\n", list.Body.String())

	begin := s.post("/api/webauthn/login/begin", "", nil)
	var b struct {
		CeremonyID string `json:"ceremonyId"`
	}
	require.NoError(t, json.Unmarshal(begin.Body.Bytes(), &b))
	login := s.post("/api/webauthn/login/finish", "", withSibling(t, pk.assertion(t, begin.Body.String()), "ceremonyId", b.CeremonyID))
	require.Equal(t, http.StatusUnauthorized, login.Code, "a deleted passkey no longer logs in")

	again := s.serve(withSession(httptest.NewRequest(http.MethodDelete, "/api/webauthn/credentials/"+pk.id(), nil), token))
	require.Equal(t, http.StatusNoContent, again.Code, "deleting a missing credential is still 204")
}

func TestChar_PasskeyProbe(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := s.session(t, "alex", charPassword)
	pk := s.registerPasskey(t, token)
	probeReq := []byte(`{"credentialId":"` + pk.id() + `"}`)

	missing := s.post("/api/webauthn/register/probe-begin", token, []byte(`{}`))
	require.Equal(t, http.StatusBadRequest, missing.Code)
	require.Equal(t, "missing credentialId\n", missing.Body.String())

	// Edge E7, Phase 5: miranda-auth's UNKNOWN_CREDENTIAL is a 404 (was 500).
	unknown := s.post("/api/webauthn/register/probe-begin", token, []byte(`{"credentialId":"AQID"}`))
	require.Equal(t, http.StatusNotFound, unknown.Code)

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

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))
	require.False(t, s.keyUnlocked(t, "alex"))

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
	require.True(t, s.keyUnlocked(t, "alex"), "a passkey login with the slot's PRF output unlocks the key")
}
