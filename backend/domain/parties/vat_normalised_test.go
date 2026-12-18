package parties_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/parties"
)

// One VAT number written two ways (spaces, dots, lower case) is one
// party's: dedupe links on it, and it is no conflict.
func TestMatchExisting_aVATNumberWrittenAnotherWayLinks(t *testing.T) {
	stored := []parties.Party{{ID: "s-1", Keys: parties.Keys{Name: "Example Shop B.V.", VATNumber: "NL123456789B01"}}}

	ms := parties.MatchExisting(parties.Supplier, []parties.Candidate{{Keys: parties.Keys{Name: "Example Shop", VATNumber: "nl 1234.56.789.b01"}}}, stored)

	require.Len(t, ms, 1)
	assert.Equal(t, "s-1", ms[0].ID)
}
