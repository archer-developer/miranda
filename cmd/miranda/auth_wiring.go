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
