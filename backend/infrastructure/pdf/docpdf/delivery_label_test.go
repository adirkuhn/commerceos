package docpdf_test

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/pdf"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"
)

func ownLabel(lang string) shippingDomain.OwnDeliveryLabel {
	return shippingDomain.OwnDeliveryLabel{
		Language: lang, OrderNumber: "29371", Barcode: "OWN29371",
		RecipientName: "Jane Doe", RecipientLines: []string{"Damrak 1", "", "1012 AB Amsterdam", "NL"}, RecipientPhone: "+31 6 1234 5678",
		DeliveryDate: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), SlotStart: "09:00", SlotEnd: "22:00",
		SenderLines: []string{"Shop BV", "Kerkstraat 2", "1000 AA Amsterdam"},
	}
}

func TestRenderOwnDeliveryLabel_isAnA6PageWithEverythingTheDriverNeeds(t *testing.T) {
	data, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(ownLabel("en"))
	require.NoError(t, err)

	mediaBox := regexp.MustCompile(`/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]`).FindSubmatch(data)
	require.NotNil(t, mediaBox, "has a page size")
	assert.Equal(t, "297.64", string(mediaBox[1]), "105 mm wide")
	assert.Equal(t, "419.53", string(mediaBox[2]), "148 mm high")

	text, err := pdf.NewGxPDFExtractor().ExtractText(data)
	require.NoError(t, err)
	for _, want := range []string{"FROZEN", "KEEP FROZEN", "Saturday 12-12-2026", "09:00", "22:00", "Jane Doe", "Damrak 1", "1012 AB Amsterdam",
		"+31 6 1234 5678", "Someone must be present", "Order #29371", "OWN29371", "Shop BV"} {
		assert.Contains(t, text, want)
	}
}

func TestRenderOwnDeliveryLabel_inTheShopsLanguage(t *testing.T) {
	data, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(ownLabel("nl"))
	require.NoError(t, err)
	text, err := pdf.NewGxPDFExtractor().ExtractText(data)
	require.NoError(t, err)
	assert.Contains(t, text, "DIEPVRIES")
	assert.Contains(t, text, "zaterdag 12-12-2026")
	assert.Contains(t, text, "Bestelling #29371")
}

func TestRenderOwnDeliveryLabel_saysWhenNotBookedYet(t *testing.T) {
	l := ownLabel("en")
	l.DeliveryDate = time.Time{}
	data, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(l)
	require.NoError(t, err)
	text, err := pdf.NewGxPDFExtractor().ExtractText(data)
	require.NoError(t, err)
	assert.Contains(t, text, "Appointment not booked yet")
}

func TestRenderOwnDeliveryLabel_refusesACodeCode128CannotHold(t *testing.T) {
	l := ownLabel("en")
	l.Barcode = "OWN€"
	_, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(l)
	assert.Error(t, err)
}

func TestRenderOwnDeliveryLabel_onePagePerPackageWithItsNumber(t *testing.T) {
	l := ownLabel("nl")
	l.Packages = 3
	data, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(l)
	require.NoError(t, err)

	assert.Len(t, regexp.MustCompile(`/Type /Page\b`).FindAll(data, -1), 3)
	text, err := pdf.NewGxPDFExtractor().ExtractText(data)
	require.NoError(t, err)
	for _, want := range []string{"PAKKET 1/3", "PAKKET 2/3", "PAKKET 3/3"} {
		assert.Contains(t, text, want)
	}
}

func TestRenderOwnDeliveryLabel_aSinglePackageHasNoCount(t *testing.T) {
	l := ownLabel("en")
	l.Packages = 1
	data, err := docpdf.DeliveryLabelRenderer{}.RenderOwnDeliveryLabel(l)
	require.NoError(t, err)

	assert.Len(t, regexp.MustCompile(`/Type /Page\b`).FindAll(data, -1), 1)
	text, err := pdf.NewGxPDFExtractor().ExtractText(data)
	require.NoError(t, err)
	assert.NotContains(t, text, "1/1")
	assert.NotContains(t, text, "PACKAGE")
}
