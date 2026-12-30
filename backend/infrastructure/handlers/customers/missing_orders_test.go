package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

type importsByRef struct{ got []appchannels.MissingOrderRef }

func (i *importsByRef) Import(_ context.Context, ref appchannels.MissingOrderRef) bool {
	i.got = append(i.got, ref)
	return ref.Number == "CB-7"
}

func TestMissingOrders_asksTheOrderImportByNumberAndShopID(t *testing.T) {
	imports := &importsByRef{}
	m := customerhandler.MissingOrders{Import: imports}

	assert.True(t, m.FetchOrder(context.Background(), "CB-7", "912"))
	assert.False(t, m.FetchOrder(context.Background(), "CB-8", ""))
	assert.Equal(t, []appchannels.MissingOrderRef{{Number: "CB-7", ExternalOrderID: "912"}, {Number: "CB-8"}}, imports.got)
}
