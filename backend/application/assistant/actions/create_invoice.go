package actions

//events:delegated invoices Service.CreateDraft records invoices.invoice.created

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/assistant"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type vatCodeLister interface {
	Execute(ctx context.Context) ([]vat.Code, error)
}

// invoiceDrafts makes draft invoices: Preview fills one in without saving
// (a dry run of the invoice rules), CreateDraft saves it.
type invoiceDrafts interface {
	Preview(ctx context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error)
	CreateDraft(ctx context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error)
}

// CreateInvoiceAction proposes a draft invoice for a known customer,
// priced like a quote; confirming saves the draft. It is never issued here:
// the user checks and issues it.
type CreateInvoiceAction struct {
	prices    priceLister
	customers customerGetter
	vatCodes  vatCodeLister
	drafts    invoiceDrafts
}

func NewCreateInvoiceAction(prices priceLister, customers customerGetter, vatCodes vatCodeLister, drafts invoiceDrafts) *CreateInvoiceAction {
	return &CreateInvoiceAction{prices: prices, customers: customers, vatCodes: vatCodes, drafts: drafts}
}

var _ appassistant.ProposalAction = (*CreateInvoiceAction)(nil)

func (a *CreateInvoiceAction) Kind() assistant.ProposalKind { return assistant.KindCreateInvoice }

func (a *CreateInvoiceAction) Tool() assistant.ToolDefinition {
	return assistant.ToolDefinition{
		Name: "propose_invoice",
		Description: "Propose a draft invoice for the user to confirm -- only after they chose to skip the quote and order. " +
			"Look the products up first (search, get_product) for each product_id and sku_id, and the customer for " +
			"customer_id (propose_customer first if they don't exist yet). Confirming saves a draft; the user issues it " +
			"themselves. After this call, stop and tell them the proposal is ready.",
		Parameters: object(map[string]any{
			"customer_id":      str("The customer's id."),
			"reference":        str("What the invoice is about, in the user's words; optional. Never the customer's name."),
			"discount_percent": map[string]any{"type": "number", "minimum": 0, "maximum": 100, "description": "Discount off the shop's prices, in percent."},
			"lines":            map[string]any{"type": "array", "minItems": 1, "maxItems": maxQuoteLines, "items": lineSchema()},
		}, "customer_id", "lines"),
	}
}

type invoiceArgs struct {
	CustomerID      string          `json:"customer_id"`
	Reference       string          `json:"reference"`
	DiscountPercent float64         `json:"discount_percent"`
	Lines           []quoteLineArgs `json:"lines"`
}

// invoicePayload is the draft as it will be saved.
type invoicePayload struct {
	CustomerID          string               `json:"customer_id"`
	Reference           string               `json:"reference"`
	Currency            string               `json:"currency"`
	PricesIncludeTax    bool                 `json:"prices_include_tax"`
	DiscountBasisPoints int                  `json:"discount_basis_points"`
	Lines               []invoicePayloadLine `json:"lines"`
}

type invoicePayloadLine struct {
	ProductID           string `json:"product_id"`
	SKUID               string `json:"sku_id"`
	Description         string `json:"description"`
	Quantity            int64  `json:"quantity"`
	UnitPriceMinorUnits int64  `json:"unit_price_minor_units"`
	VATCodeID           string `json:"vat_code_id"`
}

type invoicePreview struct {
	Reference           string             `json:"reference"`
	Customer            *customerPreview   `json:"customer"`
	DiscountBasisPoints int                `json:"discount_basis_points"`
	CurrencyCode        string             `json:"currency_code"`
	PricesIncludeTax    bool               `json:"prices_include_tax"`
	Lines               []quoteLinePreview `json:"lines"`
	TotalMinorUnits     int64              `json:"total_minor_units"`
}

func (a *CreateInvoiceAction) Prepare(ctx context.Context, args json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	var in invoiceArgs
	if err := decode(args, &in); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return nil, nil, fmt.Errorf("%w: customer_id is required -- find the customer, or propose_customer first", ErrInvalidArguments)
	}
	if err := checkLines(in.Lines, in.DiscountPercent); err != nil {
		return nil, nil, err
	}
	c, err := a.customers.Execute(ctx, in.CustomerID)
	if err != nil {
		return nil, nil, fmt.Errorf("customer %s: %w -- look it up with search_customers", in.CustomerID, err)
	}
	bp := discountBasisPoints(in.DiscountPercent)
	priced, currency, inclTax, err := priceLines(ctx, a.prices, in.Lines, bp)
	if err != nil {
		return nil, nil, err
	}
	codes, err := a.vatCodes.Execute(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load VAT codes: %w", err)
	}

	payload := invoicePayload{CustomerID: c.ID, Reference: strings.TrimSpace(in.Reference), Currency: currency, PricesIncludeTax: inclTax, DiscountBasisPoints: bp}
	preview := invoicePreview{
		Reference: payload.Reference, Customer: &customerPreview{ID: c.ID, Name: c.DisplayName(), Email: c.Email},
		DiscountBasisPoints: bp, CurrencyCode: currency, PricesIncludeTax: inclTax,
	}
	for i, l := range priced {
		code, err := salesCodeFor(codes, l.Row)
		if err != nil {
			return nil, nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		payload.Lines = append(payload.Lines, invoicePayloadLine{
			ProductID: l.ProductID, SKUID: l.SKUID, Description: lineDescription(l.Row), Quantity: l.Quantity,
			UnitPriceMinorUnits: l.Unit, VATCodeID: code,
		})
		preview.Lines = append(preview.Lines, l.preview())
		preview.TotalMinorUnits += l.Unit * l.Quantity
	}

	// Dry run of the invoice rules, so a bad proposal is caught now.
	if _, err := a.drafts.Preview(ctx, payload.input()); err != nil {
		return nil, nil, fmt.Errorf("the invoice isn't valid: %w", err)
	}
	payloadJSON, err := encode(payload)
	if err != nil {
		return nil, nil, err
	}
	previewJSON, err := encode(preview)
	if err != nil {
		return nil, nil, err
	}
	return payloadJSON, previewJSON, nil
}

func (p invoicePayload) input() appinvoices.DraftInput {
	id := p.CustomerID
	in := appinvoices.DraftInput{CustomerID: &id, Reference: p.Reference, Currency: p.Currency, PricesIncludeTax: p.PricesIncludeTax}
	for _, l := range p.Lines {
		in.Lines = append(in.Lines, appinvoices.LineInput{
			Description: l.Description, QuantityMilli: l.Quantity * 1000, UnitPriceMinor: l.UnitPriceMinorUnits,
			VATCodeID: ptrTo(l.VATCodeID), ProductID: ptrTo(l.ProductID), SKUID: ptrTo(l.SKUID),
		})
	}
	return in
}

func (a *CreateInvoiceAction) Execute(ctx context.Context, payload json.RawMessage, _ appassistant.ConfirmChoices) (appassistant.ActionResult, error) {
	var p invoicePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return appassistant.ActionResult{}, fmt.Errorf("createInvoiceAction: decode payload: %w", err)
	}
	inv, err := a.drafts.CreateDraft(ctx, p.input())
	if err != nil {
		return appassistant.ActionResult{}, fmt.Errorf("createInvoiceAction: %w", err)
	}
	// A draft has no number yet; the reference text stays out of the ref,
	// which goes into events.
	return appassistant.ActionResult{ID: inv.ID}, nil
}

// salesCodeFor is the shop's own active sales VAT code at the SKU's rate,
// the default code first.
func salesCodeFor(codes []vat.Code, row apppms.PriceListRow) (string, error) {
	if !row.TaxRateConfigured {
		return "", fmt.Errorf("%s has no VAT rate set up -- the user must fix it in the product's settings", row.ProductName)
	}
	var best *vat.Code
	for i := range codes {
		c := codes[i]
		if c.Kind != vat.Sales || !c.Active || c.Country != "" || int64(c.RateBasisPoints) != row.TaxRateBasisPoints {
			continue
		}
		if best == nil || (c.IsDefault && !best.IsDefault) || (c.IsDefault == best.IsDefault && c.Position < best.Position) {
			best = &c
		}
	}
	if best == nil {
		return "", fmt.Errorf("the shop has no active sales VAT code at %d.%02d%%", row.TaxRateBasisPoints/100, row.TaxRateBasisPoints%100)
	}
	return best.ID, nil
}

// lineDescription names a product line the way quote conversion does.
func lineDescription(row apppms.PriceListRow) string {
	if row.VariantName != "" && row.VariantName != row.ProductName {
		return row.ProductName + " — " + row.VariantName
	}
	return row.ProductName
}

func ptrTo(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
