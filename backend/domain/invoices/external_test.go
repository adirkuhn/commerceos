package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func external() invoices.Invoice {
	inv := draft(line("Catering", 1000, 10000, 2100))
	due := day.AddDate(0, 0, 30)
	if err := inv.RecordExternal(" OLD-17 ", day, &due); err != nil {
		panic(err)
	}
	return inv
}

func TestRecordExternal_IssuedWithItsOwnNumberAndDates(t *testing.T) {
	inv := external()

	assert.True(t, inv.External)
	assert.Equal(t, invoices.Issued, inv.Status)
	assert.Equal(t, "OLD-17", inv.Number)
	assert.Equal(t, day, *inv.IssueDate)
	assert.Equal(t, day.AddDate(0, 0, 30), *inv.DueDate)
	assert.Equal(t, 30, inv.PaymentTermDays)
	assert.Equal(t, invoices.StateOpen, inv.Settlement(day).State, "it is paid like any invoice")
}

func TestRecordExternal_DueDateFollowsTheTermWhenLeftOut(t *testing.T) {
	inv := draft(line("Catering", 1000, 10000, 2100))

	require.NoError(t, inv.RecordExternal("OLD-18", day.Add(15), nil))

	assert.Equal(t, day, *inv.IssueDate)
	assert.Equal(t, day.AddDate(0, 0, 14), *inv.DueDate)
}

func TestRecordExternal_Refused(t *testing.T) {
	before := day.AddDate(0, 0, -1)
	far := day.AddDate(0, 0, 366)
	noVAT := line("a", 1000, 100, 0)
	noVAT.VATCodeID = nil
	long := make([]byte, 51)
	for i := range long {
		long[i] = 'x'
	}
	cases := []struct {
		name   string
		inv    invoices.Invoice
		number string
		due    *time.Time
		want   error
	}{
		{"no number", draft(line("a", 1000, 100, 0)), "  ", nil, invoices.ErrExternalNumberMissing},
		{"long number", draft(line("a", 1000, 100, 0)), string(long), nil, invoices.ErrExternalNumberTooLong},
		{"due before date", draft(line("a", 1000, 100, 0)), "X", &before, invoices.ErrExternalDueBeforeDate},
		{"due too far", draft(line("a", 1000, 100, 0)), "X", &far, invoices.ErrInvalidPaymentTerm},
		{"no lines", draft(), "X", nil, invoices.ErrNoLines},
		{"no VAT code", draft(noVAT), "X", nil, invoices.ErrLineVATMissing},
		{"nobody billed", func() invoices.Invoice { d := draft(line("a", 1000, 100, 0)); d.BillTo.Name = ""; return d }(), "X", nil, invoices.ErrBillToMissing},
		{"already issued", issued(), "X", nil, invoices.ErrNotDraft},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := tc.inv
			assert.ErrorIs(t, inv.RecordExternal(tc.number, day, tc.due), tc.want)
		})
	}
}

func TestCanReviseExternal(t *testing.T) {
	inv := external()
	assert.NoError(t, inv.CanReviseExternal())

	inv.Payments = []invoices.Payment{{AmountMinor: 100}}
	assert.ErrorIs(t, inv.CanReviseExternal(), invoices.ErrExternalPaid)

	assert.ErrorIs(t, issued().CanReviseExternal(), invoices.ErrNotExternal)
}

func TestReviseExternal_KeepsItExternal(t *testing.T) {
	inv := external()
	inv.Status, inv.Number = invoices.Draft, ""
	inv.Lines = append(inv.Lines, line("Delivery", 1000, 500, 2100))

	require.NoError(t, inv.RecordExternal("OLD-17b", day, nil))

	assert.True(t, inv.External)
	assert.Equal(t, "OLD-17b", inv.Number)
	assert.Len(t, inv.Lines, 2)
}

func TestCanReviseExternal_RefusedOnceCredited(t *testing.T) {
	inv := external()
	inv.CreditNotes = []invoices.CreditNoteRef{{ID: "cn-1", GrossMinor: -100}}

	assert.ErrorIs(t, inv.CanReviseExternal(), invoices.ErrExternalCredited)
}

func TestCheckExternalFile(t *testing.T) {
	assert.NoError(t, invoices.CheckExternalFile("application/pdf", 1000))
	assert.NoError(t, invoices.CheckExternalFile("image/png", 1000))
	assert.NoError(t, invoices.CheckExternalFile("image/jpeg", invoices.MaxExternalFileBytes))
	assert.ErrorIs(t, invoices.CheckExternalFile("text/html; charset=utf-8", 10), invoices.ErrExternalFileType)
	assert.ErrorIs(t, invoices.CheckExternalFile("application/pdf", invoices.MaxExternalFileBytes+1), invoices.ErrExternalFileTooLarge)
	assert.ErrorIs(t, invoices.CheckExternalFile("application/pdf", 0), invoices.ErrExternalFileType)
}
