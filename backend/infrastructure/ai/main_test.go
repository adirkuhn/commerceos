package ai_test

import (
	"os"
	"testing"

	"github.com/adirkuhn/commerceos/internal/netguard"
)

// The adapters' tests answer from httptest servers on loopback: this
// process allows loopback, as an operator would a self-hosted model.
// Every other private address stays refused (TestOutbound_*).
func TestMain(m *testing.M) {
	if err := os.Setenv(netguard.EnvAllowPrivate, "127.0.0.0/8,::1"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
