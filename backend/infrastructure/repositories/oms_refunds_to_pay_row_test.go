package repositories

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

// The refunds-to-pay page query scans r.* into the row: every refund
// column must be a field GORM reads, or the page shows empty refunds.
func TestRefundToPayRow_readsTheRefundColumns(t *testing.T) {
	s, err := schema.Parse(&refundToPayRow{}, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)
	for _, col := range []string{"id", "sales_order_id", "item_name", "amount_minor_units", "state", "created_at", "order_number", "store_url"} {
		assert.NotNil(t, s.LookUpField(col), col)
	}
}
