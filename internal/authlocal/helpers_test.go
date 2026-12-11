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
