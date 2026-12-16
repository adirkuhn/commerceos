package tax

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// OrderProblems records, in the caller's transaction, that an order has a
// line without a VAT code (application/posting.OrderProblems).
type OrderProblems interface {
	Record(ctx context.Context, orderID, code string) error
}

// SalesLineCodes gives the lines of a sales order coming in from a
// channel (WooCommerce, bol.com, the POS) their VAT code: the one place
// that turns what a channel charged into one of the shop's codes (see
// vat.SalesCodes.For). It reads inside the caller's transaction.
type SalesLineCodes struct {
	codes    vat.Repository
	links    taxDomain.ExternalTaxClassLinkRepository
	problems OrderProblems
}

func NewSalesLineCodes(codes vat.Repository, links taxDomain.ExternalTaxClassLinkRepository, problems OrderProblems) *SalesLineCodes {
	return &SalesLineCodes{codes: codes, links: links, problems: problems}
}

// ForOrder reads the shop's codes and, for a provider (one whose tax
// classes are linked, such as "woocommerce"), its class links: once per
// order, never per line. "" reads no links.
func (s *SalesLineCodes) ForOrder(ctx context.Context, provider string) (*OrderCodes, error) {
	codes, err := s.codes.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("salesLineCodes: %w", err)
	}
	o := &OrderCodes{codes: vat.NewSalesCodes(codes), classes: map[string]string{}, problems: s.problems}
	if provider == "" {
		return o, nil
	}
	links, err := s.links.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("salesLineCodes: %w", err)
	}
	for _, l := range links {
		if l.Provider == provider {
			o.classes[l.ExternalSlug] = l.VATCodeID
		}
	}
	return o, nil
}

// OrderCodes picks the codes of one order's lines.
type OrderCodes struct {
	codes    vat.SalesCodes
	classes  map[string]string
	problems OrderProblems
	missing  int
}

// Class is the code the first of slugs that is linked points at; nil when
// none is.
func (o *OrderCodes) Class(slugs ...string) *string {
	for _, slug := range slugs {
		if id, ok := o.classes[slug]; ok {
			return &id
		}
	}
	return nil
}

// Pick is the code of a line; nil when none fits, which Done reports.
func (o *OrderCodes) Pick(l vat.SoldLine) *string {
	if !o.codes.Uses() {
		// A shop that keeps no VAT codes: the product's, as it always was.
		return l.ProductCodeID
	}
	id, ok := o.codes.For(l)
	if !ok {
		o.missing++
		return nil
	}
	return &id
}

// PickUntaxed is the code, with its rate, of a line priced without VAT
// by a channel that always owes VAT (vat.SalesCodes.ForUntaxed). ok is
// false when the line is not Untaxed, the shop keeps no VAT codes, or no
// code is known: Pick decides then.
func (o *OrderCodes) PickUntaxed(l vat.SoldLine) (id string, rate int, ok bool) {
	if !l.Untaxed() || !o.codes.Uses() {
		return "", 0, false
	}
	c, ok := o.codes.ForUntaxed(l)
	if !ok {
		return "", 0, false
	}
	return c.ID, c.RateBasisPoints, true
}

// Uses says whether the shop keeps VAT codes (has an active sales code).
func (o *OrderCodes) Uses() bool { return o.codes.Uses() }

// Rate is the rate of the shop's code id; ok is false when it has no such
// code.
func (o *OrderCodes) Rate(id *string) (int, bool) {
	if id == nil {
		return 0, false
	}
	return o.codes.Rate(*id)
}

// FollowGoods prices a charge that has no rate of its own (shipping, a
// fee) at the VAT of goods: split over their codes in proportion to their
// net (vat.FollowGoods), each share priced at its code's rate, VAT
// included in amount or on top of it as inclusive says. A share whose
// goods have no code takes the shop's default (a missing code when it has
// none, which Done reports).
func (o *OrderCodes) FollowGoods(goods []omsDomain.SalesOrderLineItem, amount int64, inclusive bool) []PricedShare {
	nets := make([]vat.GoodsNet, 0, len(goods))
	for _, g := range goods {
		n := vat.GoodsNet{Net: g.TotalExclTax()}
		if g.VATCodeID != nil {
			n.CodeID = *g.VATCodeID
		}
		nets = append(nets, n)
	}
	var out []PricedShare
	for _, share := range vat.FollowGoods(nets, amount) {
		var code *string
		if share.CodeID != "" {
			id := share.CodeID
			code = &id
		}
		// Charging nothing known: the goods' code, else the default.
		code = o.Pick(vat.SoldLine{ProductCodeID: code})
		rate, _ := o.Rate(code)
		out = append(out, PricedShare{VATCodeID: code, Amounts: omsDomain.PriceCharge(share.Amount, int64(rate), inclusive)})
	}
	return out
}

// PricedShare is a part of a charge at one VAT code.
type PricedShare struct {
	VATCodeID *string
	Amounts   omsDomain.LineAmounts
}

// Done records a posting problem for the order when a line got no code.
// A shop without any sales code keeps no VAT codes: nothing to report.
func (o *OrderCodes) Done(ctx context.Context, orderID string) error {
	if o.missing == 0 {
		return nil
	}
	code, _, _ := errs.CodeOf(vat.ErrNoCodeForSalesLine)
	if err := o.problems.Record(ctx, orderID, code); err != nil {
		return fmt.Errorf("salesLineCodes: %w", err)
	}
	return nil
}

// OrderLines reads and patches an order's lines
// (oms.SalesOrderLineItemRepository).
type OrderLines interface {
	ListAllBySalesOrder(ctx context.Context, salesOrderID string) ([]omsDomain.SalesOrderLineItem, error)
	Update(ctx context.Context, id string, fields map[string]any) error
}

// FillOrderVATCodes is trying an order's VAT code problem again: its lines
// (goods and charges) without a code get one from the rate they charged (or, charging
// nothing, the default) -- after the shop added the code it lacked. The
// channel's tax class and the product's code are not at hand any more.
type FillOrderVATCodes struct {
	codes   vat.Repository
	lines   OrderLines
	origins OrderOrigins
}

// OrderOrigins says where an order came from
// (integrations.SalesOrderOriginRepository).
type OrderOrigins interface {
	FindBySalesOrderID(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error)
}

func NewFillOrderVATCodes(codes vat.Repository, lines OrderLines, origins OrderOrigins) *FillOrderVATCodes {
	return &FillOrderVATCodes{codes: codes, lines: lines, origins: origins}
}

// FillMissing codes what it can, in the caller's transaction, and returns
// how many lines still have no code.
func (f *FillOrderVATCodes) FillMissing(ctx context.Context, orderID string) (int, error) {
	codes, err := f.codes.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("fillOrderVATCodes: %w", err)
	}
	lines, err := f.lines.ListAllBySalesOrder(ctx, orderID)
	if err != nil {
		return 0, fmt.Errorf("fillOrderVATCodes: %w", err)
	}
	known := true
	origin, err := f.origins.FindBySalesOrderID(ctx, orderID)
	switch {
	case err == nil:
		known = origin.Origin.SaysTaxCharged()
	case !errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound):
		return 0, fmt.Errorf("fillOrderVATCodes: %w", err)
	}
	sc := vat.NewSalesCodes(codes)
	left := 0
	for _, li := range lines {
		if li.VATCodeID != nil {
			continue
		}
		id, ok := sc.For(vat.SoldLine{Net: li.TotalExclTax(), Tax: li.TotalTaxMinorUnits, Quantity: li.Quantity, TaxKnown: known})
		if !ok {
			left++
			continue
		}
		if err := f.lines.Update(ctx, li.ID, map[string]any{"vat_code_id": id}); err != nil {
			return 0, fmt.Errorf("fillOrderVATCodes: %w", err)
		}
	}
	return left, nil
}
