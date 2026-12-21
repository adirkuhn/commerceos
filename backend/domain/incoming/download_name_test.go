package incoming_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestDownloadName(t *testing.T) {
	a := incoming.Attachment{FileName: "1_3_0000_20261221_invoice_copy_main.PDF", ContentType: "application/pdf"}
	d := incoming.Document{SupplierName: "Paper Shop B.V.", Reference: "F-2026/17"}
	assert.Equal(t, "Paper Shop B.V. F-2026-17.pdf", incoming.DownloadName(d, a), "supplier and reference, made safe for a file name")

	assert.Equal(t, a.FileName, incoming.DownloadName(incoming.Document{SupplierName: "Paper Shop"}, a), "no reference: the original name")
	assert.Equal(t, a.FileName, incoming.DownloadName(incoming.Document{Reference: "F-1"}, a), "no supplier: the original name")

	noExt := incoming.Attachment{FileName: "scan", ContentType: "image/jpeg"}
	assert.Equal(t, "Paper Shop F-1.jpg", incoming.DownloadName(incoming.Document{SupplierName: "Paper Shop", Reference: "F-1"}, noExt), "the type gives the extension")

	long := incoming.Document{SupplierName: strings.Repeat("x", 300), Reference: "F-1"}
	assert.LessOrEqual(t, len(incoming.DownloadName(long, a)), 150)
	assert.True(t, strings.HasSuffix(incoming.DownloadName(long, a), ".pdf"))
	assert.Equal(t, "A B C-1.pdf", incoming.DownloadName(incoming.Document{SupplierName: " A \"B\"\n", Reference: "C:1"}, a))
}
