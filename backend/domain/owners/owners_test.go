package owners_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/owners"
)

func TestLegalForm(t *testing.T) {
	for _, f := range []owners.LegalForm{owners.VOF, owners.Eenmanszaak, owners.BV, owners.NoLegalForm} {
		assert.True(t, f.Valid(), f)
	}
	assert.False(t, owners.LegalForm("nv").Valid())
	assert.True(t, owners.VOF.SplitsProfit())
	assert.True(t, owners.Eenmanszaak.SplitsProfit())
	assert.False(t, owners.BV.SplitsProfit())
	assert.False(t, owners.NoLegalForm.SplitsProfit())
	assert.Equal(t, 5, owners.VOF.MaxPartners())
	assert.Equal(t, 1, owners.Eenmanszaak.MaxPartners())
	assert.Equal(t, 0, owners.BV.MaxPartners())
}

func TestPartnerAccounts_follow_the_RGS_heading_of_their_number(t *testing.T) {
	one := owners.AccountsFor(1)
	assert.Equal(t, owners.AccountPlan{Capital: "BEivKapOnd", Deposits: "BEivKapPrs", Withdrawals: "BEivKapPro"}, one.Taxonomy())
	assert.Equal(t, owners.AccountPlan{Capital: "BEivKa3Ond", Deposits: "BEivKa3Prs", Withdrawals: "BEivKa3Pro"}, owners.AccountsFor(3).Taxonomy())
	assert.Equal(t, owners.AccountPlan{Capital: "0510", Deposits: "0511", Withdrawals: "0512"}, one.Codes())
	assert.Equal(t, owners.AccountPlan{Capital: "0530", Deposits: "0531", Withdrawals: "0532"}, owners.AccountsFor(3).Codes())
}

func TestNewPartner(t *testing.T) {
	joined := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	p, err := owners.NewPartner(owners.Draft{Name: "  Anna  ", JoinedOn: &joined}, 2)
	require.NoError(t, err)
	assert.Equal(t, "Anna", p.Name)
	assert.Equal(t, 2, p.Number)
	assert.Equal(t, &joined, p.JoinedOn)

	_, err = owners.NewPartner(owners.Draft{Name: " "}, 1)
	assert.ErrorIs(t, err, owners.ErrPartnerNameRequired)
	_, err = owners.NewPartner(owners.Draft{Name: "Bo"}, 6)
	assert.ErrorIs(t, err, owners.ErrTooManyPartners)
}

func TestPartnerChange(t *testing.T) {
	p, _ := owners.NewPartner(owners.Draft{Name: "Anna"}, 1)
	joined := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	left := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	name := "Anna V."
	got, err := p.Apply(owners.Change{Name: &name, JoinedOn: &joined})
	require.NoError(t, err)
	assert.Equal(t, "Anna V.", got.Name)

	_, err = got.Apply(owners.Change{LeftOn: &left})
	assert.ErrorIs(t, err, owners.ErrPartnerDates)
	empty := ""
	_, err = got.Apply(owners.Change{Name: &empty})
	assert.ErrorIs(t, err, owners.ErrPartnerNameRequired)
}

func TestPartnerActiveIn(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	p, _ := owners.NewPartner(owners.Draft{Name: "Anna"}, 1)
	assert.True(t, p.ActiveIn(from, to))
	late := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	p.JoinedOn = &late
	assert.False(t, p.ActiveIn(from, to))
	p.JoinedOn = nil
	gone := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)
	p.LeftOn = &gone
	assert.False(t, p.ActiveIn(from, to))
	now := time.Now()
	p.LeftOn, p.ArchivedAt = nil, &now
	assert.False(t, p.ActiveIn(from, to))
}
