package procurement_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

func TestSniffDocument(t *testing.T) {
	ok := []struct{ name, data, want string }{
		{"inv.PDF", "%PDF-1.7\n", "application/pdf"},
		{"lines.xlsx", "PK\x03\x04\x14\x00\x06\x00", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"lines.csv", "sku;qty\nA-1;2\n", "text/csv"},
	}
	for _, tc := range ok {
		got, err := appprocurement.SniffDocument(tc.name, []byte(tc.data))
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.want, got, tc.name)
	}
	bad := []struct{ name, data string }{
		{"inv.pdf", "<html><script>x</script></html>"},
		{"archive.zip", "PK\x03\x04\x14\x00\x06\x00"},
		{"lines.csv", ""},
		{"lines.csv", "\xff\xfe\x00bin"},
		{"photo.pdf", "\x89PNG\r\n\x1a\n"},
	}
	for _, tc := range bad {
		_, err := appprocurement.SniffDocument(tc.name, []byte(tc.data))
		assert.ErrorIs(t, err, procurementDomain.ErrUnsupportedFileType, tc.name)
	}
}
