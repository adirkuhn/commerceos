package deliveries

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPayout_MarkPaid(t *testing.T) {
	now := time.Date(2027, 1, 3, 15, 30, 0, 0, time.UTC)
	paidOn := time.Date(2027, 1, 2, 22, 0, 0, 0, time.UTC)

	t.Run("records the invoice and the day it was paid", func(t *testing.T) {
		p := &Payout{Status: PayoutOpen, Note: "december"}
		note := " paid by bank "

		require.NoError(t, p.MarkPaid(MarkPaidInput{InvoiceReference: " INV-7 ", PaidOn: paidOn, Note: &note}, now))

		assert.Equal(t, PayoutPaid, p.Status)
		assert.Equal(t, "INV-7", p.InvoiceReference)
		assert.Equal(t, day("2027-01-02"), *p.PaidOn, "a calendar day")
		assert.Equal(t, now, *p.PaidAt)
		assert.Equal(t, "paid by bank", p.Note)
	})

	t.Run("keeps the note when none is given", func(t *testing.T) {
		p := &Payout{Status: PayoutOpen, Note: "december"}
		require.NoError(t, p.MarkPaid(MarkPaidInput{PaidOn: paidOn}, now))
		assert.Equal(t, "december", p.Note)
		assert.Empty(t, p.InvoiceReference, "a private courier sends no invoice")
	})

	t.Run("needs the day it was paid", func(t *testing.T) {
		p := &Payout{Status: PayoutOpen}
		assert.True(t, errors.Is(p.MarkPaid(MarkPaidInput{}, now), ErrPayoutPaidOnRequired))
		assert.Equal(t, PayoutOpen, p.Status)
	})

	for _, st := range []PayoutStatus{PayoutPaid, PayoutVoided} {
		t.Run("refuses a payout that is "+string(st), func(t *testing.T) {
			p := &Payout{Status: st}
			assert.True(t, errors.Is(p.MarkPaid(MarkPaidInput{PaidOn: paidOn}, now), ErrPayoutNotOpen))
		})
	}
}

func TestNewPayoutFile(t *testing.T) {
	now := time.Date(2027, 1, 3, 15, 30, 0, 0, time.UTC)
	p := &Payout{ID: "p-1", TenantID: "t-1", Status: PayoutPaid}

	f, err := NewPayoutFile(p, " bank transfer.pdf ", "application/pdf", 2048, "https://files/x.pdf", now)
	require.NoError(t, err)
	assert.Equal(t, PayoutFile{PayoutID: "p-1", TenantID: "t-1", FileName: "bank transfer.pdf", ContentType: "application/pdf", SizeBytes: 2048, URL: "https://files/x.pdf", UploadedAt: now}, *f)

	for _, ct := range []string{"image/jpeg", "image/png", "image/webp"} {
		_, err := NewPayoutFile(p, "proof", ct, 10, "u", now)
		assert.NoError(t, err, ct)
	}

	cases := map[string]struct {
		payout *Payout
		ct     string
		size   int64
		want   error
	}{
		"not a pdf or picture": {p, "text/html", 10, ErrPayoutFileType},
		"too big":              {p, "application/pdf", MaxPayoutFileBytes + 1, ErrPayoutFileTooBig},
		"empty":                {p, "application/pdf", 0, ErrPayoutFileTooBig},
		"voided payout":        {&Payout{Status: PayoutVoided}, "application/pdf", 10, ErrPayoutAlreadyVoided},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewPayoutFile(tc.payout, "proof.pdf", tc.ct, tc.size, "u", now)
			assert.True(t, errors.Is(err, tc.want), "got %v", err)
		})
	}
}

func TestCheckPayoutFile_NamesAFileWithoutOne(t *testing.T) {
	f, err := NewPayoutFile(&Payout{Status: PayoutOpen}, "  ", "image/png", 1, "u", time.Now())
	require.NoError(t, err)
	assert.Equal(t, "proof", f.FileName)
}
