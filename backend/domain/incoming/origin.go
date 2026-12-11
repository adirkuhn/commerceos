package incoming

// OriginReason is why a filled-in value was taken, when the file does not simply
// say so.
type OriginReason string

const (
	// ReasonSupplierMatch: details read are a supplier's of the shop
	// (Origin.Matched).
	ReasonSupplierMatch OriginReason = "supplier_match"
	// ReasonWords: words in the file tell (Origin.Words).
	ReasonWords OriginReason = "words"
	// ReasonPaymentTerm: the date and the supplier's payment term.
	ReasonPaymentTerm OriginReason = "payment_term"
	// ReasonTotals: the lines make the total incl. or excl. VAT.
	ReasonTotals OriginReason = "totals"
	// ReasonHeader: the header of the lines says incl. or excl. VAT.
	ReasonHeader OriginReason = "header"
	// ReasonReceipt: the prices of a till receipt include VAT.
	ReasonReceipt OriginReason = "receipt"
	// ReasonVATSummary: the file's VAT summary.
	ReasonVATSummary OriginReason = "vat_summary"
)

// Origin is where a filled-in field's value came from: what read it and
// why it was taken. It holds nothing of the file but the words that tell a
// kind of document.
type Origin struct {
	// Source is what read the value: e_invoice, text, ocr or ai; empty when
	// it is not from the file.
	Source string       `json:"source,omitempty"`
	Reason OriginReason `json:"reason,omitempty"`
	// Matched are the details of ReadSupplier that are the supplier's, such
	// as vat_number and iban.
	Matched []string `json:"matched,omitempty"`
	Words   []string `json:"words,omitempty"`
}

// MemorySource is what a line's category or VAT code came from when it was
// not the file.
type MemorySource string

const (
	// FromEarlier is the supplier's earlier document (LineOrigin.DocumentID).
	FromEarlier MemorySource = "earlier"
	// FromSupplier is the supplier's default category.
	FromSupplier MemorySource = "supplier"
)

// LineOrigin is where a filled-in line came from.
type LineOrigin struct {
	// Source is what read the line, as Origin.Source; empty for a line the
	// user changed.
	Source     string       `json:"source,omitempty"`
	Category   MemorySource `json:"category,omitempty"`
	VAT        MemorySource `json:"vat,omitempty"`
	DocumentID string       `json:"document_id,omitempty"`
}

// edited is what is left of lines' origins after the user's save.
func edited(origins []LineOrigin, before, after []Line) []LineOrigin {
	if len(before) != len(after) || len(origins) != len(after) {
		return nil
	}
	out := make([]LineOrigin, len(origins))
	for i, o := range origins {
		a, b := before[i], after[i]
		if !sameContent(a, b) {
			continue
		}
		if !eqPtr(a.LedgerAccountID, b.LedgerAccountID) {
			o.Category = ""
		}
		if !eqPtr(a.VATCodeID, b.VATCodeID) {
			o.VAT = ""
		}
		if o.Category == "" && o.VAT == "" {
			o.DocumentID = ""
		}
		out[i] = o
	}
	return out
}

func sameContent(a, b Line) bool {
	return a.Description == b.Description && a.QuantityMilli == b.QuantityMilli && a.UnitPriceMinor == b.UnitPriceMinor
}

func eqPtr(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
