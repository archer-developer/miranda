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

// passkeyAuthError answers the auth-seam errors every passkey endpoint
// shares and reports whether it did:
//   - ErrUnavailable: 502 (see authUnavailable);
//   - ErrInvalidSession: 401 (the session died between the middleware and
//     this call);
//   - ErrWebAuthnDisabled: 404 WEBAUTHN_DISABLED, as requirePasskeys
//     answers (passkeys were switched off since Info was cached);
//   - ErrOriginNotAllowed: 403 (miranda-auth refused a ceremony run on an
//     origin outside the miranda client's allowed_origins; §5.2).
func passkeyAuthError(w http.ResponseWriter, err error) bool {
	if authUnavailable(w, err) {
		return true
	}
	switch {
	case errors.Is(err, auth.ErrInvalidSession):
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	case errors.Is(err, auth.ErrWebAuthnDisabled):
		http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
	case errors.Is(err, auth.ErrOriginNotAllowed):
		http.Error(w, "origin not allowed: "+err.Error(), http.StatusForbidden)
	default:
		return false
	}
	return true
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
	if errors.Is(err, auth.ErrWebAuthnDisabled) {
		http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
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
		http.Error(w, "login failed: "+err.Error(), passkeyLoginStatus(err))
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

// passkeyLoginStatus is the status of a failed passkey login/finish that
// isn't an outage or ErrInternal: 403 for ORIGIN_NOT_ALLOWED, 400 for a
// malformed credential, 404 when passkeys are off, and 401 as before for
// everything else (INVALID_CEREMONY, INVALID_ASSERTION). login.js shows
// one generic message for all of them.
func passkeyLoginStatus(err error) int {
	switch {
	case errors.Is(err, auth.ErrOriginNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, auth.ErrBadCredential):
		return http.StatusBadRequest
	case errors.Is(err, auth.ErrWebAuthnDisabled):
		return http.StatusNotFound
	default:
		return http.StatusUnauthorized
	}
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
		if errors.Is(err, auth.ErrLastKeySlot) {
			// profile.js shows profile_passkey_last_slot for a 409.
			h.logger.Warn("webauthn: refused to delete the passkey holding the last key slot", "username", currentUser(r).Username)
			http.Error(w, "this passkey holds your only key slot", http.StatusConflict)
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
// (miranda-auth's POST /v1/webauthn/register/probe-begin) that captures a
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
		if errors.Is(err, auth.ErrUnknownCredential) {
			http.Error(w, "unknown credential", http.StatusNotFound)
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
