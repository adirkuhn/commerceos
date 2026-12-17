package actions

//events:delegated UpdateQuoteUseCase records quotes.quote.updated; invoices Service.UpdateDraft records invoices.invoice.updated

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/assistant"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/quotes"
)

var (
	// ErrNotADraft: only a draft quote or draft invoice can be changed.
	ErrNotADraft = errors.New("only a draft can be changed")
	// ErrDraftChanged: someone changed the draft after it was proposed.
	ErrDraftChanged = errors.New("the draft changed since this was proposed -- ask the assistant again")
)

type quoteUpdater interface {
	Execute(ctx context.Context, id string, in quotes.Input) (*quotes.Quote, error)
}

type invoiceDraftEditor interface {
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
	Preview(ctx context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error)
	UpdateDraft(ctx context.Context, id string, in appinvoices.DraftInput) (*invoices.Invoice, error)
}

const (
	docQuote   = "quote"
	docInvoice = "invoice"
)

// UpdateDraftAction proposes a change to a draft quote or draft invoice:
// its customer, its lines, or the discount. Everything else on it stays,
// and confirming saves the whole record through the update use case.
// Issued invoices and final quotes are never touched.
type UpdateDraftAction struct {
	prices      priceLister
	customers   customerGetter
	vatCodes    vatCodeLister
	quotes      quoteGetter
	updateQuote quoteUpdater
	invoices    invoiceDraftEditor
}

func NewUpdateDraftAction(prices priceLister, customers customerGetter, vatCodes vatCodeLister, getQuote quoteGetter, updateQuote quoteUpdater, invoices invoiceDraftEditor) *UpdateDraftAction {
	return &UpdateDraftAction{prices: prices, customers: customers, vatCodes: vatCodes, quotes: getQuote, updateQuote: updateQuote, invoices: invoices}
}

var _ appassistant.ProposalAction = (*UpdateDraftAction)(nil)

func (a *UpdateDraftAction) Kind() assistant.ProposalKind { return assistant.KindUpdateDraft }

func (a *UpdateDraftAction) Tool() assistant.ToolDefinition {
	return assistant.ToolDefinition{
		Name: "propose_draft_update",
		Description: "Propose a change to a draft quote or draft invoice for the user to confirm: set its customer, replace its " +
			"lines, or change the discount (which re-prices the product lines from the catalog). Only drafts -- a final quote " +
			"or an issued invoice can't be changed. Leave out what stays as it is. After this call, stop and tell them the " +
			"proposal is ready.",
		Parameters: object(map[string]any{
			"document":         map[string]any{"type": "string", "enum": []string{docQuote, docInvoice}, "description": "What to change."},
			"id":               str("The draft's id."),
			"customer_id":      str("The customer to set (find them, or propose_customer first)."),
			"discount_percent": map[string]any{"type": "number", "minimum": 0, "maximum": 100, "description": "Discount off the shop's prices, in percent."},
			"lines": map[string]any{"type": "array", "minItems": 1, "maxItems": maxQuoteLines, "items": lineSchema(),
				"description": "The new lines; they replace all lines."},
		}, "document", "id"),
	}
}

type draftArgs struct {
	Document        string          `json:"document"`
	ID              string          `json:"id"`
	CustomerID      *string         `json:"customer_id"`
	DiscountPercent *float64        `json:"discount_percent"`
	Lines           []quoteLineArgs `json:"lines"`
}

// draftPayload is the whole record as it will be saved, and when the draft
// was last changed -- a confirm after another change is refused.
type draftPayload struct {
	Document  string                  `json:"document"`
	ID        string                  `json:"id"`
	UpdatedAt time.Time               `json:"updated_at"`
	Quote     *quotes.Input           `json:"quote,omitempty"`
	Invoice   *appinvoices.DraftInput `json:"invoice,omitempty"`
}

type draftState struct {
	Name                string             `json:"name"`
	Customer            *customerPreview   `json:"customer"`
	DiscountBasisPoints int                `json:"discount_basis_points"`
	CurrencyCode        string             `json:"currency_code"`
	PricesIncludeTax    bool               `json:"prices_include_tax"`
	Lines               []quoteLinePreview `json:"lines"`
	TotalMinorUnits     int64              `json:"total_minor_units"`
}

type draftPreview struct {
	Document string     `json:"document"`
	ID       string     `json:"id"`
	Before   draftState `json:"before"`
	After    draftState `json:"after"`
}

func (a *UpdateDraftAction) Prepare(ctx context.Context, args json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	var in draftArgs
	if err := decode(args, &in); err != nil {
		return nil, nil, err
	}
	if in.CustomerID == nil && in.DiscountPercent == nil && in.Lines == nil {
		return nil, nil, fmt.Errorf("%w: nothing to change -- give customer_id, lines or discount_percent", ErrInvalidArguments)
	}
	if in.Lines != nil || in.DiscountPercent != nil {
		pct := 0.0
		if in.DiscountPercent != nil {
			pct = *in.DiscountPercent
		}
		if err := checkLines(orPlaceholder(in.Lines), pct); err != nil {
			return nil, nil, err
		}
	}
	var customer *customerPreview
	if in.CustomerID != nil {
		c, err := a.customers.Execute(ctx, *in.CustomerID)
		if err != nil {
			return nil, nil, fmt.Errorf("customer %s: %w -- look it up with search_customers", *in.CustomerID, err)
		}
		customer = &customerPreview{ID: c.ID, Name: c.DisplayName(), Email: c.Email}
	}

	var payload draftPayload
	var preview draftPreview
	var err error
	switch in.Document {
	case docQuote:
		payload, preview, err = a.prepareQuote(ctx, in, customer)
	case docInvoice:
		payload, preview, err = a.prepareInvoice(ctx, in, customer)
	default:
		return nil, nil, fmt.Errorf("%w: document is quote or invoice", ErrInvalidArguments)
	}
	if err != nil {
		return nil, nil, err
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

// orPlaceholder lets checkLines judge a discount when no lines were given.
func orPlaceholder(lines []quoteLineArgs) []quoteLineArgs {
	if lines != nil {
		return lines
	}
	return []quoteLineArgs{{ProductID: "-", SKUID: "-", Quantity: 1}}
}

// newLines are the lines the change asks for: the given ones, or -- when
// only the discount changes -- the draft's product lines again, re-priced.
// ok is false when the lines stay as they are.
func newLines(in draftArgs, current []quoteLineArgs) ([]quoteLineArgs, int, bool) {
	if in.Lines == nil && in.DiscountPercent == nil {
		return nil, 0, false
	}
	bp := 0
	if in.DiscountPercent != nil {
		bp = discountBasisPoints(*in.DiscountPercent)
	}
	if in.Lines != nil {
		return in.Lines, bp, true
	}
	return current, bp, true
}

func (a *UpdateDraftAction) prepareQuote(ctx context.Context, in draftArgs, customer *customerPreview) (draftPayload, draftPreview, error) {
	q, err := a.quotes.Execute(ctx, in.ID)
	if err != nil {
		return draftPayload{}, draftPreview{}, fmt.Errorf("quote %s: %w", in.ID, err)
	}
	if !q.IsDraft() {
		return draftPayload{}, draftPreview{}, fmt.Errorf("%w: quote %s is final", ErrNotADraft, quotes.Reference(q.Number))
	}
	before, err := a.quoteState(ctx, q)
	if err != nil {
		return draftPayload{}, draftPreview{}, err
	}
	date := q.QuoteDate
	next := quotes.Input{
		CustomerID: q.CustomerID(), ReferenceText: q.ReferenceText, QuoteDate: &date, ValidUntil: q.ValidUntil,
		PricesIncludeTax: q.PricesIncludeTax, DiscountBasisPoints: q.DiscountBasisPoints, CurrencyCode: q.CurrencyCode,
		Lines: append([]quotes.Line(nil), q.Lines...), LayoutID: q.LayoutID,
	}
	after := before
	if customer != nil {
		id := customer.ID
		next.CustomerID, after.Customer = &id, customer
	}
	var current []quoteLineArgs
	for _, l := range q.Lines {
		if !l.IsFree() {
			current = append(current, quoteLineArgs{ProductID: l.ProductID, SKUID: l.SKUID, Quantity: l.Quantity})
		}
	}
	if lines, bp, ok := newLines(in, current); ok {
		priced, currency, inclTax, err := priceLines(ctx, a.prices, lines, bp)
		if err != nil {
			return draftPayload{}, draftPreview{}, err
		}
		next.Lines, next.DiscountBasisPoints, next.CurrencyCode, next.PricesIncludeTax = nil, bp, currency, inclTax
		after.Lines, after.TotalMinorUnits, after.DiscountBasisPoints, after.CurrencyCode, after.PricesIncludeTax = nil, 0, bp, currency, inclTax
		for _, l := range priced {
			next.Lines = append(next.Lines, quotes.Line{ProductID: l.ProductID, SKUID: l.SKUID, Quantity: l.Quantity, UnitPriceMinorUnits: l.Unit})
			after.Lines = append(after.Lines, l.preview())
			after.TotalMinorUnits += l.Unit * l.Quantity
		}
		if in.Lines == nil {
			// Only the discount changed: free lines keep their price.
			for i, l := range q.Lines {
				if l.IsFree() {
					next.Lines = append(next.Lines, l)
					after.Lines = append(after.Lines, before.Lines[i])
					after.TotalMinorUnits += before.Lines[i].LineTotalMinorUnits
				}
			}
		}
	}
	// Dry run of the quote rules.
	probe := *q
	if err := probe.Revise(next, q.UpdatedAt); err != nil {
		return draftPayload{}, draftPreview{}, fmt.Errorf("the quote isn't valid: %w", err)
	}
	return draftPayload{Document: docQuote, ID: q.ID, UpdatedAt: q.UpdatedAt, Quote: &next},
		draftPreview{Document: docQuote, ID: q.ID, Before: before, After: after}, nil
}

func (a *UpdateDraftAction) quoteState(ctx context.Context, q *quotes.Quote) (draftState, error) {
	s := draftState{Name: q.ReferenceText, DiscountBasisPoints: q.DiscountBasisPoints, CurrencyCode: q.CurrencyCode, PricesIncludeTax: q.PricesIncludeTax}
	if q.Customer != nil {
		s.Customer = &customerPreview{ID: q.Customer.ID, Name: q.Customer.Name, Email: q.Customer.Email}
	}
	rows, err := a.rowsFor(ctx, quoteProductIDs(q.Lines))
	if err != nil {
		return draftState{}, err
	}
	for _, l := range q.Lines {
		lp := quoteLinePreview{ProductID: l.ProductID, SKUID: l.SKUID, ProductName: l.Description, Quantity: l.Quantity,
			UnitPriceMinorUnits: l.UnitPriceMinorUnits, LineTotalMinorUnits: l.Quantity * l.UnitPriceMinorUnits}
		if r, ok := rows[l.SKUID]; ok {
			lp.ProductName, lp.VariantName, lp.SKUCode = r.ProductName, r.VariantName, r.SKUCode
		}
		s.Lines = append(s.Lines, lp)
		s.TotalMinorUnits += lp.LineTotalMinorUnits
	}
	return s, nil
}

// rowsFor names the products on a draft; a product no longer sold is
// shown by what the draft itself says.
func (a *UpdateDraftAction) rowsFor(ctx context.Context, productIDs []string) (map[string]apppms.PriceListRow, error) {
	rows := map[string]apppms.PriceListRow{}
	if len(productIDs) == 0 {
		return rows, nil
	}
	priced, err := a.prices.Execute(ctx, apppms.ListPriceListInput{Page: 1, PerPage: maxQuoteLines, ProductIDs: productIDs})
	if err != nil {
		return nil, fmt.Errorf("load products: %w", err)
	}
	for _, r := range priced.Rows {
		rows[r.SKUID] = r
	}
	return rows, nil
}

func quoteProductIDs(lines []quotes.Line) []string {
	var args []quoteLineArgs
	for _, l := range lines {
		if !l.IsFree() {
			args = append(args, quoteLineArgs{ProductID: l.ProductID})
		}
	}
	return productIDs(args)
}

func (a *UpdateDraftAction) prepareInvoice(ctx context.Context, in draftArgs, customer *customerPreview) (draftPayload, draftPreview, error) {
	inv, err := a.invoices.Get(ctx, in.ID)
	if err != nil {
		return draftPayload{}, draftPreview{}, fmt.Errorf("invoice %s: %w", in.ID, err)
	}
	if inv.Status != invoices.Draft {
		return draftPayload{}, draftPreview{}, fmt.Errorf("%w: invoice %s is issued", ErrNotADraft, inv.Number)
	}
	before, err := a.invoiceState(ctx, inv)
	if err != nil {
		return draftPayload{}, draftPreview{}, err
	}
	next := invoiceInputOf(inv)
	after := before
	if customer != nil && (inv.CustomerID == nil || *inv.CustomerID != customer.ID) {
		// Another customer: their address, language, term and workflow.
		id := customer.ID
		next.CustomerID, next.BillTo, next.Language, next.PaymentTermDays, next.WorkflowID = &id, nil, "", nil, nil
		after.Customer = customer
	}
	var current []quoteLineArgs
	for _, l := range inv.Lines {
		if l.ProductID != nil && l.SKUID != nil {
			current = append(current, quoteLineArgs{ProductID: *l.ProductID, SKUID: *l.SKUID, Quantity: l.QuantityMilli / 1000})
		}
	}
	if lines, bp, ok := newLines(in, current); ok {
		priced, currency, inclTax, err := priceLines(ctx, a.prices, lines, bp)
		if err != nil {
			return draftPayload{}, draftPreview{}, err
		}
		codes, err := a.vatCodes.Execute(ctx)
		if err != nil {
			return draftPayload{}, draftPreview{}, fmt.Errorf("load VAT codes: %w", err)
		}
		next.Lines, next.Currency, next.PricesIncludeTax = nil, currency, inclTax
		after.Lines, after.TotalMinorUnits, after.DiscountBasisPoints, after.CurrencyCode, after.PricesIncludeTax = nil, 0, bp, currency, inclTax
		for i, l := range priced {
			code, err := salesCodeFor(codes, l.Row)
			if err != nil {
				return draftPayload{}, draftPreview{}, fmt.Errorf("line %d: %w", i+1, err)
			}
			next.Lines = append(next.Lines, appinvoices.LineInput{
				Description: lineDescription(l.Row), QuantityMilli: l.Quantity * 1000, UnitPriceMinor: l.Unit,
				VATCodeID: ptrTo(code), ProductID: ptrTo(l.ProductID), SKUID: ptrTo(l.SKUID),
			})
			after.Lines = append(after.Lines, l.preview())
			after.TotalMinorUnits += l.Unit * l.Quantity
		}
		if in.Lines == nil {
			// Only the discount changed: lines without a product stay.
			for i, l := range inv.Lines {
				if l.ProductID == nil || l.SKUID == nil {
					next.Lines = append(next.Lines, invoiceInputOf(inv).Lines[i])
					after.Lines = append(after.Lines, before.Lines[i])
					after.TotalMinorUnits += before.Lines[i].LineTotalMinorUnits
				}
			}
		}
	}
	if _, err := a.invoices.Preview(ctx, next); err != nil {
		return draftPayload{}, draftPreview{}, fmt.Errorf("the invoice isn't valid: %w", err)
	}
	return draftPayload{Document: docInvoice, ID: inv.ID, UpdatedAt: inv.UpdatedAt, Invoice: &next},
		draftPreview{Document: docInvoice, ID: inv.ID, Before: before, After: after}, nil
}

func (a *UpdateDraftAction) invoiceState(ctx context.Context, inv *invoices.Invoice) (draftState, error) {
	s := draftState{Name: inv.Reference, CurrencyCode: inv.Currency, PricesIncludeTax: inv.PricesIncludeTax}
	switch {
	case inv.CustomerID != nil:
		c, err := a.customers.Execute(ctx, *inv.CustomerID)
		if err != nil {
			return draftState{}, fmt.Errorf("the invoice's customer: %w", err)
		}
		s.Customer = &customerPreview{ID: c.ID, Name: c.DisplayName(), Email: c.Email}
	case strings.TrimSpace(inv.BillTo.Name) != "":
		s.Customer = &customerPreview{Name: inv.BillTo.Name, Email: inv.BillTo.Email}
	}
	for _, l := range inv.Lines {
		lp := quoteLinePreview{ProductName: l.Description, Quantity: l.QuantityMilli / 1000,
			UnitPriceMinorUnits: l.UnitPriceMinor, LineTotalMinorUnits: inv.LineAmount(l)}
		if l.ProductID != nil {
			lp.ProductID = *l.ProductID
		}
		if l.SKUID != nil {
			lp.SKUID = *l.SKUID
		}
		s.Lines = append(s.Lines, lp)
		s.TotalMinorUnits += lp.LineTotalMinorUnits
	}
	return s, nil
}

// invoiceInputOf is the draft as it stands, field for field, so saving it
// back changes nothing the proposal doesn't.
func invoiceInputOf(inv *invoices.Invoice) appinvoices.DraftInput {
	billTo := inv.BillTo
	term := inv.PaymentTermDays
	in := appinvoices.DraftInput{
		CustomerID: inv.CustomerID, BillTo: &billTo, Reference: inv.Reference, Currency: inv.Currency,
		PricesIncludeTax: inv.PricesIncludeTax, Language: inv.Language, IssueDate: inv.IssueDate, PaymentTermDays: &term,
		WorkflowID: inv.WorkflowID, Notes: inv.Notes, LayoutID: inv.LayoutID,
	}
	for _, l := range inv.Lines {
		// Its id: a line copied from an order keeps its amounts.
		in.Lines = append(in.Lines, appinvoices.LineInput{
			ID: l.ID, Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID,
			ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID,
		})
	}
	return in
}

func (a *UpdateDraftAction) Execute(ctx context.Context, payload json.RawMessage, _ appassistant.ConfirmChoices) (appassistant.ActionResult, error) {
	var p draftPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: decode payload: %w", err)
	}
	switch {
	case p.Document == docQuote && p.Quote != nil:
		q, err := a.quotes.Execute(ctx, p.ID)
		if err != nil {
			return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: %w", err)
		}
		if !q.IsDraft() {
			return appassistant.ActionResult{}, ErrNotADraft
		}
		if !q.UpdatedAt.Equal(p.UpdatedAt) {
			return appassistant.ActionResult{}, ErrDraftChanged
		}
		saved, err := a.updateQuote.Execute(ctx, p.ID, *p.Quote)
		if err != nil {
			return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: %w", err)
		}
		return appassistant.ActionResult{ID: saved.ID}, nil
	case p.Document == docInvoice && p.Invoice != nil:
		inv, err := a.invoices.Get(ctx, p.ID)
		if err != nil {
			return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: %w", err)
		}
		if inv.Status != invoices.Draft {
			return appassistant.ActionResult{}, ErrNotADraft
		}
		if !inv.UpdatedAt.Equal(p.UpdatedAt) {
			return appassistant.ActionResult{}, ErrDraftChanged
		}
		saved, err := a.invoices.UpdateDraft(ctx, p.ID, *p.Invoice)
		if err != nil {
			return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: %w", err)
		}
		return appassistant.ActionResult{ID: saved.ID}, nil
	}
	return appassistant.ActionResult{}, fmt.Errorf("updateDraftAction: payload names no document")
}
