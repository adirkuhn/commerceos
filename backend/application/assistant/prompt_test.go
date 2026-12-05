package assistant

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSystemPrompt_coversTheProposalFlows(t *testing.T) {
	p := systemPrompt(time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))

	for _, want := range []string{
		"propose_customer", // a customer the shop doesn't have yet
		"propose_invoice",  // only after the user chose to skip the quote
		"propose_draft_update",
		"ask_user", // invoice: quote first, or skip to the invoice
		"fatura", "factuur",
		"Saturday 5 December 2026",
	} {
		assert.Contains(t, p, want)
	}
	assert.NotContains(t, p, "Any other change isn't available")
}
