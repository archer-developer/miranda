package authlocal

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/archer-developer/miranda/internal/config"
)

// testPassword is alex's password in every authlocal test. It is long and
// distinctive so that a check that the log doesn't contain it can't be
// fooled by a timestamp, a duration or a port that happens to contain it.
const testPassword = "Zq7-correct-horse-battery"

// mustHash hashes at bcrypt.MinCost: tests check verification, not cost,
// and DefaultCost is slow under -race.
func mustHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return string(hash)
}

// Moved from users.TestAuthenticate_CorrectAndIncorrectPassword.
func TestPasswords_Verify(t *testing.T) {
	p := NewPasswords([]config.UserConfig{
		{Username: "alex", PasswordHash: mustHash(t, testPassword)},
		{Username: "nohash"},
	})

	require.True(t, p.Verify("alex", testPassword))
	require.False(t, p.Verify("alex", "wrong"))
	require.False(t, p.Verify("alex", ""))
	require.False(t, p.Verify("nobody", testPassword))
	require.False(t, p.Verify("nohash", ""))
}

func TestHashPassword_ProducesVerifiableDefaultCostHashes(t *testing.T) {
	a, err := HashPassword(testPassword)
	require.NoError(t, err)
	b, err := HashPassword(testPassword)
	require.NoError(t, err)
	require.NotEqual(t, a, b, "bcrypt salts every hash")
	require.Regexp(t, `^\$2a\$10\$`, a)
	require.True(t, NewPasswords([]config.UserConfig{{Username: "alex", PasswordHash: a}}).Verify("alex", testPassword))
}
