package oms_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestNormalizeChannelReference(t *testing.T) {
	assert.Equal(t, "SHELF-A3", omsDomain.NormalizeChannelReference("  SHELF-A3 "))
	assert.Equal(t, "", omsDomain.NormalizeChannelReference("   "))

	long := strings.Repeat("é", omsDomain.MaxChannelReference+5)
	got := omsDomain.NormalizeChannelReference(long)
	assert.Equal(t, omsDomain.MaxChannelReference, utf8.RuneCountInString(got), "cut by characters, not bytes")
}
