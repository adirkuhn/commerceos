package procurement_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/procurement"
)

func TestPurchaseOrderRef_isTheStartOfTheID(t *testing.T) {
	assert.Equal(t, "#1A2B3C4D", procurement.PurchaseOrderRef("1a2b3c4d-5e6f-7a8b-9c0d-112233445566"))
	assert.Equal(t, "#PO-1", procurement.PurchaseOrderRef("po-1"))
}
