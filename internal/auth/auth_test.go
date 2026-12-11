package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// contractCodes is every error code of the extraction plan's §4.2 list.
var contractCodes = []string{
	"UNAUTHORIZED_CLIENT", "FORBIDDEN", "BAD_REQUEST", "INVALID_CREDENTIALS",
	"RATE_LIMITED", "INVALID_SESSION", "KEY_LOCKED", "WEBAUTHN_DISABLED",
	"BAD_CREDENTIAL", "ORIGIN_NOT_ALLOWED", "INVALID_CEREMONY",
	"INVALID_ASSERTION", "REGISTRATION_FAILED", "UNKNOWN_CREDENTIAL",
	"PROBE_FAILED", "NO_PRF", "SLOT_FAILED", "LAST_KEY_SLOT", "NOT_FOUND",
	"INTERNAL",
}

func TestFromCode_EveryContractCodeHasItsOwnSentinel(t *testing.T) {
	seen := map[error]string{}
	for _, code := range contractCodes {
		err := FromCode(code)
		require.NotNil(t, err, code)
		require.NotErrorIs(t, err, ErrUnavailable, code)
		if other, dup := seen[err]; dup {
			t.Fatalf("%s and %s map to the same error", code, other)
		}
		seen[err] = code
	}
	require.Len(t, codeErrors, len(contractCodes), "no codes beyond the contract's")
}

func TestFromCode_UnknownCodeIsNil(t *testing.T) {
	require.NoError(t, FromCode("NO_SUCH_CODE"))
	require.NoError(t, FromCode(""))
}

func TestRateLimitedError_MatchesSentinelAndCarriesDelay(t *testing.T) {
	var err error = &RateLimitedError{RetryAfter: 90 * time.Second}

	require.ErrorIs(t, err, ErrRateLimited)
	var rl *RateLimitedError
	require.ErrorAs(t, err, &rl)
	require.Equal(t, 90*time.Second, rl.RetryAfter)
	require.Contains(t, err.Error(), "1m30s")
}

func TestWrap_KeepsTheUnderlyingMessage(t *testing.T) {
	inner := errors.New("webauthn: finish registration: boom")
	err := Wrap(ErrRegistrationFailed, inner)

	require.Equal(t, "webauthn: finish registration: boom", err.Error())
	require.ErrorIs(t, err, ErrRegistrationFailed)
	require.ErrorIs(t, err, inner)
	require.NotErrorIs(t, err, ErrProbeFailed)
}

func TestWrap_UnderlyingErrorsRemainReachableWithAs(t *testing.T) {
	err := Wrap(ErrInternal, &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist})

	var pathErr *fs.PathError
	require.ErrorAs(t, err, &pathErr)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestWrap_NilUnderlyingUsesKindMessage(t *testing.T) {
	err := Wrap(ErrNoPRF, nil)
	require.Equal(t, ErrNoPRF.Error(), err.Error())
	require.ErrorIs(t, err, ErrNoPRF)
}

func TestSession_LogValueOmitsToken(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	s := Session{Token: "secret-token-value", User: User{Username: "alex"}, KeyBearing: true}

	logger.Info("login", "session", s)

	require.NotContains(t, buf.String(), "secret-token-value")
	require.Contains(t, buf.String(), `"username":"alex"`)
}

func TestCredentialInfo_JSONShapeIsTheBrowsers(t *testing.T) {
	out, err := json.Marshal(CredentialInfo{ID: "AQID", Nickname: "Phone", CreatedAt: "2026-01-01"})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"AQID","nickname":"Phone","transports":"","created_at":"2026-01-01"}`, string(out))
}
