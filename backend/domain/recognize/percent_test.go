package recognize

import "testing"

func TestHundredths(t *testing.T) {
	for in, want := range map[string]int64{"21": 2100, "21.00": 2100, "9,5": 950, " 0 %": 0} {
		got, ok := hundredths(in)
		if !ok || got != want {
			t.Errorf("hundredths(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "101", "-1"} {
		if _, ok := hundredths(in); ok {
			t.Errorf("hundredths(%q) accepted", in)
		}
	}
}
