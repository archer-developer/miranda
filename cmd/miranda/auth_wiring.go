package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/config"
)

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

// buildAuth builds the miranda-auth client. One *authclient.Client is all
// four interfaces, so the Authenticator and the SessionValidator share one
// introspection cache and Logout evicts from it (B-19). It makes no
// network call: Miranda starts while miranda-auth is down.
func buildAuth(cfg config.AuthConfig, getenv func(string) string, logger *slog.Logger) (authBackend, error) {
	token := getenv(cfg.TokenEnv)
	if token == "" {
		return authBackend{}, fmt.Errorf("main: environment variable %s (auth.token_env) is empty", cfg.TokenEnv)
	}
	caPEM, err := os.ReadFile(cfg.CACert)
	if err != nil {
		return authBackend{}, fmt.Errorf("main: auth.ca_cert: %w", err)
	}
	client, err := authclient.New(authclient.Options{
		URL: cfg.URL, Token: token, CACertPEM: caPEM, CertSHA256: cfg.CertSHA256, Logger: logger,
	})
	if err != nil {
		return authBackend{}, fmt.Errorf("main: auth: %w", err)
	}
	logger.Info("auth: using miranda-auth", "url", cfg.URL, "cert_pinned", cfg.CertSHA256 != "")
	return authBackend{authn: client, sessions: client, passkeys: client, keys: client}, nil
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

// warnMissingAuthDatabases logs each of storage.keyring_sqlite_path and
// storage.webauthn_sqlite_path that is set but names no file or one Miranda
// cannot stat. They point at miranda-auth's databases only so that
// Miranda's backup snapshots them (decision D8), and the backup skips a
// source it cannot stat without a word: a typo in the path, or a data
// directory Miranda's user may not search, would quietly stop backing up the
// keyring. Never fatal.
func warnMissingAuthDatabases(cfg config.Config, logger *slog.Logger) {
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
