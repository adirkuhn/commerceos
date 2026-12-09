package bank_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/bank"
)

func TestNormalizeIBAN(t *testing.T) {
	assert.Equal(t, "NL91ABNA0417164300", bank.NormalizeIBAN(" nl91 abna.0417-1643 00 "))
	assert.Equal(t, "", bank.NormalizeIBAN("  "))
}

func TestValidIBAN(t *testing.T) {
	assert.True(t, bank.ValidIBAN("NL91ABNA0417164300"))
	assert.True(t, bank.ValidIBAN("DE89370400440532013000"))
	assert.False(t, bank.ValidIBAN("NL92ABNA0417164300"), "wrong checksum")
	assert.False(t, bank.ValidIBAN("NL91ABNA"), "too short")
	assert.False(t, bank.ValidIBAN("nl91abna0417164300"), "not normalized")
}

func TestNormalizeBIC(t *testing.T) {
	assert.Equal(t, "ABNANL2A", bank.NormalizeBIC(" abna nl2a "))
}

func TestValidBIC(t *testing.T) {
	assert.True(t, bank.ValidBIC("ABNANL2A"))
	assert.True(t, bank.ValidBIC("DEUTDEFF500"))
	assert.False(t, bank.ValidBIC("ABNA"))
	assert.False(t, bank.ValidBIC("ABNANL2A5"), "9 characters")
	assert.False(t, bank.ValidBIC("ABNA@L2A"))
}
