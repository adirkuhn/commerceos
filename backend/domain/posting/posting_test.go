package posting_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
)

var (
	acc = posting.Accounts{Debtors: "deb", Creditors: "cred", VATPayable: "vat-out", InputVAT: "vat-in",
		Sales: "sales", Suspense: "susp"}
	day = time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
)

func ptr(s string) *string { return &s }

type got struct {
	account string
	amount  int64
	vat     string
	party   string
}

func flat(p *posting.Plan) []got {
	var out []got
	for _, l := range p.Lines {
		g := got{account: l.AccountID, amount: l.AmountMinor}
		if l.VATCodeID != nil {
			g.vat = *l.VATCodeID
		}
		if l.CustomerID != nil {
			g.party = "c:" + *l.CustomerID
		}
		if l.SupplierID != nil {
			g.party = "s:" + *l.SupplierID
		}
		out = append(out, g)
	}
	return out
}

func sum(p *posting.Plan) int64 {
	var s int64
	for _, l := range p.Lines {
		s += l.AmountMinor
	}
	return s
}

func TestAccountsFrom(t *testing.T) {
	chart, err := ledger.Plan("", nil, "en")
	require.NoError(t, err)
	for i := range chart {
		chart[i].ID = "id-" + string(chart[i].Role)
	}
	a, err := posting.AccountsFrom(chart)
	require.NoError(t, err)
	assert.Equal(t, "id-debtors", a.Debtors)

	var noDebtors []ledger.Account
	for _, a := range chart {
		if a.Role != ledger.RoleDebtors {
			noDebtors = append(noDebtors, a)
		}
	}
	_, err = posting.AccountsFrom(noDebtors)
	assert.ErrorIs(t, err, posting.ErrRoleMissing)
}

func TestForInvoice_netPerCategoryAndVATPerCode(t *testing.T) {
	p, err := posting.ForInvoice(posting.Invoice{
		Number: "2026-0001", IssueDate: day.Add(13 * time.Hour), Currency: "eur", CustomerID: ptr("cust"),
		Lines: []posting.DocLine{
			{Amount: 10000, RateBasisPoints: 2100, VATCodeID: ptr("high")},
			{Amount: 5000, RateBasisPoints: 2100, VATCodeID: ptr("high"), LedgerAccountID: ptr("services")},
			{Amount: 2000, RateBasisPoints: 900, VATCodeID: ptr("low")},
			{Amount: 0, RateBasisPoints: 0, VATCodeID: ptr("zero")},
		},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, day, p.Date)
	assert.Equal(t, "2026-0001", p.Description)
	assert.Equal(t, []got{
		{"deb", 17000 + 3150 + 180, "", "c:cust"},
		{"sales", -10000, "high", ""},
		{"services", -5000, "high", ""},
		{"sales", -2000, "low", ""},
		{"vat-out", -3150, "high", ""},
		{"vat-out", -180, "low", ""},
	}, flat(p))
	for i, l := range p.Lines {
		assert.Equal(t, i, l.Position)
	}
}

func TestForInvoice_linesWithoutCategoryBookOnTheirVATCodesRevenueAccount(t *testing.T) {
	mapped := acc
	mapped.Revenue = map[string]string{"high": "omzet-1a", "low": "omzet-1b", "zero": "omzet-1e"}
	p, err := posting.ForInvoice(posting.Invoice{
		Number: "2026-0002", IssueDate: day, Currency: "EUR",
		Lines: []posting.DocLine{
			{Amount: 2000, RateBasisPoints: 900, VATCodeID: ptr("low")},
			{Amount: 10000, RateBasisPoints: 2100, VATCodeID: ptr("high")},
			{Amount: 500, RateBasisPoints: 0, VATCodeID: ptr("zero")},
			{Amount: 5000, RateBasisPoints: 2100, VATCodeID: ptr("high"), LedgerAccountID: ptr("services")},
			{Amount: 300, RateBasisPoints: 0, VATCodeID: ptr("exempt")},
			{Amount: 100, RateBasisPoints: 0},
		},
	}, "EUR", mapped)
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"deb", 17900 + 180 + 3150, "", ""},
		{"omzet-1b", -2000, "low", ""},
		{"omzet-1a", -10000, "high", ""},
		{"omzet-1e", -500, "zero", ""},
		{"services", -5000, "high", ""},
		{"sales", -300, "exempt", ""},
		{"sales", -100, "", ""},
		{"vat-out", -180, "low", ""},
		{"vat-out", -3150, "high", ""},
	}, flat(p), "the category wins; a code without a revenue account, or no code, books on sales")
}

func TestForInvoice_pricesIncludingVATAddUpLikeTheInvoice(t *testing.T) {
	// 3 x 9.99 and 1 x 0.01, VAT included at 21%: the invoice rounds VAT
	// once on 30.98, 5.38; the parts share it and still add up.
	p, err := posting.ForInvoice(posting.Invoice{
		Number: "2026-0002", IssueDate: day, Currency: "EUR", PricesIncludeTax: true,
		Lines: []posting.DocLine{
			{Amount: 2997, RateBasisPoints: 2100, VATCodeID: ptr("high")},
			{Amount: 1, RateBasisPoints: 2100, VATCodeID: ptr("high"), LedgerAccountID: ptr("other")},
		},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, int64(0), sum(p))
	lines := flat(p)
	assert.Equal(t, got{"deb", 2998, "", ""}, lines[0])
	assert.Equal(t, int64(-520), lines[3].amount, "VAT of 29.98 incl. 21% is 5.20")
	assert.Equal(t, int64(-2998+520), lines[1].amount+lines[2].amount)
}

func TestForInvoice_creditNoteTurnsEveryLine(t *testing.T) {
	p, err := posting.ForInvoice(posting.Invoice{
		Number: "2026-0003", IssueDate: day, Currency: "EUR",
		Lines: []posting.DocLine{{Amount: -10000, RateBasisPoints: 2100, VATCodeID: ptr("high")}},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"deb", -12100, "", ""}, {"sales", 10000, "high", ""}, {"vat-out", 2100, "high", ""}}, flat(p))
}

func TestForInvoice_nothingToPostAndForeignCurrency(t *testing.T) {
	p, err := posting.ForInvoice(posting.Invoice{Number: "0", IssueDate: day, Currency: "EUR",
		Lines: []posting.DocLine{{Amount: 0, RateBasisPoints: 2100}}}, "EUR", acc)
	require.NoError(t, err)
	assert.Nil(t, p)

	_, err = posting.ForInvoice(posting.Invoice{Currency: "USD"}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrExchangeRateMissing)
}

func TestForDocument_costsInputVATAndCreditors(t *testing.T) {
	p, err := posting.ForDocument(posting.Document{
		Reference: "F-77", Date: day, Currency: "EUR", SupplierID: ptr("sup"),
		Lines: []posting.DocLine{
			{Amount: 4000, RateBasisPoints: 2100, VATCodeID: ptr("in-high"), LedgerAccountID: ptr("rent")},
			{Amount: 1000, RateBasisPoints: 900, VATCodeID: ptr("in-low")},
		},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"rent", 4000, "in-high", ""},
		{"susp", 1000, "in-low", ""},
		{"vat-in", 840, "in-high", ""},
		{"vat-in", 90, "in-low", ""},
		{"cred", -5930, "", "s:sup"},
	}, flat(p))
}

func TestForDocument_selfAssessedVATIsOwedAndReclaimed(t *testing.T) {
	p, err := posting.ForDocument(posting.Document{
		Reference: "F-78", Date: day, Currency: "EUR", SupplierID: ptr("sup"), PricesIncludeTax: true,
		Lines: []posting.DocLine{
			{Amount: 10000, RateBasisPoints: 2100, VATCodeID: ptr("in-eu"), LedgerAccountID: ptr("rent"), SelfAssessed: true},
			{Amount: 1210, RateBasisPoints: 2100, VATCodeID: ptr("in-high"), LedgerAccountID: ptr("rent")},
		},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"rent", 1000, "in-high", ""},
		{"vat-in", 210, "in-high", ""},
		{"rent", 10000, "in-eu", ""},
		{"vat-in", 2100, "in-eu", ""},
		{"vat-out", -2100, "in-eu", ""},
		{"cred", -11210, "", "s:sup"},
	}, flat(p), "the supplier charged no VAT on the self-assessed line: it is owed and reclaimed at once")
}

func TestForPayments_typedInGoThroughSuspense(t *testing.T) {
	in, err := posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 12100, Currency: "EUR", Number: "2026-0001", PartyID: ptr("cust")}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"susp", 12100, "", ""}, {"deb", -12100, "", "c:cust"}}, flat(in))

	out, err := posting.ForIncomingPayment(posting.Payment{PaidOn: day, Amount: 5930, Currency: "EUR", Number: "F-77", PartyID: ptr("sup")}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"cred", 5930, "", "s:sup"}, {"susp", -5930, "", ""}}, flat(out))
}

func TestForPayments_paidElsewherePostOnTheirAccount(t *testing.T) {
	out, err := posting.ForIncomingPayment(posting.Payment{PaidOn: day, Amount: 5930, Currency: "EUR", Number: "F-77", PartyID: ptr("sup"),
		Account: "lease"}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"cred", 5930, "", "s:sup"}, {"lease", -5930, "", ""}}, flat(out), "paid from the lease: no bank transaction to wait for")

	in, err := posting.ForInvoicePayment(posting.Payment{PaidOn: day, Amount: 3, Currency: "EUR", Number: "2026-0001", PartyID: ptr("cust"),
		Account: "rounding"}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"rounding", 3, "", ""}, {"deb", -3, "", "c:cust"}}, flat(in), "a difference written off")
}

func TestForTransaction_matchesAndTheRestOnSuspense(t *testing.T) {
	p, err := posting.ForTransaction(posting.Transaction{
		BookingDate: day, Amount: 20000, Description: "payout", Currency: "EUR", LedgerAccountID: ptr("bank"),
		Links: []posting.Link{
			{Kind: posting.LinkInvoice, Amount: 12100, PartyID: ptr("cust")},
			{Kind: posting.LinkCategory, Amount: 3000, LedgerAccountID: "interest"},
			{Kind: posting.LinkTransfer, Amount: 4000, LedgerAccountID: "till"},
		},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"bank", 20000, "", ""},
		{"deb", -12100, "", "c:cust"},
		{"interest", -3000, "", ""},
		{"till", -4000, "", ""},
		{"susp", -900, "", ""},
	}, flat(p))

	out, err := posting.ForTransaction(posting.Transaction{
		BookingDate: day, Amount: -5930, Currency: "EUR", LedgerAccountID: ptr("bank"),
		Links: []posting.Link{{Kind: posting.LinkIncoming, Amount: -5930, PartyID: ptr("sup")}},
	}, "EUR", acc)
	require.NoError(t, err)
	assert.Equal(t, []got{{"bank", -5930, "", ""}, {"cred", 5930, "", "s:sup"}}, flat(out), "fully matched: nothing on suspense")
}

func TestForTransaction_rejects(t *testing.T) {
	_, err := posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: 1, Currency: "EUR"}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrAccountWithoutLedger)
	_, err = posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: 1, Currency: "EUR", LedgerAccountID: ptr("b"),
		Links: []posting.Link{{Kind: posting.LinkTransfer, Amount: 1}}}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrAccountWithoutLedger, "the other account has no ledger account either")
	_, err = posting.ForTransaction(posting.Transaction{BookingDate: day, Amount: 1, Currency: "GBP", LedgerAccountID: ptr("b")}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrExchangeRateMissing)
}

func entry(id string, version int, date time.Time, lines []journal.Line) *journal.Entry {
	return &journal.Entry{ID: id, Kind: journal.KindAuto, Date: date, Description: "X",
		Source: &journal.Source{Type: "sales_invoice", ID: "s", Version: version}, Lines: lines}
}

func TestDecide(t *testing.T) {
	lines := []journal.Line{{Position: 0, AccountID: "a", AmountMinor: 5}, {Position: 1, AccountID: "b", AmountMinor: -5}}
	plan := &posting.Plan{Date: day, Description: "X", Lines: lines}

	open := periods.Lock{}
	assert.Equal(t, posting.Action{Post: true, Version: 1, PostOn: day}, posting.Decide(nil, plan, open), "never posted")
	assert.True(t, posting.Decide(nil, nil, open).None())
	assert.True(t, posting.Decide(entry("e1", 1, day, lines), plan, open).None(), "posted as planned: nothing to do")

	changed := &posting.Plan{Date: day, Description: "X", Lines: []journal.Line{{AccountID: "a", AmountMinor: 6}, {AccountID: "b", AmountMinor: -6}}}
	assert.Equal(t, posting.Action{Reverse: "e1", ReverseOn: day, Post: true, Version: 2, PostOn: day}, posting.Decide(entry("e1", 1, day, lines), changed, open))

	assert.Equal(t, posting.Action{Reverse: "e1", ReverseOn: day}, posting.Decide(entry("e1", 1, day, lines), nil, open), "gone: reverse only")

	reversed := entry("e2", 2, day, lines)
	reversed.ReversedByID = "r2"
	assert.Equal(t, posting.Action{Post: true, Version: 3, PostOn: day}, posting.Decide(reversed, plan, open), "posted again after a reversal")
	assert.True(t, posting.Decide(reversed, nil, open).None())
}

func TestDecide_lockedPeriod(t *testing.T) {
	lines := []journal.Line{{Position: 0, AccountID: "a", AmountMinor: 5}, {Position: 1, AccountID: "b", AmountMinor: -5}}
	plan := &posting.Plan{Date: day, Description: "X", Lines: lines}
	lock := periods.Lock{VATTo: &day}
	firstOpen := day.AddDate(0, 0, 1)

	assert.True(t, posting.Decide(entry("e1", 1, day, lines), plan, lock).None(), "posted before the lock: stays")
	assert.Equal(t, posting.Action{Post: true, Version: 1, PostOn: firstOpen}, posting.Decide(nil, plan, lock), "first posting of a locked date")

	changed := &posting.Plan{Date: day, Description: "X", Lines: []journal.Line{{AccountID: "a", AmountMinor: 6}, {AccountID: "b", AmountMinor: -6}}}
	assert.Equal(t, posting.Action{Reverse: "e1", ReverseOn: firstOpen, Post: true, Version: 2, PostOn: firstOpen},
		posting.Decide(entry("e1", 1, day, lines), changed, lock), "corrected in the first open period")
	assert.True(t, posting.Decide(entry("e2", 2, firstOpen, changed.Lines), changed, lock).None(), "the moved correction counts as posted")
	assert.Equal(t, posting.Action{Reverse: "e1", ReverseOn: firstOpen}, posting.Decide(entry("e1", 1, day, lines), nil, lock))
}
