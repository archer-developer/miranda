package authtest

import (
	"net"
	"testing"
)

// A port taken between freePort and miranda-auth's bind (another test
// package's process) is retried on a new port instead of failing the test.
func TestStartBinary_RetriesWhenThePortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = taken.Close() }()

	calls := 0
	pickPort = func(t testing.TB) int {
		calls++
		if calls == 1 {
			return taken.Addr().(*net.TCPAddr).Port
		}
		return freePort(t)
	}
	defer func() { pickPort = freePort }()

	b := StartBinary(t, BinaryConfig{Users: []BinaryUser{{Username: "alex", Password: "pw"}}})
	if calls != 2 {
		t.Fatalf("ports picked: %d, want 2 (the taken one, then a free one)", calls)
	}
	if b.CertPEM == nil {
		t.Fatal("the second start is not ready")
	}
}
