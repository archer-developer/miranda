package auth

import (
	"errors"
	"fmt"
	"time"
)

// One sentinel per miranda-auth error code (extraction plan §4.2), plus
// ErrUnavailable for transport failures, which have no code. Callers test
// them with errors.Is. An implementation that has no counterpart for a code
// (the local one has no rate limit, for example) simply never returns it.
var (
	ErrUnauthorizedClient = errors.New("auth: client not authorized")                  // UNAUTHORIZED_CLIENT
	ErrForbidden          = errors.New("auth: forbidden for this client")              // FORBIDDEN
	ErrBadRequest         = errors.New("auth: bad request")                            // BAD_REQUEST
	ErrInvalidCredentials = errors.New("auth: invalid username or password")           // INVALID_CREDENTIALS
	ErrRateLimited        = errors.New("auth: too many failed attempts")               // RATE_LIMITED
	ErrInvalidSession     = errors.New("auth: invalid session")                        // INVALID_SESSION
	ErrKeyLocked          = errors.New("auth: key locked")                             // KEY_LOCKED
	ErrWebAuthnDisabled   = errors.New("auth: passkeys disabled")                      // WEBAUTHN_DISABLED
	ErrBadCredential      = errors.New("auth: malformed credential")                   // BAD_CREDENTIAL
	ErrOriginNotAllowed   = errors.New("auth: origin not allowed")                     // ORIGIN_NOT_ALLOWED
	ErrInvalidCeremony    = errors.New("auth: unknown or expired ceremony")            // INVALID_CEREMONY
	ErrInvalidAssertion   = errors.New("auth: passkey assertion failed")               // INVALID_ASSERTION
	ErrRegistrationFailed = errors.New("auth: passkey registration failed")            // REGISTRATION_FAILED
	ErrUnknownCredential  = errors.New("auth: unknown credential")                     // UNKNOWN_CREDENTIAL
	ErrProbeFailed        = errors.New("auth: key probe failed")                       // PROBE_FAILED
	ErrNoPRF              = errors.New("auth: authenticator returned no prf result")   // NO_PRF
	ErrSlotFailed         = errors.New("auth: key slot failed")                        // SLOT_FAILED
	ErrLastKeySlot        = errors.New("auth: passkey holds the user's last key slot") // LAST_KEY_SLOT
	ErrNotFound           = errors.New("auth: not found")                              // NOT_FOUND
	ErrInternal           = errors.New("auth: internal error")                         // INTERNAL

	// ErrUnavailable means the auth backend could not be reached or
	// answered with something unusable. It has no contract code.
	ErrUnavailable = errors.New("auth: service unavailable")
)

// codeErrors maps every contract error code to its sentinel.
var codeErrors = map[string]error{
	"UNAUTHORIZED_CLIENT": ErrUnauthorizedClient,
	"FORBIDDEN":           ErrForbidden,
	"BAD_REQUEST":         ErrBadRequest,
	"INVALID_CREDENTIALS": ErrInvalidCredentials,
	"RATE_LIMITED":        ErrRateLimited,
	"INVALID_SESSION":     ErrInvalidSession,
	"KEY_LOCKED":          ErrKeyLocked,
	"WEBAUTHN_DISABLED":   ErrWebAuthnDisabled,
	"BAD_CREDENTIAL":      ErrBadCredential,
	"ORIGIN_NOT_ALLOWED":  ErrOriginNotAllowed,
	"INVALID_CEREMONY":    ErrInvalidCeremony,
	"INVALID_ASSERTION":   ErrInvalidAssertion,
	"REGISTRATION_FAILED": ErrRegistrationFailed,
	"UNKNOWN_CREDENTIAL":  ErrUnknownCredential,
	"PROBE_FAILED":        ErrProbeFailed,
	"NO_PRF":              ErrNoPRF,
	"SLOT_FAILED":         ErrSlotFailed,
	"LAST_KEY_SLOT":       ErrLastKeySlot,
	"NOT_FOUND":           ErrNotFound,
	"INTERNAL":            ErrInternal,
}

// FromCode returns the sentinel for a miranda-auth error code, or nil for
// a code this package doesn't know. A remote client maps the error body's
// code through it.
func FromCode(code string) error {
	return codeErrors[code]
}

// RateLimitedError is a RATE_LIMITED login failure carrying how long the
// user must wait. errors.Is(err, ErrRateLimited) matches it.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("%s, retry after %s", ErrRateLimited, e.RetryAfter)
}

// Is makes errors.Is(err, ErrRateLimited) true.
func (e *RateLimitedError) Is(target error) bool {
	return target == ErrRateLimited
}

// Error classifies an underlying error as one of the sentinels without
// changing its message: Error() is the underlying error's text, so the
// messages the web UI shows today stay byte-identical.
type Error struct {
	Kind error // one of the sentinels above
	Err  error // the underlying error; may be nil
}

// Wrap classifies err as kind. Wrap(kind, nil) is kind's own message.
func Wrap(kind, err error) error {
	return &Error{Kind: kind, Err: err}
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Kind.Error()
	}
	return e.Err.Error()
}

// Is matches the kind.
func (e *Error) Is(target error) bool {
	return target == e.Kind
}

// Unwrap returns the underlying error, so errors.Is/As also see it.
func (e *Error) Unwrap() error {
	return e.Err
}
