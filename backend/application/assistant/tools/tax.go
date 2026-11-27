package tools

import (
	"context"
	"encoding/json"

	"github.com/adirkuhn/commerceos/domain/assistant"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type vatCodeLister interface {
	Execute(ctx context.Context) ([]vat.Code, error)
}

// ListTaxRatesTool lists the shop's sales VAT codes: what products and
// document lines are sold at, and which one is the default.
type ListTaxRatesTool struct {
	codes vatCodeLister
}

func NewListTaxRatesTool(codes vatCodeLister) *ListTaxRatesTool {
	return &ListTaxRatesTool{codes: codes}
}

func (t *ListTaxRatesTool) Definition() assistant.ToolDefinition {
	return assistant.ToolDefinition{
		Name: "list_tax_rates",
		Description: "List the shop's sales VAT codes with their rate -- which one is the default a product without its own is sold at. " +
			"Whether prices include tax is in get_tenant_settings.",
		Parameters: object(map[string]any{}),
	}
}

type vatCodeView struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	RatePercent float64 `json:"rate_percent"`
	IsDefault   bool    `json:"is_default"`
}

func (t *ListTaxRatesTool) Call(ctx context.Context, _ json.RawMessage) (string, error) {
	codes, err := t.codes.Execute(ctx)
	if err != nil {
		return "", err
	}
	out := []vatCodeView{}
	for _, c := range codes {
		if c.Kind != vat.Sales || !c.Active {
			continue
		}
		out = append(out, vatCodeView{ID: c.ID, Name: c.Name, RatePercent: float64(c.RateBasisPoints) / 100, IsDefault: c.IsDefault})
	}
	return toJSON(map[string]any{"vat_codes": out})
}
