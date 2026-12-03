package recognize

import (
	"testing"
)

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]Amount{"12.50": 1250, "-12,5": -1250, "1000": 100000, "0.01": 1, ".5": 50, "+3": 300, "1000000000": maxAmount} {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "1.234", "abc", "1.2.3", "--1", "1000000000.01", "-"} {
		if _, err := ParseAmount(in); err == nil {
			t.Errorf("ParseAmount(%q) accepted", in)
		}
	}
}

func TestAmountString(t *testing.T) {
	for a, want := range map[Amount]string{1250: "12.5", -300: "-3.0", 1: "0.01", 0: "0.0", 123456: "1234.56"} {
		if got := a.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", a, got, want)
		}
	}
}
