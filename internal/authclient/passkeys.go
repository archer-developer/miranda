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
