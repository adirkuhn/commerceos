package mbimport_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func TestParty_Match(t *testing.T) {
	known := []mbimport.Known{
		{ID: "vat", Name: "Other B.V.", VATNumber: "NL 1234.56782-B01"},
		{ID: "kvk", Name: "Kvk Holder", KVKNumber: "1234 5678"},
		{ID: "mail", Name: "Mail Holder", Email: " Info@Example.com "},
		{ID: "phone", Name: "Phone Holder", Phone: "+31 (0)20 123 4567"},
		{ID: "name", Name: "Example Bakery BV"},
		{ID: "iban", Name: "Iban Holder", IBAN: "NL91ABNA0417164300"},
		{ID: "shared", Name: "Accountant Client", Email: "boekhouding@kantoor.nl", VATNumber: "NL111111111B01"},
	}
	cases := []struct {
		name  string
		party mbimport.Party
		id    string
		by    mbimport.MatchBy
		found bool
	}{
		{"VAT, written otherwise", mbimport.Party{VATNumber: "nl123456782b01"}, "vat", mbimport.ByVAT, true},
		{"VAT before the email", mbimport.Party{VATNumber: "NL123456782B01", Email: "info@example.com"}, "vat", mbimport.ByVAT, true},
		{"KVK with dots", mbimport.Party{KVKNumber: "12.34.56.78"}, "kvk", mbimport.ByKVK, true},
		{"email, case and spaces", mbimport.Party{Email: "INFO@example.com"}, "mail", mbimport.ByEmail, true},
		{"phone with 0031", mbimport.Party{Phone: "0031 20 1234567"}, "phone", mbimport.ByPhone, true},
		{"phone national", mbimport.Party{Phone: "020-1234567"}, "phone", mbimport.ByPhone, true},
		{"phone +31 0 prefix", mbimport.Party{Phone: "+31 020 123 4567"}, "phone", mbimport.ByPhone, true},
		{"short phone matches nothing", mbimport.Party{Phone: "4567"}, "", "", false},
		{"company name only, suffix and case", mbimport.Party{CompanyName: "example bakery b.v."}, "name", mbimport.ByName, true},
		{"company name, V.O.F. vs nothing", mbimport.Party{CompanyName: "Example  Bakery V.O.F."}, "name", mbimport.ByName, true},
		{"a person's name is never matched", mbimport.Party{FirstName: "Example", LastName: "Bakery"}, "", "", false},
		{"nothing", mbimport.Party{CompanyName: "Somebody Else"}, "", "", false},
		{"IBAN, written otherwise", mbimport.Party{IBAN: "nl91 abna 0417 1643 00"}, "iban", mbimport.ByIBAN, true},
		{"same email, other VAT number: two companies", mbimport.Party{Email: "boekhouding@kantoor.nl", VATNumber: "NL222222222B01"}, "", "", false},
		{"same email, no VAT number", mbimport.Party{Email: "boekhouding@kantoor.nl"}, "shared", mbimport.ByEmail, true},
		{"a placeholder email matches nothing", mbimport.Party{Email: "noreply@example.com"}, "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, ok := c.party.Match(known)
			assert.Equal(t, c.found, ok)
			assert.Equal(t, c.id, m.ID)
			assert.Equal(t, c.by, m.By)
		})
	}
}

func TestMatchBy_Automatic(t *testing.T) {
	for _, by := range []mbimport.MatchBy{mbimport.ByVAT, mbimport.ByKVK, mbimport.ByIBAN, mbimport.ByEmail, mbimport.ByPhone} {
		assert.True(t, by.Automatic(), by)
	}
	assert.False(t, mbimport.ByName.Automatic())
}

func TestPartyOf_reads_the_IBAN(t *testing.T) {
	iban := "NL91 ABNA 0417 1643 00"
	p := mbimport.PartyOf(mbimport.Contact{SepaIBAN: &iban})
	assert.Equal(t, "NL91ABNA0417164300", p.IBAN)
}

func TestPartyOf_keeps_when_the_contact_was_made(t *testing.T) {
	var c mbimport.Contact
	require.NoError(t, json.Unmarshal([]byte(`{"id": "1", "company_name": "Example Shop B.V.", "created_at": "2019-04-02T09:30:00.000Z"}`), &c))

	p := mbimport.PartyOf(c)

	require.NotNil(t, p.CreatedAt)
	assert.Equal(t, time.Date(2019, 4, 2, 9, 30, 0, 0, time.UTC), p.CreatedAt.UTC())
	assert.Nil(t, mbimport.PartyOf(mbimport.Contact{}).CreatedAt, "unknown when Moneybird gave none")
}
