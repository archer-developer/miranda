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
