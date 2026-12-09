package vatreturn_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestFilingDeadline_is_the_last_day_of_the_next_month(t *testing.T) {
	assert.Equal(t, ymd(2026, 4, 30), vatreturn.FilingDeadline(ymd(2026, 3, 31)), "Q1")
	assert.Equal(t, ymd(2027, 1, 31), vatreturn.FilingDeadline(ymd(2026, 12, 31)), "Q4 rolls into the next year")
	assert.Equal(t, ymd(2026, 2, 28), vatreturn.FilingDeadline(ymd(2026, 1, 31)), "a monthly return for January")
	assert.Equal(t, ymd(2028, 2, 29), vatreturn.FilingDeadline(ymd(2028, 1, 31)), "leap year")
}

func TestToActOn(t *testing.T) {
	filed := &vatreturn.Filing{}
	q1 := vatreturn.Period{ID: "q1", Start: ymd(2026, 1, 1), End: ymd(2026, 3, 31)}
	q2 := vatreturn.Period{ID: "q2", Start: ymd(2026, 4, 1), End: ymd(2026, 6, 30)}
	q3 := vatreturn.Period{ID: "q3", Start: ymd(2026, 7, 1), End: ymd(2026, 9, 30)}

	t.Run("the oldest ended period not filed comes first", func(t *testing.T) {
		got := vatreturn.ToActOn([]vatreturn.Period{q1, q2, q3}, ymd(2026, 8, 10))
		assert.Equal(t, "q1", got.ID)
	})
	t.Run("with everything ended filed, the running period", func(t *testing.T) {
		f1, f2 := q1, q2
		f1.Filed, f2.Filed = filed, filed
		got := vatreturn.ToActOn([]vatreturn.Period{f1, f2, q3}, ymd(2026, 8, 10))
		assert.Equal(t, "q3", got.ID)
	})
	t.Run("the period's last day still counts as running", func(t *testing.T) {
		got := vatreturn.ToActOn([]vatreturn.Period{q3}, ymd(2026, 9, 30))
		assert.Equal(t, "q3", got.ID)
	})
	t.Run("no periods, nothing", func(t *testing.T) {
		assert.Nil(t, vatreturn.ToActOn(nil, ymd(2026, 8, 10)))
	})
}
