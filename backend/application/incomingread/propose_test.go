package incomingread

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/recognize"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
)

var today = time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC)

func codes() []vat.Code {
	return []vat.Code{
		{ID: "high", Key: "purchase_high", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true, Position: 1},
		{ID: "rev-high", Key: "purchase_reverse_high", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true, Position: 2},
		{ID: "low", Key: "purchase_low", Kind: vat.Purchase, RateBasisPoints: 900, Active: true, Position: 3},
		{ID: "sales-high", Key: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100, Active: true},
		{ID: "none", Key: "purchase_none", Kind: vat.Purchase, RateBasisPoints: 0, Active: true, Position: 4},
	}
}

func sure[T any](v T) recognize.Value[T] {
	return recognize.Value[T]{V: v, Found: true, Confidence: recognize.Certain}
}

func unsure[T any](v T) recognize.Value[T] {
	return recognize.Value[T]{V: v, Found: true, Confidence: recognize.Uncertain}
}

func str(s string) *string { return &s }

func TestPropose_LinesWithTheirVATCodes(t *testing.T) {
	e := recognize.Extraction{
		Kind: sure(recognize.KindPurchaseInvoice), Reference: sure("F-17"), Date: sure(today), Currency: sure("eur"),
		PricesInclTax: sure(false), TotalInclTax: sure(recognize.Amount(13190)),
		Lines: []recognize.Line{
			{Description: "Paper", Quantity: sure("2"), Price: sure(recognize.Amount(5000)), TaxRate: sure("21")},
			{Description: "Coffee", Quantity: sure("1"), Total: sure(recognize.Amount(1000)), TaxRate: sure("9")},
		},
	}

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes(), language: locale.English})

	require.True(t, p.Lines.Set)
	assert.Equal(t, incoming.MarkRead, p.Lines.Mark)
	assert.Equal(t, int64(2000), p.Lines.V[0].QuantityMilli)
	assert.Equal(t, "high", *p.Lines.V[0].VATCodeID)
	assert.Equal(t, 2100, p.Lines.V[0].VATRateBasisPoints)
	assert.Equal(t, "low", *p.Lines.V[1].VATCodeID)
	assert.Equal(t, int64(1000), p.Lines.V[1].UnitPriceMinor)
	assert.Equal(t, "EUR", p.Currency.V)
	assert.Equal(t, incoming.MarkRead, p.Reference.Mark)
	assert.Equal(t, int64(13190), *p.readTotal)
}

func TestPropose_LinesThatDoNotAddUpAreUnsure(t *testing.T) {
	e := recognize.Extraction{
		PricesInclTax: sure(true), TotalInclTax: sure(recognize.Amount(9999)),
		Lines: []recognize.Line{{Description: "Paper", Quantity: sure("1"), Price: sure(recognize.Amount(1210)), TaxRate: sure("21")}},
	}
	p := propose(e, proposalInput{kind: incoming.Receipt, codes: codes()})
	assert.Equal(t, incoming.MarkUnsure, p.Lines.Mark)
}

func TestPropose_OneLinePerVATRateWithoutLines(t *testing.T) {
	e := recognize.Extraction{
		TotalInclTax: sure(recognize.Amount(12100)),
		VAT:          []recognize.VAT{{Rate: "21", Taxable: 10000, Tax: 2100, ReverseCharge: true}},
	}

	p := propose(e, proposalInput{kind: incoming.PurchaseInvoice, codes: codes(), language: locale.Dutch})

	require.Len(t, p.Lines.V, 1)
	assert.Equal(t, "Inkoop", p.Lines.V[0].Description)
	assert.Equal(t, int64(10000), p.Lines.V[0].UnitPriceMinor)
	assert.Equal(t, "rev-high", *p.Lines.V[0].VATCodeID, "reverse-charged VAT takes the reverse-charge code")
	assert.False(t, p.PricesIncludeTax.V)
}

func TestPropose_OnlyATotalIsOneUnsureLineInclVAT(t *testing.T) {
	p := propose(recognize.Extraction{TotalInclTax: unsure(recognize.Amount(450))}, proposalInput{kind: incoming.Receipt, codes: codes(), language: locale.Portuguese})
	require.Len(t, p.Lines.V, 1)
	assert.Equal(t, "Compra", p.Lines.V[0].Description)
	assert.Nil(t, p.Lines.V[0].VATCodeID)
	assert.True(t, p.PricesIncludeTax.V)
	assert.Equal(t, incoming.MarkUnsure, p.Lines.Mark)
}

func TestPropose_SupplierMatchTermAndMemory(t *testing.T) {
	term := 30
	sup := &suppliersDomain.Supplier{ID: "sup-1", PaymentTermDays: &term, DefaultLedgerAccountID: str("acc-default")}
	mem := incoming.SupplierMemory{Lines: map[string]incoming.Remembered{"diesel": {LedgerAccountID: str("acc-fuel"), DocumentID: "doc-old"}}}
	e := recognize.Extraction{
		Date: sure(today), TotalInclTax: sure(recognize.Amount(6050)), PricesInclTax: sure(true),
		Lines: []recognize.Line{
			{Description: "Diesel 40 L", Quantity: sure("1"), Price: sure(recognize.Amount(5000)), TaxRate: sure("21")},
			{Description: "Car wash", Quantity: sure("1"), Price: sure(recognize.Amount(1050)), TaxRate: sure("21")},
		},
	}

	p := propose(e, proposalInput{kind: incoming.Receipt, codes: codes(), supplier: sup, matchedBy: recognize.ByIBAN, memory: mem})

	assert.Equal(t, "sup-1", p.SupplierID.V)
	assert.Equal(t, incoming.MarkRead, p.SupplierID.Mark, "an IBAN identifies the supplier")
	assert.Equal(t, today.AddDate(0, 0, 30), p.DueDate.V)
	assert.Equal(t, incoming.MarkMemory, p.DueDate.Mark)
	assert.Equal(t, "acc-fuel", *p.Lines.V[0].LedgerAccountID)
	assert.Equal(t, "acc-default", *p.Lines.V[1].LedgerAccountID)
	assert.Equal(t, incoming.MarkMemory, p.Categories)
	assert.Equal(t, "doc-old", p.memorySource)
}

func TestPropose_ANameMatchIsUnsure(t *testing.T) {
	p := propose(recognize.Extraction{}, proposalInput{kind: incoming.PurchaseInvoice, supplier: &suppliersDomain.Supplier{ID: "s"}, matchedBy: recognize.ByName})
	assert.Equal(t, incoming.MarkUnsure, p.SupplierID.Mark)
	assert.False(t, p.Lines.Set)
}
