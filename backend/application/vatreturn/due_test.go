package vatreturn_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

func TestDue_is_the_oldest_unfiled_ended_period_with_its_deadline(t *testing.T) {
	svc, _, _, _ := setUp(t, "2026-05-10")
	got, err := svc.Due(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "q1", got.Period.ID)
	assert.Equal(t, app.Due, got.Status)
	assert.Equal(t, int64(210-43), got.Boxes.Payable())
	assert.Equal(t, d("2026-04-30"), got.Deadline)
}

func TestDue_after_filing_is_the_running_period(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-05-10")
	st.periods[0].Filed = &vatreturn.Filing{Boxes: vatreturn.Whole{}}
	got, err := svc.Due(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "q2", got.Period.ID)
	assert.Equal(t, app.Open, got.Status)
	assert.Equal(t, d("2026-07-31"), got.Deadline)
}

func TestDue_without_periods_is_nil(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-05-10")
	st.periods = nil
	got, err := svc.Due(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestDueOSS_only_when_registered(t *testing.T) {
	svc, st, _, _ := setUp(t, "2026-05-10")
	got, err := svc.DueOSS(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	assert.Nil(t, got, "not registered")

	st.registered = true
	st.ossRows = []vatreturn.OSSRow{{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Base, AmountMinor: -10000},
		{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Payable, AmountMinor: -1900}}
	got, err = svc.DueOSS(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, d("2026-01-01"), got.Start, "Q1 ended and is not filed")
	assert.True(t, got.Over)
	assert.Equal(t, d("2026-04-30"), got.Deadline)
	assert.Equal(t, int64(1900), got.VATMinor)

	st.ossFiled = []vatreturn.OSSFiling{{Start: d("2026-01-01"), End: d("2026-03-31")}}
	got, err = svc.DueOSS(ctx(), d("2026-05-10"))
	require.NoError(t, err)
	assert.Equal(t, d("2026-04-01"), got.Start, "with Q1 filed, the running quarter")
	assert.False(t, got.Over)
}
