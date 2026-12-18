package tax_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func dutchCodes() *stubVATCodes {
	return &stubVATCodes{codes: []vat.Code{
		{ID: "high", Key: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
		{ID: "low", Key: "sales_low", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true},
		{ID: "zero", Key: "sales_zero", Kind: vat.Sales, RateBasisPoints: 0, Boxes: []string{"1e"}, Active: true},
	}}
}

type countingCodes struct {
	*stubVATCodes
	calls int
}

func (c *countingCodes) List(ctx context.Context) ([]vat.Code, error) {
	c.calls++
	return c.stubVATCodes.List(ctx)
}

type stubOrderProblems struct {
	recorded []string
	codes    []string
	err      error
}

func (s *stubOrderProblems) Record(_ context.Context, orderID, code string) error {
	s.recorded = append(s.recorded, orderID)
	s.codes = append(s.codes, code)
	return s.err
}

func wooLinks() *stubExternalTaxClassLinkRepo {
	return &stubExternalTaxClassLinkRepo{list: []taxDomain.ExternalTaxClassLink{
		{Provider: "woocommerce", ExternalSlug: "standard", VATCodeID: "low"},
		{Provider: "woocommerce", ExternalSlug: "imposto-geral", VATCodeID: "high"},
		{Provider: "woocommerce", ExternalSlug: "zero", VATCodeID: "zero"},
		{Provider: "other", ExternalSlug: "x", VATCodeID: "high"},
	}}
}

func TestSalesLineCodes_classLinksOfTheProviderOnly(t *testing.T) {
	s := apptax.NewSalesLineCodes(dutchCodes(), wooLinks(), &stubOrderProblems{})
	o, err := s.ForOrder(context.Background(), "woocommerce")
	require.NoError(t, err)

	require.NotNil(t, o.Class("imposto-geral"))
	assert.Equal(t, "high", *o.Class("imposto-geral"))
	assert.Nil(t, o.Class("x"), "another provider's link")
	assert.Nil(t, o.Class("unknown"))
	require.NotNil(t, o.Class("", "standard"), "the first slug that is linked")
	assert.Equal(t, "low", *o.Class("", "standard"))
}

func TestSalesLineCodes_noProviderReadsNoLinks(t *testing.T) {
	links := &stubExternalTaxClassLinkRepo{listErr: errors.New("must not be read")}
	s := apptax.NewSalesLineCodes(dutchCodes(), links, &stubOrderProblems{})
	_, err := s.ForOrder(context.Background(), "")
	require.NoError(t, err)
}

func TestSalesLineCodes_aLineWithoutACodeRecordsAProblem(t *testing.T) {
	problems := &stubOrderProblems{}
	s := apptax.NewSalesLineCodes(dutchCodes(), wooLinks(), problems)
	o, err := s.ForOrder(context.Background(), "")
	require.NoError(t, err)

	got := o.Pick(vat.SoldLine{Net: 1000, Tax: 90, Quantity: 1, TaxKnown: true})
	require.NotNil(t, got)
	assert.Equal(t, "low", *got)
	assert.Nil(t, o.Pick(vat.SoldLine{Net: 10000, Tax: 1900, Quantity: 1, TaxKnown: true}), "19%: no code")
	require.NoError(t, o.Done(context.Background(), "order-1"))

	assert.Equal(t, []string{"order-1"}, problems.recorded)
	assert.Equal(t, []string{"VAT_CODE_NONE_FOR_SALES_LINE"}, problems.codes)
}

func TestSalesLineCodes_everyLineCoded_recordsNothing(t *testing.T) {
	problems := &stubOrderProblems{}
	o, err := apptax.NewSalesLineCodes(dutchCodes(), wooLinks(), problems).ForOrder(context.Background(), "")
	require.NoError(t, err)
	o.Pick(vat.SoldLine{Net: 1000, Tax: 210, Quantity: 1, TaxKnown: true})
	require.NoError(t, o.Done(context.Background(), "order-1"))
	assert.Empty(t, problems.recorded)
}

func TestSalesLineCodes_aShopWithoutVATCodes_recordsNothing(t *testing.T) {
	problems := &stubOrderProblems{}
	o, err := apptax.NewSalesLineCodes(&stubVATCodes{}, wooLinks(), problems).ForOrder(context.Background(), "")
	require.NoError(t, err)
	assert.Nil(t, o.Pick(vat.SoldLine{Net: 1000, Tax: 210, Quantity: 1, TaxKnown: true}))
	require.NoError(t, o.Done(context.Background(), "order-1"))
	assert.Empty(t, problems.recorded, "a shop that keeps no VAT codes has nothing to fix")
}

func TestSalesLineCodes_readErrorsPropagate(t *testing.T) {
	_, err := apptax.NewSalesLineCodes(&stubVATCodes{err: errors.New("db down")}, wooLinks(), &stubOrderProblems{}).
		ForOrder(context.Background(), "")
	require.Error(t, err)
	_, err = apptax.NewSalesLineCodes(dutchCodes(), &stubExternalTaxClassLinkRepo{listErr: errors.New("db down")}, &stubOrderProblems{}).
		ForOrder(context.Background(), "woocommerce")
	require.Error(t, err)
}

// One read of the codes for a whole order, however many lines it has: the
// work is counted (reads of the codes), not timed, so a busy machine
// cannot fail it (#180).
func TestSalesLineCodes_bulkOrderReadsTheCodesOnce(t *testing.T) {
	codes := &countingCodes{stubVATCodes: dutchCodes()}
	o, err := apptax.NewSalesLineCodes(codes, wooLinks(), &stubOrderProblems{}).ForOrder(context.Background(), "woocommerce")
	require.NoError(t, err)
	picked := 0
	for i := 0; i < 100000; i++ {
		if o.Pick(vat.SoldLine{Net: int64(100 + i), Tax: int64(100+i) * 9 / 100, Quantity: 1, TaxKnown: true, ClassCodeID: o.Class("standard")}) != nil {
			picked++
		}
	}
	assert.Equal(t, 100000, picked, "every line gets a code")
	assert.Equal(t, 1, codes.calls, "100k lines, one read of the codes")
}

// ── FillMissing: what trying an order's problem again does ──────────────────

type stubOrderLines struct {
	lines   []omsDomain.SalesOrderLineItem
	updates map[string]map[string]any
	listErr error
}

func (s *stubOrderLines) ListAllBySalesOrder(context.Context, string) ([]omsDomain.SalesOrderLineItem, error) {
	return s.lines, s.listErr
}

func (s *stubOrderLines) Update(_ context.Context, id string, fields map[string]any) error {
	if s.updates == nil {
		s.updates = map[string]map[string]any{}
	}
	s.updates[id] = fields
	return nil
}

func TestFillOrderVATCodes_givesUncodedLinesACodeAndCountsWhatIsLeft(t *testing.T) {
	coded := "high"
	lines := &stubOrderLines{lines: []omsDomain.SalesOrderLineItem{
		{ID: "a", Quantity: 1, TotalMinorUnits: 1090, TotalTaxMinorUnits: 90, TotalIncludesTax: true},
		{ID: "b", Quantity: 1, TotalMinorUnits: 1000, TotalTaxMinorUnits: 210, VATCodeID: &coded},
		{ID: "c", Quantity: 1, TotalMinorUnits: 10000, TotalTaxMinorUnits: 1900},
		{ID: "d", Quantity: 1},
	}}
	f := apptax.NewFillOrderVATCodes(dutchCodes(), lines, &stubOrigins{err: integrationsDomain.ErrSalesOrderOriginNotFound})

	left, err := f.FillMissing(context.Background(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, 1, left, "19% still has no code")
	assert.Equal(t, map[string]map[string]any{
		"a": {"vat_code_id": "low"},
		"d": {"vat_code_id": "low"},
	}, lines.updates, fmt.Sprintf("%v", lines.updates))
}

type stubOrigins struct {
	origin integrationsDomain.Origin
	err    error
}

func (s *stubOrigins) FindBySalesOrderID(_ context.Context, id string) (*integrationsDomain.SalesOrderOrigin, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &integrationsDomain.SalesOrderOrigin{SalesOrderID: id, Origin: s.origin}, nil
}

func TestFillOrderVATCodes_aBolLineWithoutTaxGetsTheDefaultNotZeroRated(t *testing.T) {
	lines := &stubOrderLines{lines: []omsDomain.SalesOrderLineItem{
		{ID: "a", Quantity: 1, TotalMinorUnits: 1090, TotalIncludesTax: true},
	}}
	left, err := apptax.NewFillOrderVATCodes(dutchCodes(), lines, &stubOrigins{origin: integrationsDomain.OriginBol}).
		FillMissing(context.Background(), "order-1")
	require.NoError(t, err)
	assert.Zero(t, left)
	assert.Equal(t, "low", lines.updates["a"]["vat_code_id"])
}

func TestOrderCodes_FollowGoods_splitsAChargeOverTheGoodsCodes(t *testing.T) {
	codes, err := apptax.NewSalesLineCodes(dutchCodes(), wooLinks(), &stubOrderProblems{}).ForOrder(context.Background(), "")
	require.NoError(t, err)
	low, high := "low", "high"
	goods := []omsDomain.SalesOrderLineItem{
		{TotalMinorUnits: 3270, TotalTaxMinorUnits: 270, TotalIncludesTax: true, VATCodeID: &low}, // 3000 net
		{TotalMinorUnits: 1000, TotalTaxMinorUnits: 210, VATCodeID: &high},                        // 1000 net
	}

	got := codes.FollowGoods(goods, 500, true)

	require.Len(t, got, 2)
	assert.Equal(t, "low", *got[0].VATCodeID)
	assert.Equal(t, omsDomain.LineAmounts{Subtotal: 375, SubtotalTax: 31, Total: 375, TotalTax: 31}, got[0].Amounts)
	assert.Equal(t, "high", *got[1].VATCodeID)
	assert.Equal(t, omsDomain.LineAmounts{Subtotal: 125, SubtotalTax: 22, Total: 125, TotalTax: 22}, got[1].Amounts)
}

func TestOrderCodes_FollowGoods_withoutGoodsCodesTakesTheDefault(t *testing.T) {
	codes, err := apptax.NewSalesLineCodes(dutchCodes(), wooLinks(), &stubOrderProblems{}).ForOrder(context.Background(), "")
	require.NoError(t, err)

	got := codes.FollowGoods([]omsDomain.SalesOrderLineItem{{TotalMinorUnits: 1000}}, 1000, false)

	require.Len(t, got, 1)
	assert.Equal(t, "low", *got[0].VATCodeID)
	assert.Equal(t, int64(90), got[0].Amounts.TotalTax, "9% on top")
}
