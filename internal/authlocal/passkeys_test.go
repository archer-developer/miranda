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
