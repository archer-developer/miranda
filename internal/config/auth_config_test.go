package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func loadYAML(t *testing.T, content string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return Load(path)
}

func TestDefault_AuthIsRemoteOnLoopback(t *testing.T) {
	require.Equal(t, AuthConfig{
		Mode:     AuthModeRemote,
		URL:      "https://127.0.0.1:8795",
		TokenEnv: "MIRANDA_AUTH_CLIENT_TOKEN",
		CACert:   "./data/tls/miranda-auth-cert.pem",
	}, Default().Auth)
}

func TestLoad_AuthRemote(t *testing.T) {
	cfg, err := loadYAML(t, `
auth:
  mode: remote
  url: "https://127.0.0.1:8795"
  ca_cert: "data/miranda-auth-cert.pem"
  cert_sha256: "ab:cd"
`)
	require.NoError(t, err)
	require.Equal(t, AuthConfig{
		Mode:       AuthModeRemote,
		URL:        "https://127.0.0.1:8795",
		TokenEnv:   "MIRANDA_AUTH_CLIENT_TOKEN",
		CACert:     "data/miranda-auth-cert.pem",
		CertSHA256: "ab:cd",
	}, cfg.Auth)
}

func TestLoad_AuthRejectsBadConfig(t *testing.T) {
	for name, yaml := range map[string]string{
		"unknown mode": "auth: {mode: ldap}",
		"plain http":   `auth: {url: "http://127.0.0.1:8795"}`,
		"no host":      `auth: {url: "https://"}`,
		"no token_env": `auth: {token_env: ""}`,
		"no ca_cert":   `auth: {ca_cert: ""}`,
	} {
		_, err := loadYAML(t, yaml)
		require.Error(t, err, name)
		require.Contains(t, err.Error(), "auth.", name)
	}
}

// Phase 5: local mode is gone, and a config that still asks for it fails
// loudly with the way back, instead of quietly running remote.
func TestLoad_AuthLocalModeWasRemoved(t *testing.T) {
	_, err := loadYAML(t, `auth: {mode: local}`)
	require.ErrorContains(t, err, "auth.mode local was removed")
	require.ErrorContains(t, err, "miranda-last-local-auth")
}

// loadDir writes files into a fresh config directory and loads every
// *.yaml in it in name order, as cmd/miranda does.
func loadDir(t *testing.T, files map[string]string) (Config, error) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	require.NoError(t, err)
	return Load(paths...)
}

const strippedUsersYAML = `
users:
  - username: alex
    full_name: "Alex"
  - username: anna
    telegram_name: "anna"
`

// Phase 5 removed users[].password_hash and the webauthn: section: a
// production config directory stripped of them (the runbook's last step)
// loads and keeps its users.
func TestLoad_ConfigWithoutTheRemovedAuthKeys(t *testing.T) {
	cfg, err := loadDir(t, map[string]string{
		"config.yaml": "auth: {mode: remote}\n",
		"users.yaml":  strippedUsersYAML,
	})
	require.NoError(t, err)
	require.Equal(t, []UserConfig{
		{Username: "alex", FullName: "Alex"},
		{Username: "anna", TelegramName: "anna"},
	}, cfg.Users)
}

// Leftover password_hash lines and a webauthn: section (in its own file or
// in config.yaml) don't break loading: the loader isn't strict, so they are
// ignored and the result equals the stripped directory's.
func TestLoad_LeftoverRemovedAuthKeysAreIgnored(t *testing.T) {
	stripped, err := loadDir(t, map[string]string{
		"config.yaml": "auth: {mode: remote}\n",
		"users.yaml":  strippedUsersYAML,
	})
	require.NoError(t, err)

	leftover, err := loadDir(t, map[string]string{
		"config.yaml": "auth: {mode: remote}\nwebauthn:\n  enabled: true\n  rp_id: \"miranda.example.com\"\n",
		"users.yaml": `
users:
  - username: alex
    full_name: "Alex"
    password_hash: "$2a$10$abcdefghijklmnopqrstuuJ8eJ5Vb8fH3m8b7c1n0Q0yQ8a9j6G7y"
  - username: anna
    password_hash: ""
    telegram_name: "anna"
`,
		"webauthn.yaml": "webauthn:\n  enabled: true\n  rp_origins: [\"https://miranda.example.com\"]\n",
	})
	require.NoError(t, err)
	require.Equal(t, stripped, leftover)
}

// The deployed config's shape after the cutover and Task 13b (placeholder
// values): a full remote auth section, the storage paths pointing at
// miranda-auth's data directory, a Secure cookie and users without
// password_hash. It loads as is, and also with the removed keys left in.
func TestLoad_ProductionShapedConfig(t *testing.T) {
	const deployed = `
auth:
  mode: remote
  url: "https://127.0.0.1:8795"
  token_env: MIRANDA_AUTH_CLIENT_TOKEN
  ca_cert: "./data/tls/miranda-auth-cert.pem"
  cert_sha256: "0123abcd"
storage:
  keyring_sqlite_path: "../miranda-auth/data/keyring.db"
  webauthn_sqlite_path: "../miranda-auth/data/webauthn.db"
web_ui:
  cookie_secure: true
`
	cfg, err := loadDir(t, map[string]string{
		"config.yaml": deployed,
		"users.yaml":  strippedUsersYAML,
	})
	require.NoError(t, err)
	require.Equal(t, AuthConfig{
		Mode:       AuthModeRemote,
		URL:        "https://127.0.0.1:8795",
		TokenEnv:   "MIRANDA_AUTH_CLIENT_TOKEN",
		CACert:     "./data/tls/miranda-auth-cert.pem",
		CertSHA256: "0123abcd",
	}, cfg.Auth)
	require.Equal(t, "../miranda-auth/data/keyring.db", cfg.Storage.KeyringSQLitePath)
	require.Equal(t, "../miranda-auth/data/webauthn.db", cfg.Storage.WebAuthnSQLitePath)
	require.True(t, cfg.WebUI.CookieSecure)
	require.Len(t, cfg.Users, 2)

	leftover, err := loadDir(t, map[string]string{
		"config.yaml": deployed + "webauthn:\n  enabled: true\n  rp_id: \"miranda.example.com\"\n" +
			"  rp_origins: [\"https://miranda.example.com\"]\n",
		"users.yaml": `
users:
  - username: alex
    full_name: "Alex"
    password_hash: "$2a$10$abcdefghijklmnopqrstuuJ8eJ5Vb8fH3m8b7c1n0Q0yQ8a9j6G7y"
  - username: anna
    telegram_name: "anna"
    password_hash: "$2a$10$abcdefghijklmnopqrstuuJ8eJ5Vb8fH3m8b7c1n0Q0yQ8a9j6G7y"
`,
	})
	require.NoError(t, err)
	require.Equal(t, cfg, leftover)
}
