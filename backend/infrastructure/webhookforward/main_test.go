package webhookforward_test

import (
	"os"
	"testing"

	"github.com/adirkuhn/commerceos/internal/netguard"
)

// The tests answer from httptest servers on loopback, so this process
// allows loopback; every other private address stays refused.
func TestMain(m *testing.M) {
	if err := os.Setenv(netguard.EnvAllowPrivate, "127.0.0.0/8,::1"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
