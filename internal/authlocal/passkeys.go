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
