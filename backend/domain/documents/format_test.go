package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
)

func TestMoney(t *testing.T) {
	assert.Equal(t, "€ 1.234,56", documents.Money(123456, "EUR", "nl"))
	assert.Equal(t, "€1,234.56", documents.Money(123456, "EUR", "en"))
	assert.Equal(t, "-€ 0,05", documents.Money(-5, "EUR", "pt-BR"))
	assert.Equal(t, "€ 1.000.000,00", documents.Money(100000000, "EUR", "nl"))
	assert.Equal(t, "CHF 12.00", documents.Money(1200, "CHF", "en"))
}

func TestMoneyE4_showsUpToFourDecimals(t *testing.T) {
	assert.Equal(t, "€ 1,826", documents.MoneyE4(18260, "EUR", "nl"))
	assert.Equal(t, "€1.826", documents.MoneyE4(18260, "EUR", "en"))
	assert.Equal(t, "€ 3,66", documents.MoneyE4(36600, "EUR", "nl"), "whole cents keep two decimals")
	assert.Equal(t, "€ 0,1234", documents.MoneyE4(1234, "EUR", "nl"))
	assert.Equal(t, "-€ 1.000,50", documents.MoneyE4(-10005000, "EUR", "nl"))
}

func TestDate(t *testing.T) {
	d := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "11-12-2026", documents.Date(&d))
	assert.Equal(t, "", documents.Date(nil))
}
