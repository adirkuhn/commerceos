package statements_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/statements"
)

var partyChart = append(append([]ledger.Account(nil), cashChart...),
	ledger.Account{ID: "inputvat", Code: "1710", Name: "Input VAT", Type: ledger.CurrentAssets, Role: ledger.RoleInputVAT, Position: 11},
	ledger.Account{ID: "stock", Code: "3000", Name: "Stock", Type: ledger.CurrentAssets, Position: 12},
)

func ref(s string) *string { return &s }

func cust(account string, amount int64, id string) journal.Line {
	return journal.Line{AccountID: account, AmountMinor: amount, CustomerID: ref(id)}
}

func supp(account string, amount int64, id string) journal.Line {
	return journal.Line{AccountID: account, AmountMinor: amount, SupplierID: ref(id)}
}

func posted(id, date, typ, src string, lines ...journal.Line) journal.Entry {
	e := entry(date, lines...)
	e.ID = id
	if typ != "" {
		e.Source = &journal.Source{Type: typ, ID: src, Version: 1}
	}
	return e
}

func TestNewPartyReport_revenuePerCustomer(t *testing.T) {
	r := rng("2026-01-01", "2026-03-31")
	entries := []journal.Entry{
		posted("e1", "2026-01-05", "invoice", "inv1", cust("deb", 12100, "c1"), ln("sales", -10000), ln("vat", -2100)),
		posted("e2", "2026-01-06", "invoice", "inv2", cust("deb", 6050, "c2"), ln("sales", -5000), ln("vat", -1050)),
		posted("e3", "2026-02-01", "invoice", "inv3", cust("deb", 24200, "c2"), ln("sales", -20000), ln("vat", -4200)),
		// Payment: counts nothing.
		posted("e4", "2026-02-02", "invoice_payment", "p1", ln("bank", 12100), cust("deb", -12100, "c1")),
		// A payment typed in by hand goes through suspense: still nothing.
		posted("e5", "2026-02-03", "invoice_payment", "p2", ln("susp", 6050), cust("deb", -6050, "c2")),
		// Credit note for c1.
		posted("e6", "2026-02-04", "invoice", "cn1", cust("deb", -1210, "c1"), ln("sales", 1000), ln("vat", 210)),
		// Entry without a party.
		posted("e7", "2026-02-05", "", "", ln("bank", 100), ln("sales", -100)),
	}

	rep := statements.NewPartyReport(statements.CustomerRevenue, r, partyChart, entries)

	require.Len(t, rep.Parties, 2)
	assert.Equal(t, "c2", rep.Parties[0].PartyID)
	assert.Equal(t, int64(25000), rep.Parties[0].Amount)
	assert.Equal(t, []statements.PartyDocument{
		{Type: "invoice", ID: "inv2", Date: on("2026-01-06"), Amount: 5000},
		{Type: "invoice", ID: "inv3", Date: on("2026-02-01"), Amount: 20000},
	}, rep.Parties[0].Documents)
	assert.Equal(t, "c1", rep.Parties[1].PartyID)
	assert.Equal(t, int64(9000), rep.Parties[1].Amount)
	assert.Equal(t, int64(34000), rep.Total)

	rep.Named(map[string]string{"c1": "Jan Voorbeeld", "c2": "Example Shop B.V."})
	assert.Equal(t, "Example Shop B.V.", rep.Parties[0].Name)
}

func TestNewPartyReport_costsPerSupplierAndReversals(t *testing.T) {
	r := rng("2026-01-01", "2026-03-31")
	entries := []journal.Entry{
		posted("e1", "2026-01-05", "incoming_document", "d1", ln("fees", 1000), ln("inputvat", 210), supp("cred", -1210, "s1")),
		posted("e2", "2026-01-06", "incoming_document", "d2", ln("stock", 5000), ln("inputvat", 1050), supp("cred", -6050, "s2")),
		// d1 reopened: reversed, then booked again at a new amount.
		{ID: "e3", Date: on("2026-01-07"), ReversesID: "e1", Kind: journal.KindReversal,
			Lines: []journal.Line{ln("fees", -1000), ln("inputvat", -210), supp("cred", 1210, "s1")}},
		posted("e4", "2026-01-07", "incoming_document", "d1", ln("fees", 1500), ln("inputvat", 315), supp("cred", -1815, "s1")),
		// Supplier paid: nothing.
		posted("e5", "2026-01-20", "incoming_payment", "p1", supp("cred", 6050, "s2"), ln("bank", -6050)),
		// A reversal of an entry from before the period is listed as itself.
		{ID: "e6", Date: on("2026-01-08"), ReversesID: "old", Kind: journal.KindReversal,
			Lines: []journal.Line{ln("fees", -200), supp("cred", 200, "s1")}},
	}

	rep := statements.NewPartyReport(statements.SupplierCosts, r, partyChart, entries)

	require.Len(t, rep.Parties, 2)
	assert.Equal(t, "s2", rep.Parties[0].PartyID)
	assert.Equal(t, int64(5000), rep.Parties[0].Amount)
	assert.Equal(t, "s1", rep.Parties[1].PartyID)
	assert.Equal(t, int64(1300), rep.Parties[1].Amount)
	assert.Equal(t, []statements.PartyDocument{
		{Type: "incoming_document", ID: "d1", Date: on("2026-01-05"), Amount: 1500},
		{Type: "journal_entry", ID: "e6", Date: on("2026-01-08"), Amount: -200},
	}, rep.Parties[1].Documents)
	assert.Equal(t, int64(6300), rep.Total)
}
