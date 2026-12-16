package workflows_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestNewRuleSettings(t *testing.T) {
	s, err := workflows.NewRuleSettings(" Kassaverkoop ")
	require.NoError(t, err)
	assert.Equal(t, "Kassaverkoop", s.WalkInName)

	s, err = workflows.NewRuleSettings("")
	require.NoError(t, err)
	assert.Equal(t, "", s.WalkInName, "the standard name in the invoice's language")
}

func TestNewRuleSettings_Refused(t *testing.T) {
	for name, in := range map[string]string{"long name": strings.Repeat("x", 101), "two-line name": "a\nb"} {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.NewRuleSettings(in)
			assert.ErrorIs(t, err, workflows.ErrRuleWalkInNameInvalid)
		})
	}
}
