package authtest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// BinaryEnv names the environment variable holding the path of a
// miranda-auth binary built from the sibling repository (`make
// test-integration` builds one). Tests that need the real service skip
// when it is unset.
const BinaryEnv = "MIRANDA_AUTH_BIN"

// BinaryUser is one configured miranda-auth user.
type BinaryUser struct {
	Username string
	FullName string
	Password string
}

// BinaryConfig is the part of miranda-auth's config a test chooses. The
// rest is production's: TLS on, keys.lock_on_expiry false.
type BinaryConfig struct {
	Users []BinaryUser
	// RPID and RPOrigins configure passkeys (webauthn.enabled when RPID
	// is set). AllowedOrigins is the miranda client's allowed_origins
	// (default: RPOrigins).
	RPID           string
	RPOrigins      []string
	AllowedOrigins []string
	// MaxFailures is login_rate_limit.max_failures (default 5).
	MaxFailures int
	// SessionTTL is session_ttl (default 1 h).
	SessionTTL time.Duration
}

// Binary is a running miranda-auth process with the "miranda" client
// (key_release) configured.
type Binary struct {
	// URL is the https base URL; CertPEM its self-signed certificate;
	// Token the miranda client's token.
	URL     string
	CertPEM []byte
	Token   string

	cmd     *exec.Cmd
	logPath string
	exited  chan struct{}
}

// StartBinary starts miranda-auth from $MIRANDA_AUTH_BIN on a free
// loopback port with a fresh data directory, and stops it when the test
// ends. It skips the test when MIRANDA_AUTH_BIN is unset.
//
// The port is picked by binding :0 and closing the listener, so another
// process (go test runs packages in parallel) can take it before
// miranda-auth binds it. When miranda-auth exits at start-up with
// "address already in use", StartBinary tries again on a new port, up to
// startAttempts times.
func StartBinary(t testing.TB, cfg BinaryConfig) *Binary {
	t.Helper()
	bin := os.Getenv(BinaryEnv)
	if bin == "" {
		t.Skipf("%s is unset: run `make test-integration` (needs the miranda-auth repository next to this one)", BinaryEnv)
	}
	for attempt := 1; ; attempt++ {
		b, err := startBinary(t, bin, cfg)
		if err == nil {
			return b
		}
		if !errors.Is(err, errPortTaken) || attempt == startAttempts {
			t.Fatalf("authtest: %v", err)
		}
		t.Logf("authtest: %v; retrying on another port", err)
	}
}

// startAttempts bounds StartBinary's retries on a port taken in between.
const startAttempts = 3

// errPortTaken is a start-up that failed because the port was taken.
var errPortTaken = errors.New("miranda-auth's port was taken before it could bind it")

// pickPort returns the port for the next start; a variable so a test can
// hand out a port that is in use.
var pickPort = freePort

func startBinary(t testing.TB, bin string, cfg BinaryConfig) (*Binary, error) {
	t.Helper()
	dir := t.TempDir()
	port := pickPort(t)
	token := randomString()

	cfgPath := filepath.Join(dir, "config", "config.yaml")
	must(t, os.MkdirAll(filepath.Dir(cfgPath), 0o700))
	must(t, os.WriteFile(cfgPath, []byte(binaryConfigYAML(t, cfg, dir, port)), 0o600))

	b := &Binary{URL: fmt.Sprintf("https://127.0.0.1:%d", port), Token: token, logPath: filepath.Join(dir, "out.log"), exited: make(chan struct{})}
	logFile, err := os.Create(b.logPath)
	must(t, err)
	b.cmd = exec.Command(bin)
	b.cmd.Dir = dir
	b.cmd.Env = append(os.Environ(), "MIRANDA_AUTH_CONFIG_DIR="+filepath.Dir(cfgPath), "IT_TOKEN_MIRANDA="+token)
	b.cmd.Stdout, b.cmd.Stderr = logFile, logFile
	must(t, b.cmd.Start())
	go func() {
		_ = b.cmd.Wait()
		_ = logFile.Close()
		close(b.exited)
	}()
	t.Cleanup(func() {
		b.Stop()
		if t.Failed() {
			t.Logf("miranda-auth output:\n%s", b.Logs())
		}
	})

	if err := b.waitReady(filepath.Join(dir, "tls", "cert.pem")); err != nil {
		return nil, err
	}
	return b, nil
}

// Stop ends the process (SIGTERM, then SIGKILL after 5 s): an outage.
func (b *Binary) Stop() {
	select {
	case <-b.exited:
		return
	default:
	}
	_ = b.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-b.exited:
	case <-time.After(5 * time.Second):
		_ = b.cmd.Process.Kill()
		<-b.exited
	}
}

// Logs returns everything the process wrote so far.
func (b *Binary) Logs() string {
	out, _ := os.ReadFile(b.logPath)
	return string(out)
}

// waitReady waits for the certificate and a 200 from /healthz over a
// connection that trusts only that certificate (so a different process on
// the port never passes for this one).
func (b *Binary) waitReady(certPath string) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-b.exited:
			logs := b.Logs()
			if strings.Contains(logs, "address already in use") {
				return fmt.Errorf("%w (%s)", errPortTaken, b.URL)
			}
			return fmt.Errorf("miranda-auth exited during start-up:\n%s", logs)
		default:
		}
		if pemBytes, err := os.ReadFile(certPath); err == nil && healthy(b.URL, pemBytes) {
			b.CertPEM = pemBytes
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("miranda-auth not ready after 20 s:\n%s", b.Logs())
}

func healthy(baseURL string, certPEM []byte) bool {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certPEM) {
		return false
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections() // one client per poll: leave no keep-alive connection behind
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, baseURL+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func binaryConfigYAML(t testing.TB, cfg BinaryConfig, dir string, port int) string {
	t.Helper()
	maxFailures := cfg.MaxFailures
	if maxFailures == 0 {
		maxFailures = 5
	}
	allowed := cfg.AllowedOrigins
	if allowed == nil {
		allowed = cfg.RPOrigins
	}
	var b strings.Builder
	fmt.Fprintf(&b, "http_addr: %q\n", fmt.Sprintf("127.0.0.1:%d", port))
	fmt.Fprintf(&b, "tls: {enabled: true, cert_file: %q, key_file: %q, hosts: [\"127.0.0.1\"]}\n",
		filepath.Join(dir, "tls", "cert.pem"), filepath.Join(dir, "tls", "key.pem"))
	if cfg.RPID != "" {
		fmt.Fprintf(&b, "webauthn: {enabled: true, rp_id: %q, rp_display_name: \"Miranda Test\", rp_origins: %s}\n", cfg.RPID, yamlList(cfg.RPOrigins))
	}
	ttl := cfg.SessionTTL
	if ttl == 0 {
		ttl = time.Hour
	}
	fmt.Fprintf(&b, "session_ttl: %q\nsession_reaper_interval: \"1m\"\nkeys: {lock_on_expiry: false}\n", ttl.String())
	fmt.Fprintf(&b, "login_rate_limit: {max_failures: %d, window: \"15m\", per_client_global_max: 10}\n", maxFailures)
	fmt.Fprintf(&b, "clients:\n  - {id: miranda, token_env: IT_TOKEN_MIRANDA, allowed_origins: %s, key_release: true}\n", yamlList(allowed))
	b.WriteString("users:\n")
	for _, u := range cfg.Users {
		hash, err := bcrypt.GenerateFromPassword([]byte(u.Password), bcrypt.MinCost)
		must(t, err)
		fmt.Fprintf(&b, "  - {username: %q, password_hash: %q, full_name: %q}\n", u.Username, hash, u.FullName)
	}
	fmt.Fprintf(&b, "storage: {webauthn_sqlite_path: %q, keyring_sqlite_path: %q}\n",
		filepath.Join(dir, "data", "webauthn.db"), filepath.Join(dir, "data", "keyring.db"))
	b.WriteString("logging: {level: info}\n")
	return b.String()
}

func yamlList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	must(t, l.Close())
	return port
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("authtest: %v", err)
	}
}
