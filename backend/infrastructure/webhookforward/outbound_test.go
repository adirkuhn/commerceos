package webhookforward_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/infrastructure/webhookforward"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

// A forward rule's target is the tenant's own: an internal address (a
// Docker service, the metadata address) is never posted to, and no status
// comes back to tell it is there.
func TestPost_aTargetOnAnInternalAddressIsRefused(t *testing.T) {
	for _, target := range []string{"http://169.254.169.254/latest", "http://10.0.0.5:8222/varz"} {
		status, err := webhookforward.NewClient().Post(context.Background(), target, "application/json", []byte("{}"))
		assert.True(t, errors.Is(err, netguard.ErrBlocked), "%s: %v", target, err)
		assert.Zero(t, status)
	}
}
