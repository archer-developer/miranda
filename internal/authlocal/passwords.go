package authlocal

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/archer-developer/miranda/internal/config"
)

// Passwords maps a username to its bcrypt hash from config.yaml's
// users[].password_hash. Password verification lives here, not in
// users.Registry: the registry only resolves identities.
type Passwords map[string]string

// NewPasswords collects the configured hashes. Users without a hash can't
// log in with a password.
func NewPasswords(cfgs []config.UserConfig) Passwords {
	p := make(Passwords, len(cfgs))
	for _, c := range cfgs {
		if c.PasswordHash != "" {
			p[c.Username] = c.PasswordHash
		}
	}
	return p
}

// Verify reports whether password matches username's hash. An unknown user
// fails without running bcrypt, exactly as users.Registry.Authenticate did.
func (p Passwords) Verify(username, password string) bool {
	hash, ok := p[username]
	if !ok || hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// HashPassword bcrypt-hashes password for config.yaml's
// users[].password_hash (see cmd/hashpw). Not called at runtime.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("authlocal: hash password: %w", err)
	}
	return string(hash), nil
}
