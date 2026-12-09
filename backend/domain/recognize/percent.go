package recognize

import (
	"math"
	"strconv"
	"strings"
)

// hundredths reads a percentage such as "21", "21.00" or "9,5" in
// hundredths of a percent (basis points).
func hundredths(s string) (int64, bool) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%")), ",", "."), 64)
	if err != nil || f < 0 || f > 100 {
		return 0, false
	}
	return int64(math.Round(f * 100)), true
}
