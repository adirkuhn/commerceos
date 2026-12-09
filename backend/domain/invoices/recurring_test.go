package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

var recNow = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func recInput() invoices.RecurringInput {
	vat := "v21"
	return invoices.RecurringInput{CustomerID: "c-1", Currency: "EUR", Language: "nl", Every: 1, Unit: invoices.Month,
		StartDate: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC),
		Lines:     []invoices.RecurringLine{{Description: " Hosting ", QuantityMilli: 1000, UnitPriceMinor: 2500, VATCodeID: &vat}}}
}

func TestNewRecurring(t *testing.T) {
	r, err := invoices.NewRecurring("t-1", recInput(), "", recNow)

	require.NoError(t, err)
	assert.True(t, r.Active)
	assert.Equal(t, r.StartDate, r.NextDate)
	assert.Equal(t, "Hosting", r.Lines[0].Description)
	assert.False(t, r.Due(recNow), "it starts tomorrow")
	assert.True(t, r.Due(recNow.AddDate(0, 0, 1)))
}

func TestNewRecurring_rules(t *testing.T) {
	cases := map[string]struct {
		edit  func(*invoices.RecurringInput)
		email string
		want  error
	}{
		"no customer":      {func(in *invoices.RecurringInput) { in.CustomerID = "" }, "", invoices.ErrRecurringNeedsCustomer},
		"no lines":         {func(in *invoices.RecurringInput) { in.Lines = nil }, "", invoices.ErrRecurringNoLines},
		"line without vat": {func(in *invoices.RecurringInput) { in.Lines[0].VATCodeID = nil }, "", invoices.ErrRecurringLine},
		"empty line":       {func(in *invoices.RecurringInput) { in.Lines[0].Description = " " }, "", invoices.ErrRecurringLine},
		"zero every":       {func(in *invoices.RecurringInput) { in.Every = 0 }, "", invoices.ErrRecurringFrequency},
		"odd unit":         {func(in *invoices.RecurringInput) { in.Unit = "day" }, "", invoices.ErrRecurringFrequency},
		"starts today":     {func(in *invoices.RecurringInput) { in.StartDate = recNow }, "", invoices.ErrRecurringStartsToday},
		"ends before":      {func(in *invoices.RecurringInput) { e := in.StartDate.AddDate(0, 0, -1); in.EndDate = &e }, "", invoices.ErrRecurringEndsBefore},
		"send, no email":   {func(in *invoices.RecurringInput) { in.AutoSend = true }, " ", invoices.ErrAutoSendNeedsEmail},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := recInput()
			tc.edit(&in)
			_, err := invoices.NewRecurring("t-1", in, tc.email, recNow)
			assert.ErrorIs(t, err, tc.want)
		})
	}
	in := recInput()
	in.AutoSend = true
	_, err := invoices.NewRecurring("t-1", in, "jan@example.com", recNow)
	assert.NoError(t, err)
}

func TestRecurring_monthlyOnThe31stKeepsItsDay(t *testing.T) {
	in := recInput()
	in.StartDate = time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	r, err := invoices.NewRecurring("t-1", in, "", recNow)
	require.NoError(t, err)

	var dates []string
	for i := 0; i < 4; i++ {
		r.Advance()
		dates = append(dates, r.NextDate.Format("2006-01-02"))
	}

	assert.Equal(t, []string{"2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"}, dates)
}

func TestRecurring_otherUnits(t *testing.T) {
	for unit, want := range map[invoices.Unit]string{invoices.Week: "2026-12-13", invoices.Quarter: "2027-05-29", invoices.Year: "2028-11-29"} {
		in := recInput()
		in.Unit, in.Every = unit, 2
		r, err := invoices.NewRecurring("t-1", in, "", recNow)
		require.NoError(t, err)
		r.Advance()
		assert.Equal(t, want, r.NextDate.Format("2006-01-02"), unit)
	}
}

func TestRecurring_endsAndPauses(t *testing.T) {
	in := recInput()
	end := in.StartDate.AddDate(0, 1, 0)
	in.EndDate = &end
	r, err := invoices.NewRecurring("t-1", in, "", recNow)
	require.NoError(t, err)
	later := recNow.AddDate(1, 0, 0)

	r.Advance()
	assert.True(t, r.Due(later), "the end date itself still makes one")
	r.Advance()
	assert.True(t, r.Ended())
	assert.False(t, r.Due(later))

	r2, _ := invoices.NewRecurring("t-1", recInput(), "", recNow)
	r2.Active = false
	assert.False(t, r2.Due(later), "paused")
}

func TestRecurring_reviseKeepsTheScheduleUnlessTheStartChanges(t *testing.T) {
	r, err := invoices.NewRecurring("t-1", recInput(), "", recNow)
	require.NoError(t, err)
	r.Advance()
	next := r.NextDate
	later := recNow.AddDate(0, 2, 0)

	in := recInput()
	in.Reference = "Contract 7"
	require.NoError(t, r.Revise(in, "", later), "the old start date may be in the past by now")
	assert.Equal(t, next, r.NextDate)

	in.StartDate = time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, r.Revise(in, "", later))
	assert.Equal(t, in.StartDate, r.NextDate, "a new start begins again")

	in.StartDate = later
	assert.ErrorIs(t, r.Revise(in, "", later), invoices.ErrRecurringStartsToday)
}
