package mbimport_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestID_reads_strings_and_numbers_without_rounding(t *testing.T) {
	var v struct {
		A mbimport.ID  `json:"a"`
		B mbimport.ID  `json:"b"`
		C *mbimport.ID `json:"c"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"a": 123456789012345678, "b": "42", "c": null}`), &v))
	assert.Equal(t, mbimport.ID("123456789012345678"), v.A)
	assert.Equal(t, mbimport.ID("42"), v.B)
	assert.Equal(t, mbimport.ID(""), mbimport.Ref(v.C))
}

func TestMinor_rounds_half_away_from_zero(t *testing.T) {
	for in, want := range map[mbimport.Decimal]int64{"12.5": 1250, "-3": -300, "0.005": 1, "-0.005": -1, "1.234567": 123, "": 0, "1,5": 150} {
		got, err := mbimport.Minor(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := mbimport.Minor("ten")
	assert.ErrorIs(t, err, mbimport.ErrNotAnAmount)
}

func TestE4_keeps_four_decimals(t *testing.T) {
	for in, want := range map[mbimport.Decimal]int64{"1.879": 18790, "12.5": 125000, "-0.1234": -1234, "0.00005": 1, "1,879": 18790, "": 0} {
		got, err := mbimport.E4(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := mbimport.E4("ten")
	assert.ErrorIs(t, err, mbimport.ErrNotAnAmount)
}

func TestRateMicros(t *testing.T) {
	r, ok := mbimport.RateMicros("121.0", "111.32")
	assert.True(t, ok)
	assert.Equal(t, int64(1_086_957), r, "121 USD for 111.32 EUR")
	r, ok = mbimport.RateMicros("-50", "-40")
	assert.True(t, ok, "a credit note")
	assert.Equal(t, int64(1_250_000), r)
	for _, c := range [][2]mbimport.Decimal{{"", "10"}, {"10", ""}, {"0", "0"}, {"ten", "10"}} {
		_, ok := mbimport.RateMicros(c[0], c[1])
		assert.False(t, ok, c)
	}
}

func TestDecimal_IsZero(t *testing.T) {
	for in, want := range map[mbimport.Decimal]bool{"0": true, "0.0": true, "": true, "0.004": true, "-0.0": true, "0.01": false, "-5": false, "ten": false} {
		assert.Equal(t, want, in.IsZero(), in)
	}
}

func TestMilli_and_BasisPoints(t *testing.T) {
	q, err := mbimport.Milli("2.5")
	require.NoError(t, err)
	assert.Equal(t, int64(2500), q)
	q, _ = mbimport.Milli("")
	assert.Equal(t, int64(1000), q, "no quantity is one")
	bp, err := mbimport.BasisPoints("21.0")
	require.NoError(t, err)
	assert.Equal(t, 2100, bp)
}

func TestDate(t *testing.T) {
	d, err := mbimport.Date("2026-03-01")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), d)
	_, err = mbimport.Date("1 March")
	assert.ErrorIs(t, err, mbimport.ErrNotADate)
}

func TestLedgerType(t *testing.T) {
	got, ok := mbimport.LedgerType("direct_costs")
	assert.True(t, ok)
	assert.Equal(t, ledger.CostOfSales, got)
	_, ok = mbimport.LedgerType("bank_account")
	assert.False(t, ok)
}

func code(s string) *string { return &s }

func TestMatchAccount_by_RGS_code_then_number_then_name(t *testing.T) {
	chart := []ledger.Account{
		{ID: "a1", Code: "8000", Name: "Omzet", Taxonomy: "WOmzNopOlh"},
		{ID: "a2", Code: "4500", Name: "Kantoorkosten"},
		{ID: "a3", Code: "4600", Name: "Reiskosten"},
	}
	tax := func(c string) *struct {
		Code string `json:"code"`
	} {
		return &struct {
			Code string `json:"code"`
		}{c}
	}
	id, ok := mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Sales", Taxonomy: tax("WOmzNopOlh")})
	assert.True(t, ok)
	assert.Equal(t, "a1", id)
	id, _ = mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Office", AccountID: code("4500")})
	assert.Equal(t, "a2", id)
	id, _ = mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: " reiskosten "})
	assert.Equal(t, "a3", id)
	_, ok = mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Something else"})
	assert.False(t, ok)
}

func TestMatchAccount_number_then_RGS_never_another_meaning(t *testing.T) {
	tax := func(c string) *struct {
		Code string `json:"code"`
	} {
		return &struct {
			Code string `json:"code"`
		}{c}
	}
	chart := []ledger.Account{
		{ID: "car", Code: "4000", Name: "Autokosten", Type: ledger.Expenses, Taxonomy: "WBedAutBra"},
		{ID: "staff", Code: "4100", Name: "Lonen", Type: ledger.Expenses, Taxonomy: "WPerLesLoo"},
		{ID: "sales", Code: "8000", Name: "Omzet", Type: ledger.Revenue},
		{ID: "sales-rgs", Code: "8100", Name: "Omzet hoog", Type: ledger.Revenue, Taxonomy: "WOmzNopOlh"},
	}
	// Number 4000 here is car costs; the import's 4000 is wages (its RGS
	// says so): matched by RGS, not by number.
	id, ok := mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Salarissen", AccountType: "expenses", AccountID: code("4000"), Taxonomy: tax("WPerLesLoo")})
	assert.True(t, ok)
	assert.Equal(t, "staff", id)
	// The same number, the chart's account without an RGS code: the number.
	id, _ = mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Sales", AccountType: "revenue", AccountID: code("8000"), Taxonomy: tax("WOmzNopOlh")})
	assert.Equal(t, "sales", id)
	// A name of another type is another account.
	_, ok = mbimport.MatchAccount(chart, mbimport.LedgerAccount{Name: "Omzet", AccountType: "expenses"})
	assert.False(t, ok)
}

func TestNewAccount_takes_its_number_when_free(t *testing.T) {
	chart := []ledger.Account{{Code: "4500"}, {Code: "8000"}}
	got := mbimport.NewAccount(chart, mbimport.LedgerAccount{Name: "Marketing", AccountID: code("4700")}, ledger.Expenses)
	assert.Equal(t, ledger.Account{Code: "4700", Name: "Marketing", Type: ledger.Expenses, Position: 2}, got)
	got = mbimport.NewAccount(chart, mbimport.LedgerAccount{Name: "Rent", AccountID: code("4500")}, ledger.Expenses)
	assert.Equal(t, "8001", got.Code, "taken: the next after the highest")
}

func TestMatchVATCode(t *testing.T) {
	codes := []vat.Code{
		{ID: "high", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, Position: 1},
		{ID: "zero-eu", Kind: vat.Sales, RateBasisPoints: 0, Active: true, Position: 5},
		{ID: "zero-export", Kind: vat.Sales, RateBasisPoints: 0, Active: true, Position: 4},
		{ID: "in-high", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true, Position: 1},
		{ID: "oss-be", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, Country: "BE"},
	}
	id, amb, ok := mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "21.0", TaxRateType: "sales_invoice"}, "NL")
	assert.Equal(t, []any{"high", false, true}, []any{id, amb, ok})
	id, _, _ = mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "21", TaxRateType: "purchase_invoice"}, "NL")
	assert.Equal(t, "in-high", id)
	nl := "NL"
	id, _, _ = mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "21", TaxRateType: "sales_invoice", Country: &nl}, "NL")
	assert.Equal(t, "high", id, "the shop's own country is no OSS rate")
	be := "be"
	id, _, _ = mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "21", TaxRateType: "sales_invoice", Country: &be}, "NL")
	assert.Equal(t, "oss-be", id)
	id, amb, _ = mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "0", TaxRateType: "sales_invoice"}, "NL")
	assert.Equal(t, "zero-export", id, "the first by position")
	assert.True(t, amb)
	_, _, ok = mbimport.MatchVATCode(codes, mbimport.TaxRate{Percentage: "6", TaxRateType: "sales_invoice"}, "NL")
	assert.False(t, ok)
}

func TestPartyOf_and_Match(t *testing.T) {
	company, vatNo, inv := "Example Shop B.V.", "nl123456782b01", "billing@example.com, other@example.com"
	p := mbimport.PartyOf(mbimport.Contact{CompanyName: &company, TaxNumber: &vatNo, SendInvoicesToEmail: &inv})
	assert.Equal(t, "Example Shop B.V.", p.Name())
	assert.Equal(t, "billing@example.com", p.Email)
	assert.True(t, p.IsCompany())

	known := []mbimport.Known{
		{ID: "c1", Email: "billing@example.com"},
		{ID: "c2", VATNumber: "NL 1234.56782 B01"},
	}
	m, ok := p.Match(known)
	assert.True(t, ok)
	assert.Equal(t, "c2", m.ID, "the VAT number before the email")

	first, last := "Jan", "Voorbeeld"
	person := mbimport.PartyOf(mbimport.Contact{Firstname: &first, Lastname: &last})
	assert.Equal(t, "Jan Voorbeeld", person.Name())
	_, ok = person.Match(known)
	assert.False(t, ok, "nothing to compare by")
}

func TestJob_runs_its_steps_and_forgets_the_token_when_done(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	j := mbimport.NewJob("t1", mbimport.Administration{ID: "123", Name: "Example Shop B.V."}, []byte("sealed"), now)
	assert.Equal(t, mbimport.Queued, j.State)
	assert.Len(t, j.Progress, len(mbimport.Steps))
	assert.Equal(t, mbimport.StepLedgerAccounts, j.Current().Kind)

	j.Start(now)
	for range mbimport.Steps {
		j.Next(now)
	}
	assert.Equal(t, mbimport.Done, j.State)
	assert.Nil(t, j.SealedToken)
	assert.Nil(t, j.Current())
	assert.ErrorIs(t, j.Cancel(now), mbimport.ErrNotCancellable)
}

func TestJob_backs_off_then_stops_and_can_be_resumed(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	j := mbimport.NewJob("t1", mbimport.Administration{ID: "123"}, []byte("sealed"), now)
	j.Start(now)
	j.Fail("down", now)
	assert.Equal(t, mbimport.Queued, j.State)
	assert.Equal(t, now.Add(time.Minute), j.NextRunAt)
	j.Fail("down", now)
	assert.Equal(t, now.Add(2*time.Minute), j.NextRunAt)
	for j.State.Active() {
		j.Fail("down", now)
	}
	assert.Equal(t, mbimport.Failed, j.State)
	assert.Nil(t, j.SealedToken)
	assert.Equal(t, 30*time.Minute, mbimport.Backoff(20))

	require.NoError(t, j.Resume([]byte("again"), now))
	assert.Equal(t, mbimport.Queued, j.State)
	assert.Equal(t, 0, j.Failures)
	assert.ErrorIs(t, j.Resume([]byte("x"), now), mbimport.ErrNotResumable)
}

func TestJob_cancel_forgets_the_token(t *testing.T) {
	now := time.Now()
	j := mbimport.NewJob("t1", mbimport.Administration{ID: "1"}, []byte("sealed"), now)
	require.NoError(t, j.Cancel(now))
	assert.Equal(t, mbimport.Cancelled, j.State)
	assert.Nil(t, j.SealedToken)
	assert.NotNil(t, j.FinishedAt)
}

func TestJob_keeps_the_steps_it_started_with(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	// A job saved before a step was added: fewer steps than Steps.
	j := &mbimport.Job{State: mbimport.Running, Progress: []mbimport.StepProgress{{Kind: mbimport.StepLedgerAccounts}, {Kind: mbimport.StepOriginals}}}
	j.Next(now)
	assert.Equal(t, mbimport.StepOriginals, j.Current().Kind)
	j.Next(now)
	assert.Equal(t, mbimport.Done, j.State, "done after its own last step")
	assert.Nil(t, j.Current())
}

func TestExternalSalesInvoice_reads_Moneybirds_record(t *testing.T) {
	var e mbimport.ExternalSalesInvoice
	require.NoError(t, json.Unmarshal([]byte(`{"id": 7, "contact_id": "30", "reference": "POS-1", "date": "2026-07-01", "state": "paid",
		"currency": "EUR", "prices_are_incl_tax": true, "total_price_incl_tax": "10.9", "total_price_incl_tax_base": "10.9",
		"details": [{"tax_rate_id": 23, "amount_decimal": "1", "price": "10.9"}], "payments": [{"id": 1, "payment_date": "2026-07-01", "price": "10.9"}],
		"attachments": []}`), &e))
	assert.Equal(t, mbimport.ID("7"), e.ID)
	assert.Equal(t, "POS-1", mbimport.Text(e.Reference))
	assert.True(t, e.Booked())
	assert.Len(t, e.Details, 1)
	assert.False(t, mbimport.ExternalSalesInvoice{State: "new"}.Booked(), "not finished in Moneybird")
}
