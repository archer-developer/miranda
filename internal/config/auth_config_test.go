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

func TestDefault_AuthModeIsLocal(t *testing.T) {
	cfg := Default()
	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
	require.Equal(t, "MIRANDA_AUTH_CLIENT_TOKEN", cfg.Auth.TokenEnv)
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
		"no url":       "auth: {mode: remote, ca_cert: c.pem}",
		"plain http":   `auth: {mode: remote, url: "http://127.0.0.1:8795", ca_cert: c.pem}`,
		"no host":      `auth: {mode: remote, url: "https://", ca_cert: c.pem}`,
		"no token_env": `auth: {mode: remote, url: "https://127.0.0.1:8795", ca_cert: c.pem, token_env: ""}`,
		"no ca_cert":   `auth: {mode: remote, url: "https://127.0.0.1:8795"}`,
	} {
		_, err := loadYAML(t, yaml)
		require.Error(t, err, name)
		require.Contains(t, err.Error(), "auth.", name)
	}
}

func TestLoad_AuthLocalIgnoresRemoteFields(t *testing.T) {
	cfg, err := loadYAML(t, `auth: {mode: local, url: "not a url"}`)
	require.NoError(t, err)
	require.Equal(t, AuthModeLocal, cfg.Auth.Mode)
}
