package mbimport_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// dutchTaxRates are the rates a Dutch shop's administration commonly has,
// named the way shops name them.
var dutchTaxRates = []string{
	`{"id": 201, "name": "21% btw", "percentage": "21.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 202, "name": "9% btw", "percentage": "9.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 203, "name": "0% btw", "percentage": "0.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 204, "name": "Btw verlegd", "percentage": "0.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 205, "name": "Intracommunautaire levering", "percentage": "0.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 206, "name": "Export buiten de EU", "percentage": "0.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 207, "name": "Geen btw", "percentage": "0.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 208, "name": "21% BTW België", "percentage": "21.0", "tax_rate_type": "sales_invoice", "country": "BE"}`,
	`{"id": 209, "name": "19% MwSt Deutschland", "percentage": "19.0", "tax_rate_type": "sales_invoice", "country": "DE"}`,
	`{"id": 211, "name": "21% btw", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 212, "name": "9% btw", "percentage": "9.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 213, "name": "Geen btw", "percentage": "0.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 214, "name": "21% btw verlegd", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 215, "name": "21% btw binnen de EU", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 216, "name": "21% btw buiten de EU", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}`,
	`{"id": 217, "name": "6% btw", "percentage": "6.0", "tax_rate_type": "sales_invoice"}`,
	`{"id": 218, "name": "6% btw", "percentage": "6.0", "tax_rate_type": "purchase_invoice"}`,
}

// salesRates are the sales rates the invoices use, in turn.
var salesRates = []int{201, 202, 203, 204, 205, 206, 207, 208, 209, 217}

// dutchShopAdministration is a Dutch shop's administration with
// placeholder data: contacts companies and people, one with nothing but
// a name, invoices sharing them, purchases from a few suppliers.
func dutchShopAdministration(contacts, invoices int, embedContacts bool) *reader {
	r := administration()
	r.lists["tax_rates"] = dutchTaxRates
	var cs, sales, purchases []string
	contact := func(i int) string {
		switch {
		case i == 0:
			return fmt.Sprintf(`{"id": %d, "firstname": "Jan", "lastname": "Voorbeeld %d"}`, 1000+i, i)
		case i%3 == 0:
			return fmt.Sprintf(`{"id": %d, "firstname": "Klant", "lastname": "Voorbeeld %d", "email": "klant%d@example.com"}`, 1000+i, i, i)
		}
		return fmt.Sprintf(`{"id": %d, "company_name": "Voorbeeld %d B.V.", "tax_number": "NL%09dB01", "email": "info%d@example.com", "phone": "+31 20 123 %04d"}`,
			1000+i, i, 100000000+i, i, i)
	}
	for i := 0; i < contacts; i++ {
		cs = append(cs, contact(i))
	}
	for i := 0; i < invoices; i++ {
		c := i % contacts
		embedded := ""
		if embedContacts {
			embedded = `, "contact": ` + contact(c)
		}
		sales = append(sales, fmt.Sprintf(`{"id": %d, "contact_id": %d%s, "invoice_id": "2026-%04d", "state": "paid", "invoice_date": "2026-02-01", "currency": "EUR",
			"details": [{"ledger_account_id": 1, "tax_rate_id": %d, "amount_decimal": "1.0", "description": "Carne Seca", "price": "10.0"}], "payments": []}`,
			5000+i, 1000+c, embedded, i+1, salesRates[i%len(salesRates)]))
	}
	for i := 0; i < 12; i++ {
		c := (i % 4) + 1 // a few suppliers, also customers
		purchases = append(purchases, fmt.Sprintf(`{"id": %d, "contact_id": %d, "reference": "IN-%d", "date": "2026-02-03", "state": "open", "currency": "EUR",
			"details": [{"ledger_account_id": 2, "tax_rate_id": %d, "amount_decimal": "1", "description": "Inkoop", "price": "50"}], "payments": [], "attachments": []}`,
			8000+i, 1000+c, i, 211+i%6))
	}
	r.records["sales_invoices"] = sales
	r.records["documents/purchase_invoices"] = purchases
	r.records["contacts"] = cs
	r.gets = map[string]string{}
	r.files = map[string]string{}
	for i := 0; i < invoices; i++ {
		r.files[fmt.Sprintf("sales_invoices/%d/download_pdf", 5000+i)] = "%PDF-1.4"
	}
	return r
}

// dutchShopTargets is a shop with the Dutch seed, OSS codes included.
func dutchShopTargets() *targets {
	t := shop()
	t.codes = dutchShop()
	return t
}

func dutchShop() []vat.Code {
	codes := vat.SeedFor("NL", "nl")
	for i := range codes {
		codes[i].ID = codes[i].Key
	}
	return codes
}

func runRealistic(t *testing.T, embed bool) *fixture {
	t.Helper()
	f := setUp(t)
	f.reader = dutchShopAdministration(50, 320, embed)
	f.shop = dutchShopTargets()
	f.svc = newService(t, f)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Equal(t, mbimport.Done, f.job().State, f.job().LastError)
	return f
}

func TestRealisticAdministration_VATRatesAreClear(t *testing.T) {
	f := runRealistic(t, false)

	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	var notes []string
	for _, p := range st.Problems {
		if p.Step == mbimport.StepTaxRates {
			notes = append(notes, p.Message)
		}
	}
	assert.ElementsMatch(t, []string{`created VAT code 6% "6% btw", sales`, `created VAT code 6% "6% btw", purchases`}, notes,
		"no rate is ambiguous; only the old 6% rates had to be added")
	require.Len(t, f.shop.added, 2)
	assert.Equal(t, []string{"1b"}, f.shop.added[0].Boxes)
	assert.Equal(t, []string{"5b"}, f.shop.added[1].Boxes)

	byRate := map[string]string{}
	for k, v := range f.store.links {
		if parts := strings.Split(k, "/"); parts[1] == "tax_rate" {
			byRate[parts[2]] = v
		}
	}
	assert.Equal(t, map[string]string{
		"201": "sales_high", "202": "sales_low", "203": "sales_zero", "204": "sales_reverse", "205": "sales_eu",
		"206": "sales_export", "207": "sales_exempt", "208": "oss_be_standard", "209": "oss_de_standard",
		"211": "purchase_high", "212": "purchase_low", "213": "purchase_none", "214": "purchase_reverse_high",
		"215": "purchase_eu_high", "216": "purchase_import_high", "217": "vat-added-1", "218": "vat-added-2",
	}, byRate)
}

func TestRealisticAdministration_ContactsComeInABatchAtATime(t *testing.T) {
	f := runRealistic(t, false)

	assert.Len(t, f.shop.invoices, 320)
	assert.Len(t, f.shop.customers, 50, "each contact once, the one with only a name too")
	assert.Len(t, f.shop.suppliers, 4)
	for k := range f.reader.calls {
		assert.False(t, strings.HasPrefix(k, "get:contacts/"), "no contact read on its own: %s", k)
	}
	// 4 batches of invoices, each reading the contacts it names that are
	// new; 1 batch of purchases.
	assert.LessOrEqual(t, f.reader.calls["fetch:contacts"], 4+1+1)
	assert.Equal(t, 320, f.reader.calls["download"], "the PDFs, at the end")
	assert.Equal(t, 320, len(f.shop.originals))
}

func TestRealisticAdministration_ContactsWrittenIntoInvoicesNeedNoRequest(t *testing.T) {
	f := runRealistic(t, true)

	assert.Len(t, f.shop.customers, 50)
	assert.LessOrEqual(t, f.reader.calls["fetch:contacts"], 1+1, "only the purchases' and the contacts step's")
}

func TestRealisticAdministration_BooksComeInBeforeThePDFs(t *testing.T) {
	f := setUp(t)
	f.reader = dutchShopAdministration(50, 320, true)
	f.shop = dutchShopTargets()
	f.svc = newService(t, f)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)

	// Moneybird's files cannot be read: the books are in all the same.
	f.reader.downloadErr = errors.New("connection reset")
	require.NoError(t, f.svc.RunDue(context.Background()))
	j := f.job()
	assert.Equal(t, mbimport.StepOriginals, j.Current().Kind, "only the PDFs wait")
	assert.Equal(t, mbimport.Queued, j.State, "tried again later")
	assert.Len(t, f.shop.invoices, 320)
	assert.Len(t, f.shop.txs, 1)
	assert.Len(t, f.shop.assets, 1)
}

func TestSavedToken_StartsAndResumesWithoutPasting(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "", "100")
	assert.ErrorIs(t, err, mbimport.ErrTokenRequired, "nothing saved yet")
	_, err = f.svc.SaveToken(ownerCtx(), "bad")
	assert.ErrorIs(t, err, mbimport.ErrTokenRejected)
	assert.Nil(t, f.store.token, "a refused token is not kept")

	st, err := f.svc.SaveToken(ownerCtx(), " good ")
	require.NoError(t, err)
	assert.True(t, st.TokenSaved)
	assert.Equal(t, []byte("sealed:good"), f.store.token.Sealed, "kept sealed")

	admins, err := f.svc.Administrations(ownerCtx(), "")
	require.NoError(t, err)
	assert.Len(t, admins, 1)
	_, err = f.svc.Start(ownerCtx(), "", "100")
	require.NoError(t, err)
	_, err = f.svc.Cancel(ownerCtx())
	require.NoError(t, err)
	_, err = f.svc.Resume(ownerCtx(), "")
	require.NoError(t, err)

	staff := tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerAdmin)
	_, err = f.svc.RemoveToken(staff)
	assert.ErrorIs(t, err, mbimport.ErrOwnerOnly)
	st, err = f.svc.RemoveToken(ownerCtx())
	require.NoError(t, err)
	assert.False(t, st.TokenSaved)
	assert.Nil(t, f.store.token)

	assert.Equal(t, 1, countOf(f.outbox.subjects, "integrations.moneybird_import.token_saved"), "saved once, not on each use")
	assert.Equal(t, 1, countOf(f.outbox.subjects, "integrations.moneybird_import.token_removed"))
	for _, p := range f.outbox.payloads {
		assert.NotContains(t, p, "good")
	}
}

func countOf(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

func TestChartFromMoneybird_WhenTheShopHasNone(t *testing.T) {
	f := setUp(t)
	f.shop.chartSet, f.shop.chart = false, nil

	st, err := f.svc.Setup(ownerCtx())
	require.NoError(t, err)
	assert.True(t, st.ChartFromMoneybird)

	_, err = f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Equal(t, mbimport.Done, f.job().State, f.job().LastError)

	assert.True(t, f.shop.chartSet)
	codes := []string{}
	for _, a := range f.shop.chart {
		codes = append(codes, a.Code)
	}
	assert.Equal(t, []string{"1300", "8000", "4700", "0100"}, codes, "the role accounts, then Moneybird's")
	st, err = f.svc.Setup(ownerCtx())
	require.NoError(t, err)
	assert.False(t, st.ChartFromMoneybird)
}

func TestChartFromMoneybird_RoleAccountsAreLinkedByRGSCode(t *testing.T) {
	f := setUp(t)
	f.shop.chartSet, f.shop.chart = false, nil
	f.reader.lists["ledger_accounts"] = append(f.reader.lists["ledger_accounts"],
		`{"id": 5, "name": "Debiteuren", "account_type": "current_assets", "account_id": "1300", "taxonomy_item": {"code": "BVorDebHad"}}`)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, "role-debtors", f.store.links["100/ledger_account/5"], "Moneybird's debtors are the debtors role's account")
	assert.Equal(t, ledger.RoleDebtors, f.shop.chart[0].Role)
}

func TestRunDue_LeavesAnImportAnotherSchedulerClaimed(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	f.store.refuseClaims = true

	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Empty(t, f.shop.invoices)
	assert.Equal(t, 0, f.reader.requests, "not a single request: another scheduler has it")
	assert.Equal(t, 1, f.store.claims)
}
