package bankfeed_test

import (
	"errors"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{
		"250.00": 25000, "-25.5": -2550, "9.1": 910, "0.2": 20, "-22.270": -2227, "+3": 300, " 1.05 ": 105, "-0.01": -1, "1000000": 100000000,
	} {
		got, err := bankfeed.ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "x", "1.005", "1e3", "--1", "1.-5", ".5", "1,00", "99999999999999"} {
		if _, err := bankfeed.ParseAmount(in); !errors.Is(err, bankfeed.ErrAmount) {
			t.Errorf("ParseAmount(%q) error = %v, want ErrAmount", in, err)
		}
	}
}

func TestDateOf(t *testing.T) {
	got := bankfeed.DateOf(time.Date(2026, 11, 3, 23, 59, 0, 0, time.UTC))
	if !got.Equal(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("DateOf() = %v", got)
	}
}

func TestCompactSpaces(t *testing.T) {
	if got := bankfeed.CompactSpaces("  Invoice  2026-0001\n thanks "); got != "Invoice 2026-0001 thanks" {
		t.Errorf("CompactSpaces() = %q", got)
	}
}
