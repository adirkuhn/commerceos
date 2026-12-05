package senders_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/settings"
)

var (
	now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	png = []byte("\x89PNG\r\n\x1a\nrest-of-image")
	jpg = []byte("\xff\xd8\xff\xe0rest-of-image")
)

func validInput() senders.Input {
	return senders.Input{
		TradingName: "  Example Outlet ",
		Address:     senders.Address{Street: "Voorbeeldstraat", HouseNumber: "1", PostalCode: "1234 AB", City: "Amsterdam", Country: "nl"},
		Email:       "outlet@example.com", ReplyTo: "help@example.com", Phone: "+31 20 123 4567", Website: "example.com",
		IBAN: "nl91 abna 0417 1643 00", BIC: "abnanl2a", BankAccountName: "Example Shop B.V.",
	}
}

func TestNew_normalizes(t *testing.T) {
	id, err := senders.New("t1", validInput(), now)
	require.NoError(t, err)
	assert.Equal(t, "t1", id.TenantID)
	assert.Equal(t, "Example Outlet", id.TradingName)
	assert.Equal(t, "NL", id.Address.Country)
	assert.Equal(t, "NL91ABNA0417164300", id.IBAN)
	assert.Equal(t, "ABNANL2A", id.BIC)
	assert.Equal(t, "https://example.com", id.Website)
	assert.Equal(t, now, id.CreatedAt)
	assert.Equal(t, now, id.UpdatedAt)
	assert.Nil(t, id.ArchivedAt)
}

func TestNew_rejects(t *testing.T) {
	cases := map[string]struct {
		edit func(*senders.Input)
		want error
	}{
		"no name":          {func(in *senders.Input) { in.TradingName = " " }, senders.ErrNameRequired},
		"long name":        {func(in *senders.Input) { in.TradingName = strings.Repeat("a", 121) }, senders.ErrNameTooLong},
		"long field":       {func(in *senders.Input) { in.Address.City = strings.Repeat("a", 201) }, senders.ErrFieldTooLong},
		"bad email":        {func(in *senders.Input) { in.Email = "Outlet <outlet@example.com>" }, senders.ErrInvalidEmail},
		"bad reply-to":     {func(in *senders.Input) { in.ReplyTo = "nope" }, senders.ErrInvalidEmail},
		"bad iban":         {func(in *senders.Input) { in.IBAN = "NL00ABNA0000000000" }, senders.ErrInvalidIBAN},
		"bad bic":          {func(in *senders.Input) { in.BIC = "AB" }, senders.ErrInvalidBIC},
		"bic without iban": {func(in *senders.Input) { in.IBAN = "" }, senders.ErrBankDetailsWithoutIBAN},
		"bad vat":          {func(in *senders.Input) { in.VATNumber = "123" }, senders.ErrInvalidVATNumber},
		"bad country":      {func(in *senders.Input) { in.Address.Country = "Netherlands" }, senders.ErrInvalidCountry},
		"bad website":      {func(in *senders.Input) { in.Website = "not a site" }, senders.ErrInvalidWebsite},
		"logo not image":   {func(in *senders.Input) { in.Logo = &senders.Logo{Data: []byte("GIF89a...")} }, senders.ErrInvalidLogo},
		"logo empty":       {func(in *senders.Input) { in.Logo = &senders.Logo{} }, senders.ErrInvalidLogo},
		"logo too large": {func(in *senders.Input) {
			in.Logo = &senders.Logo{Data: append(append([]byte{}, png...), make([]byte, senders.MaxLogoBytes)...)}
		}, senders.ErrLogoTooLarge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInput()
			c.edit(&in)
			_, err := senders.New("t1", in, now)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestNew_logoTypeComesFromItsBytes(t *testing.T) {
	in := validInput()
	in.Logo = &senders.Logo{ContentType: "image/png", Data: jpg}
	id, err := senders.New("t1", in, now)
	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", id.Logo.ContentType, "what was sent is not trusted")

	in.Logo = &senders.Logo{Data: png}
	id, err = senders.New("t1", in, now)
	require.NoError(t, err)
	assert.Equal(t, "image/png", id.Logo.ContentType)
}

func TestNew_onlyANameIsNeeded(t *testing.T) {
	id, err := senders.New("t1", senders.Input{TradingName: "Example Outlet"}, now)
	require.NoError(t, err)
	assert.Equal(t, "Example Outlet", id.TradingName)
}

func TestRevise_leavesItAsItWasOnError(t *testing.T) {
	id, err := senders.New("t1", validInput(), now)
	require.NoError(t, err)
	bad := validInput()
	bad.Email = "nope"
	require.ErrorIs(t, id.Revise(bad, now.Add(time.Hour)), senders.ErrInvalidEmail)
	assert.Equal(t, "outlet@example.com", id.Email)
	assert.Equal(t, now, id.UpdatedAt)

	good := validInput()
	good.TradingName = "Example Market"
	require.NoError(t, id.Revise(good, now.Add(time.Hour)))
	assert.Equal(t, "Example Market", id.TradingName)
	assert.Equal(t, now, id.CreatedAt)
	assert.Equal(t, now.Add(time.Hour), id.UpdatedAt)
}

func TestArchiveAndRestore(t *testing.T) {
	id, err := senders.New("t1", validInput(), now)
	require.NoError(t, err)
	require.NoError(t, id.Usable())

	id.Archive(now.Add(time.Hour))
	require.NotNil(t, id.ArchivedAt)
	assert.ErrorIs(t, id.Usable(), senders.ErrArchived)
	first := *id.ArchivedAt
	id.Archive(now.Add(2 * time.Hour))
	assert.Equal(t, first, *id.ArchivedAt, "archiving twice keeps the first time")

	id.Restore(now.Add(3 * time.Hour))
	assert.Nil(t, id.ArchivedAt)
	assert.NoError(t, id.Usable())
}

func profile() settings.CompanyProfile {
	return settings.CompanyProfile{
		TenantID: "t1", LegalName: "Example Shop B.V.", TradingName: "Example Shop", VATNumber: "NL123456782B01",
		ChamberOfCommerce: "12345678", Email: "shop@example.com", Phone: "+31 20 000 0000", Website: "https://shop.example.com",
		Address: settings.CompanyAddress{Street: "Hoofdstraat", HouseNumber: "9", PostalCode: "1000 AA", City: "Utrecht", Country: "NL"},
		IBAN:    "NL02ABNA0123456789", BIC: "ABNANL2A", BankAccountName: "Example Shop B.V.", LegalForm: "B.V.", SmallBusinessScheme: true,
	}
}

func TestOver_identityValuesWin(t *testing.T) {
	in := validInput()
	in.LegalName, in.VATNumber, in.ChamberOfCommerce = "Example Outlet B.V.", "NL123456782B02", "87654321"
	in.IBAN, in.BIC, in.BankAccountName = "NL91ABNA0417164300", "", ""
	id, err := senders.New("t1", in, now)
	require.NoError(t, err)

	p := id.Over(profile())
	assert.Equal(t, "Example Outlet", p.TradingName)
	assert.Equal(t, "Example Outlet B.V.", p.LegalName)
	assert.Equal(t, "NL123456782B02", p.VATNumber)
	assert.Equal(t, "87654321", p.ChamberOfCommerce)
	assert.Equal(t, "outlet@example.com", p.Email)
	assert.Equal(t, "+31 20 123 4567", p.Phone)
	assert.Equal(t, "https://example.com", p.Website)
	assert.Equal(t, "Voorbeeldstraat", p.Address.Street)
	assert.Equal(t, "Amsterdam", p.Address.City)
	assert.Equal(t, "NL91ABNA0417164300", p.IBAN)
	assert.Empty(t, p.BIC, "another account's details are not mixed with the company's")
	assert.Empty(t, p.BankAccountName)
	assert.True(t, p.SmallBusinessScheme, "the same business")
	assert.Equal(t, "B.V.", p.LegalForm)
}

func TestOver_emptyFieldsKeepTheCompanys(t *testing.T) {
	id, err := senders.New("t1", senders.Input{TradingName: "Example Outlet"}, now)
	require.NoError(t, err)

	p := id.Over(profile())
	want := profile()
	want.TradingName = "Example Outlet"
	assert.Equal(t, want, p)
}

func TestOver_partOfAnAddressReplacesTheWholeAddress(t *testing.T) {
	id, err := senders.New("t1", senders.Input{TradingName: "Example Outlet", Address: senders.Address{City: "Rotterdam"}}, now)
	require.NoError(t, err)

	p := id.Over(profile())
	assert.Equal(t, settings.CompanyAddress{City: "Rotterdam"}, p.Address)
}

func TestResolve(t *testing.T) {
	a, b := "a", "b"
	assert.Equal(t, &a, senders.Resolve(&a, false, &b), "the document's own choice")
	assert.Equal(t, &a, senders.Resolve(&a, true, &b))
	assert.Equal(t, &b, senders.Resolve(nil, false, &b), "a draft follows its workflow")
	assert.Nil(t, senders.Resolve(nil, true, &b), "a fixed document without one is the company's")
	assert.Nil(t, senders.Resolve(nil, false, nil))
	empty := ""
	assert.Equal(t, &b, senders.Resolve(&empty, false, &b), "an empty id is none")
}
