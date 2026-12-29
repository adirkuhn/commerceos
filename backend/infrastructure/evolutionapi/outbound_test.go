package evolutionapi_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/infrastructure/evolutionapi"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

func TestSendText_aBaseURLOnAnInternalAddressIsRefused(t *testing.T) {
	c := evolutionapi.NewClient(evolutionapi.Config{BaseURL: "http://169.254.169.254", InstanceName: "shop", APIKey: "k"})

	err := c.SendText(context.Background(), "31600000000", "hi")

	assert.True(t, errors.Is(err, netguard.ErrBlocked), "%v", err)
}
