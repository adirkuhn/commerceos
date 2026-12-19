package parties_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suppliers"
)

const iban1 = "NL91ABNA0417164300"
const iban2 = "NL02RABO0123456789"

func day(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }

func TestMatchExisting_links_on_a_strong_key(t *testing.T) {
	stored := []parties.Party{
		{ID: "vat", Keys: parties.Keys{Name: "Bakkerij Voorbeeld", VATNumber: "NL123456782B01"}},
		{ID: "kvk", Keys: parties.Keys{Name: "Fietsen Noord", KVKNumber: "87654321"}},
		{ID: "iban", Keys: parties.Keys{Name: "Kaas & Co", IBAN: iban1}},
		{ID: "mail", Keys: parties.Keys{Name: "Jan Voorbeeld", Email: "jan@voorbeeld.nl"}},
		{ID: "name", Keys: parties.Keys{Name: "Tegelhuis Zuid", Postcode: "1234AB"}},
	}
	in := []parties.Candidate{
		{Keys: parties.Keys{VATNumber: "nl 1234.5678.2b01"}},
		{Keys: parties.Keys{KVKNumber: "8765 4321"}},
		{Keys: parties.Keys{IBAN: "nl91 abna 0417 1643 00"}},
		{Keys: parties.Keys{Email: "JAN@voorbeeld.nl "}},
		{Keys: parties.Keys{Name: "Tegelhuis Zuid B.V.", Postcode: "1234 ab"}},
		{Keys: parties.Keys{Email: "noreply@voorbeeld.nl"}},
	}
	got := parties.MatchExisting(parties.Customer, in, stored)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "vat"}, {Index: 1, ID: "kvk"}, {Index: 2, ID: "iban"}, {Index: 3, ID: "mail"}}, got,
		"a name at a postcode only proposes; a placeholder email links nothing")
}

func TestMatchExisting_an_email_does_not_link_a_supplier(t *testing.T) {
	stored := []parties.Party{{ID: "s", Keys: parties.Keys{Name: "Groothandel", Email: "facturen@groothandel.nl"}}}
	assert.Empty(t, parties.MatchExisting(parties.Supplier, []parties.Candidate{{Keys: parties.Keys{Email: "facturen@groothandel.nl"}}}, stored))
	got := parties.MatchExisting(parties.Supplier, []parties.Candidate{{Keys: parties.Keys{Email: "facturen@groothandel.nl", IBAN: iban1}}},
		[]parties.Party{{ID: "s", Keys: parties.Keys{IBAN: iban1}}})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "s"}}, got)
}

func TestMatchExisting_is_conservative(t *testing.T) {
	cases := []struct {
		name   string
		stored []parties.Party
		in     parties.Candidate
	}{
		{"same email, other VAT number: two companies",
			[]parties.Party{{ID: "a", Keys: parties.Keys{Email: "boekhouding@kantoor.nl", VATNumber: "NL123456782B01"}}},
			parties.Candidate{Keys: parties.Keys{Email: "boekhouding@kantoor.nl", VATNumber: "NL999999999B01"}}},
		{"same IBAN, other KVK number",
			[]parties.Party{{ID: "a", Keys: parties.Keys{IBAN: iban1, KVKNumber: "12345678"}}},
			parties.Candidate{Keys: parties.Keys{IBAN: iban1, KVKNumber: "87654321"}}},
		{"the key is held by two stored parties",
			[]parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}, {ID: "b", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}},
			parties.Candidate{Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}},
		{"keys point at two parties",
			[]parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}, {ID: "b", Keys: parties.Keys{IBAN: iban1}}},
			parties.Candidate{Keys: parties.Keys{Email: "jan@voorbeeld.nl", IBAN: iban1}}},
		{"the source has the stored party already, under another id",
			[]parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}, Origins: []parties.Origin{{Source: parties.SourceWooCommerce}}}},
			parties.Candidate{Keys: parties.Keys{Email: "jan@voorbeeld.nl"}, Source: parties.SourceWooCommerce, ExternalID: "13"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Empty(t, parties.MatchExisting(parties.Customer, []parties.Candidate{c.in}, c.stored))
		})
	}
}

func TestMatchExisting_another_source_links_to_what_one_source_stored(t *testing.T) {
	stored := []parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"},
		Origins: []parties.Origin{{Source: parties.SourceBookkeepingImport, ConnectionID: "adm"}}}}
	got := parties.MatchExisting(parties.Customer, []parties.Candidate{
		{Keys: parties.Keys{Email: "jan@voorbeeld.nl"}, Source: parties.SourceWooCommerce, ExternalID: "12"}}, stored)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "a"}}, got)
}

func TestMatchExisting_claims_a_stored_party_once_per_batch(t *testing.T) {
	stored := []parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}}
	in := []parties.Candidate{
		{Keys: parties.Keys{Email: "jan@voorbeeld.nl"}, Source: parties.SourceWooCommerce, ExternalID: "12"},
		{Keys: parties.Keys{Email: "jan@voorbeeld.nl"}, Source: parties.SourceWooCommerce, ExternalID: "13"},
	}
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "a"}}, parties.MatchExisting(parties.Customer, in, stored))
}

func TestLookupKeys(t *testing.T) {
	in := []parties.Candidate{
		{Keys: parties.Keys{VATNumber: "nl123456782b01", Email: "Jan@Voorbeeld.nl", KVKNumber: "12345678", IBAN: iban1}},
		{Keys: parties.Keys{VATNumber: "NL 1234 5678 2B01", Email: "noreply@x.nl"}},
	}
	vats, kvks, ibans, emails := parties.LookupKeys(parties.Customer, in)
	assert.Equal(t, []string{"NL123456782B01"}, vats)
	assert.Equal(t, []string{"12345678"}, kvks)
	assert.Equal(t, []string{iban1}, ibans)
	assert.Equal(t, []string{"jan@voorbeeld.nl"}, emails)
	_, _, _, emails = parties.LookupKeys(parties.Supplier, in)
	assert.Empty(t, emails, "a supplier is not looked up by email")
}

func TestSuspected(t *testing.T) {
	all := []parties.Party{
		{ID: "a1", CreatedAt: day(1), Keys: parties.Keys{Name: "Bakkerij Voorbeeld", VATNumber: "NL123456782B01", Email: "info@bakkerij.nl"}},
		{ID: "a2", CreatedAt: day(5), Keys: parties.Keys{Name: "Bakkerij Voorbeeld BV", VATNumber: "nl123456782b01", Email: "INFO@bakkerij.nl"}},
		{ID: "n1", CreatedAt: day(2), Keys: parties.Keys{Name: "Tegelhuis Zuid", Postcode: "1234 AB"}},
		{ID: "n2", CreatedAt: day(1), Keys: parties.Keys{Name: "tegelhuis zuid", Postcode: "1234AB"}},
		// Same email, other VAT numbers: never a pair.
		{ID: "c1", CreatedAt: day(1), Keys: parties.Keys{Name: "Een", Email: "boekhouding@kantoor.nl", VATNumber: "NL111111111B01"}},
		{ID: "c2", CreatedAt: day(2), Keys: parties.Keys{Name: "Twee", Email: "boekhouding@kantoor.nl", VATNumber: "NL222222222B01"}},
		{ID: "lone", CreatedAt: day(3), Keys: parties.Keys{Name: "Alleen"}},
	}
	got := parties.Suspected(parties.Customer, all)
	require.Len(t, got, 2)
	assert.Equal(t, "a1", got[0].Keep.ID)
	assert.Equal(t, "a2", got[0].Drop.ID)
	assert.Equal(t, []parties.Reason{parties.ByVAT, parties.ByEmail}, got[0].Reasons)
	assert.True(t, got[0].Strong)
	assert.Equal(t, "n2", got[1].Keep.ID, "the one stored first is kept")
	assert.Equal(t, "n1", got[1].Drop.ID)
	assert.Equal(t, []parties.Reason{parties.ByNamePostcode}, got[1].Reasons)
	assert.False(t, got[1].Strong)
}

func TestSuspected_a_key_many_share_tells_nothing(t *testing.T) {
	var all []parties.Party
	for i, id := range []string{"a", "b", "c", "d"} {
		all = append(all, parties.Party{ID: id, CreatedAt: day(i + 1), Keys: parties.Keys{Name: id + " shop", IBAN: iban2}})
	}
	assert.Empty(t, parties.Suspected(parties.Supplier, all), "a payment provider's IBAN")
	for i := range all {
		all[i].VATNumber = "NL123456782B01"
	}
	got := parties.Suspected(parties.Supplier, all)
	require.Len(t, got, 3, "a VAT number many share pairs each with the first, not every two")
	for _, p := range got {
		assert.Equal(t, "a", p.Keep.ID)
	}
}

func TestCheckMerge(t *testing.T) {
	jan := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	jun := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	yearEnd := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	lock := periods.Lock{YearsTo: &yearEnd}
	open := []parties.Booking{{EntryID: "e1", Auto: true, Date: jun, SourceType: "sales_invoice", SourceID: "i1"}}

	a, b := parties.Ref{ID: "a", TenantID: "shop-1"}, parties.Ref{ID: "b", TenantID: "shop-1"}
	assert.ErrorIs(t, parties.CheckMerge(parties.Customer, a, a, nil, lock), parties.ErrMergeSame)
	assert.NoError(t, parties.CheckMerge(parties.Customer, a, b, nil, lock))
	assert.NoError(t, parties.CheckMerge(parties.Customer, a, b, open, lock))
	assert.ErrorIs(t, parties.CheckMerge(parties.Customer, a, b, append(open, parties.Booking{Auto: true, Date: jan}), lock), parties.ErrMergeLocked)
	assert.ErrorIs(t, parties.CheckMerge(parties.Customer, a, b, append(open, parties.Booking{Date: jun}), lock), parties.ErrMergeManual)
}

func TestCheckPair_two_shops_are_not_found_for_each_other(t *testing.T) {
	keep, drop := parties.Ref{ID: "a", TenantID: "shop-1"}, parties.Ref{ID: "b", TenantID: "shop-2"}
	assert.ErrorIs(t, parties.CheckPair(parties.Customer, keep, drop), customers.ErrCustomerNotFound)
	assert.ErrorIs(t, parties.CheckPair(parties.Supplier, keep, drop), suppliers.ErrSupplierNotFound)
	assert.ErrorIs(t, parties.CheckMerge(parties.Customer, keep, drop, nil, periods.Lock{}), customers.ErrCustomerNotFound)
	drop.TenantID = "shop-1"
	assert.NoError(t, parties.CheckPair(parties.Customer, keep, drop))
	assert.ErrorIs(t, parties.CheckPair(parties.Supplier, keep, keep), parties.ErrMergeSame)
}

func TestRepost(t *testing.T) {
	got := parties.Repost([]parties.Booking{
		{Auto: true, SourceType: "sales_invoice", SourceID: "i1"},
		{Auto: true, SourceType: "invoice_payment", SourceID: "p1"},
		{Auto: true, SourceType: "sales_invoice", SourceID: "i1"},
		{Auto: false, SourceType: "", SourceID: ""},
	})
	assert.Equal(t, []string{"sales_invoice:i1", "invoice_payment:p1"}, got)
}

// A party typed with a name only (a supplier made on a purchase order)
// has nothing to compare but its name (#120): the same name, legal form,
// case, accents and punctuation aside, proposes it with any party nothing
// tells apart from it. Never linked without the shop.
func TestSuspected_a_bare_name_proposes_by_name(t *testing.T) {
	all := []parties.Party{
		{ID: "po", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Paper"}},
		{ID: "read", CreatedAt: day(2), Keys: parties.Keys{Name: "Harbour Paper B.V.", VATNumber: "NL123456782B01", Email: "billing@paper.example.com", Postcode: "1011 AB"}},
	}
	got := parties.Suspected(parties.Supplier, all)
	require.Len(t, got, 1)
	assert.Equal(t, "po", got[0].Keep.ID)
	assert.Equal(t, "read", got[0].Drop.ID)
	assert.Equal(t, []parties.Reason{parties.ByName}, got[0].Reasons)
	assert.False(t, got[0].Strong, "proposed only")

	// Linking never goes by name.
	assert.Empty(t, parties.MatchExisting(parties.Supplier, []parties.Candidate{{Keys: all[1].Keys}}, all[:1]))
}

func TestSuspected_by_name_only_when_nothing_tells_them_apart(t *testing.T) {
	bare := parties.Party{ID: "bare", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Paper"}}
	for _, c := range []struct {
		name string
		all  []parties.Party
	}{
		{"another name", []parties.Party{bare, {ID: "x", CreatedAt: day(2), Keys: parties.Keys{Name: "Harbour Papers Trading"}}}},
		{"both with emails that differ", []parties.Party{
			{ID: "a", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Paper", Email: "a@paper.example.com"}},
			{ID: "b", CreatedAt: day(2), Keys: parties.Keys{Name: "Harbour Paper", Email: "b@paper.example.com"}}}},
		{"both at postcodes that differ", []parties.Party{
			{ID: "a", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Paper", Postcode: "1011 AB"}},
			{ID: "b", CreatedAt: day(2), Keys: parties.Keys{Name: "Harbour Paper", Postcode: "9999 ZZ"}}}},
		{"a name too short to tell anything", []parties.Party{
			{ID: "a", CreatedAt: day(1), Keys: parties.Keys{Name: "AB"}},
			{ID: "b", CreatedAt: day(2), Keys: parties.Keys{Name: "A.B.", VATNumber: "NL123456782B01"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Empty(t, parties.Suspected(parties.Supplier, c.all))
		})
	}

	// One side bare, the other with an email: nothing tells them apart.
	got := parties.Suspected(parties.Customer, []parties.Party{bare, {ID: "e", CreatedAt: day(2), Keys: parties.Keys{Name: "harbour paper", Email: "x@paper.example.com"}}})
	require.Len(t, got, 1)
	assert.Equal(t, []parties.Reason{parties.ByName}, got[0].Reasons)

	// The same name at one postcode stays that reason, not two.
	got = parties.Suspected(parties.Supplier, []parties.Party{
		{ID: "a", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Paper", Postcode: "1011 AB"}},
		{ID: "b", CreatedAt: day(2), Keys: parties.Keys{Name: "Harbour Paper", Postcode: "1011AB"}}})
	require.Len(t, got, 1)
	assert.Equal(t, []parties.Reason{parties.ByNamePostcode}, got[0].Reasons)

	// A name many share tells nothing.
	var many []parties.Party
	for i, id := range []string{"a", "b", "c", "d"} {
		many = append(many, parties.Party{ID: id, CreatedAt: day(i + 1), Keys: parties.Keys{Name: "Jan Jansen"}})
	}
	assert.Empty(t, parties.Suspected(parties.Customer, many))
}

// A sender read from a document that would become a new supplier, with
// the name of one here that nothing tells apart from it: the one here is
// suggested (the pair the duplicates list would propose on name once the
// new one is stored), never linked.
func TestSameName_suggests_what_the_duplicates_list_would_propose(t *testing.T) {
	read := parties.Candidate{Keys: parties.Keys{Name: "Harbour Paper B.V.", VATNumber: "NL123456782B01", Email: "billing@paper.example.com", Postcode: "1011 AB"}}
	bare := parties.Party{ID: "po", CreatedAt: day(2), Keys: parties.Keys{Name: "harbour paper"}}
	older := parties.Party{ID: "old", CreatedAt: day(1), Keys: parties.Keys{Name: "Harbour Páper"}}

	got := parties.SameName(read, []parties.Party{bare, older})
	require.Len(t, got, 2, "a VAT number read, none here: the one here may be it, typed by name")
	assert.Equal(t, "old", got[0].ID, "the one stored first first")
	assert.Equal(t, "po", got[1].ID)

	for _, c := range []struct {
		name   string
		read   parties.Candidate
		stored []parties.Party
	}{
		{"another name", read, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Papers Trading"}}}},
		{"an email that differs", read, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Paper", Email: "sales@other.example.com"}}}},
		{"a postcode that differs", read, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Paper", Postcode: "9999 ZZ"}}}},
		{"a VAT number that differs", read, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Paper", VATNumber: "NL999999999B01"}}}},
		// A supplier here known by its VAT number is found by it: a
		// sender read without one is not suggested it on name alone.
		{"a VAT number only the one here has", parties.Candidate{Keys: parties.Keys{Name: "Harbour Paper B.V."}},
			[]parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Paper", VATNumber: "NL123456782B01"}}}},
		// The same email or postcode is a stronger reason already: the
		// list proposes them on that, not on name.
		{"the same postcode", read, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "Harbour Paper", Postcode: "1011AB"}}}},
		{"a name too short", parties.Candidate{Keys: parties.Keys{Name: "A.B."}}, []parties.Party{{ID: "x", Keys: parties.Keys{Name: "AB"}}}},
		{"no name read", parties.Candidate{Keys: parties.Keys{VATNumber: "NL123456782B01"}}, []parties.Party{bare}},
		// With the new one, three would hold the name already: a name
		// that many share tells nothing.
		{"a name three hold already", read, []parties.Party{bare, older, {ID: "third", CreatedAt: day(3), Keys: parties.Keys{Name: "Harbour Paper"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Empty(t, parties.SameName(c.read, c.stored))
		})
	}

	// What it suggests is what the list proposes once the read one is
	// stored.
	stored := parties.Party{ID: "new", CreatedAt: day(9), Keys: read.Keys}
	pairs := parties.Suspected(parties.Supplier, []parties.Party{bare, stored})
	require.Len(t, pairs, 1)
	assert.Equal(t, []parties.Reason{parties.ByName}, pairs[0].Reasons)
	assert.Equal(t, "po", pairs[0].Keep.ID)
}
