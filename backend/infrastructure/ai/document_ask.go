package ai

import procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"

// supplierOnlyPrompt asks for the issuing company's name only: a reading
// whose lines are already good needs no full extraction (#180).
const supplierOnlyPrompt = "Return only the name of the supplier company that issued this document (the letterhead/sender, not the addressee/buyer) -- empty string if there's no clear one. Do not extract line items."

// supplierOnlyJSONSchema is lineItemsJSONSchema without the lines.
var supplierOnlyJSONSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"supplier_name": map[string]any{"type": "string"},
	},
	"required":             []string{"supplier_name"},
	"additionalProperties": false,
}

// supplierOnlyMaxTokens caps a supplier-only reply: a name, not a table.
const supplierOnlyMaxTokens = 256

// documentAsk is what to send a model for doc: the full line extraction,
// or the supplier's name only. Every adapter asks through it, so the two
// asks are the same for all providers.
type documentAsk struct {
	prompt    string
	schema    map[string]any
	required  []string
	maxTokens int64
}

func askFor(doc procurementDomain.DocumentInput) documentAsk {
	if doc.SupplierOnly {
		return documentAsk{prompt: supplierOnlyPrompt, schema: supplierOnlyJSONSchema, required: []string{"supplier_name"}, maxTokens: supplierOnlyMaxTokens}
	}
	return documentAsk{prompt: extractLineItemsPrompt, schema: lineItemsJSONSchema, required: []string{"line_items", "supplier_name"}, maxTokens: 4096}
}
