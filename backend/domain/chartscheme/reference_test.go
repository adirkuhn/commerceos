package chartscheme

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// RGS numbers its sections and accounts with seven digits (a leading
// zero for the balance sheet), mutations after a dot; a number read as a
// number elsewhere loses that zero.
var rgsReference = regexp.MustCompile(`^\d{7}(\.\d+)?$`)

func TestDutchRGS_ReferencesOfSectionsAndAccountsHaveSevenDigits(t *testing.T) {
	items, err := read(schemes[0].file)
	require.NoError(t, err)
	extra, err := read(schemes[0].additions)
	require.NoError(t, err)
	items = append(items, extra...)
	var bad []string
	for _, it := range items {
		if it.Level >= 3 && !rgsReference.MatchString(it.Reference) {
			bad = append(bad, it.Code+" "+it.Reference)
		}
	}
	require.Empty(t, bad)
}
