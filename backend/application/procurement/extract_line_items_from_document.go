package procurement

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/docread"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

// extractedDocumentInfo is extractLineItemsFromDocument's result --
// SuggestedSupplierName/SuggestedCurrencyCode are always empty for the
// deterministic CSV/XLSX path (a spreadsheet has no letterhead or printed
// currency code to find) and only populated for the PDF path, where
// SuggestedCurrencyCode comes from a cheap deterministic regex pass over
// the extracted text (see DetectCurrencyCode) and SuggestedSupplierName
// from the document reader or the AI parser.
type extractedDocumentInfo struct {
	LineItems             []procurementDomain.ExtractedLineItem
	SuggestedSupplierName string
	SuggestedCurrencyCode string
}

// shopParties are who a document may be from and to: the shop's suppliers
// and its own company. The zero value knows neither.
type shopParties struct {
	self      recognize.Self
	suppliers []suppliersDomain.Supplier
}

// extractLineItemsFromDocument is the parse dispatch shared by
// RunDocumentParsingJobUseCase (PO documents) and
// RunReceivingParsingJobUseCase (supplier invoices): a CSV/XLSX is parsed
// as it is; anything else is read as incoming documents are (docread), and
// the rules' lines are taken when they are sure of all of them and they add
// up. Otherwise the tenant's AI parser reads it; without one, or when it
// fails, lines the rules are not sure of are still better than nothing.
func extractLineItemsFromDocument(ctx context.Context, docs *docread.Reader, parties shopParties, f docread.File) (extractedDocumentInfo, error) {
	if IsStructuredDocument(f.ContentType, f.Name) {
		items, err := ParseStructuredDocument(f.ContentType, f.Name, f.Data)
		if err != nil {
			return extractedDocumentInfo{}, err
		}
		return extractedDocumentInfo{LineItems: items}, nil
	}

	f.ContentType = documentType(f)
	read, err := docs.Read(ctx, f, parties.self, time.Now().UTC())
	if err != nil {
		return extractedDocumentInfo{}, fmt.Errorf("%w: %w", procurementDomain.ErrPDFHasNoExtractableText, err)
	}
	if read.Source != recognize.SourceEInvoice && strings.TrimSpace(read.Text) == "" {
		return extractedDocumentInfo{}, procurementDomain.ErrPDFHasNoExtractableText
	}
	out := extractedDocumentInfo{SuggestedCurrencyCode: currencyOf(read)}
	items, sure := recognizedLineItems(read)
	if len(items) > 0 && sure {
		out.LineItems, out.SuggestedSupplierName = items, parties.supplierName(read, "")
		return out, nil
	}

	result, err := docs.AskAI(ctx, f, read.Text, false)
	if len(result.LineItems) > 0 {
		items = result.LineItems
	}
	if len(items) > 0 {
		out.LineItems, out.SuggestedSupplierName = items, parties.supplierName(read, result.SupplierName)
		return out, nil
	}
	switch {
	case errors.Is(err, docread.ErrNoAI):
		return extractedDocumentInfo{}, procurementDomain.ErrAIParsingNotConfigured
	case err != nil:
		return extractedDocumentInfo{}, err
	}
	// A supplier name without lines is a valid answer of a model, but no
	// document to make an order of.
	return extractedDocumentInfo{}, procurementDomain.ErrNoLineItemsExtracted
}

// documentType is a file's content type; a PDF is known by its name too, as
// browsers do not always tell.
func documentType(f docread.File) string {
	if strings.HasSuffix(strings.ToLower(f.Name), ".pdf") {
		return "application/pdf"
	}
	base, _, _ := strings.Cut(f.ContentType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// currencyOf is the currency printed on a document, or an e-invoice's.
func currencyOf(read recognize.Extraction) string {
	if read.Source == recognize.SourceEInvoice {
		return strings.ToUpper(read.Currency.V)
	}
	code, _ := DetectCurrencyCode(read.Text)
	return code
}

// supplierName is the name to suggest for a document's supplier: that of a
// supplier of the shop it is certainly from, else the one read, or the AI's
// (docread.TakeName). When only the AI's is a supplier of the shop, that.
func (p shopParties) supplierName(read recognize.Extraction, fromAI string) string {
	known, by := docread.MatchSupplier(read.Supplier, p.suppliers, p.self)
	if known != nil && by.Confidence() == recognize.Certain {
		return known.Name
	}
	docread.TakeName(&read, fromAI, false)
	if known == nil {
		if s, _ := docread.MatchSupplier(recognize.Supplier{Name: fromAI}, p.suppliers, p.self); s != nil {
			return s.Name
		}
	}
	return read.Supplier.Name
}

// recognizedLineItems turns the lines the rules read into line items at
// their cost excl. VAT; sure only when every line's quantity and price
// were read with certainty, the quantities are whole and the lines add up
// to the total (the rules keep lines only then).
func recognizedLineItems(e recognize.Extraction) ([]procurementDomain.ExtractedLineItem, bool) {
	sure := e.Good() && (!e.PricesInclTax.Found || e.PricesInclTax.Confidence == recognize.Certain)
	out := make([]procurementDomain.ExtractedLineItem, 0, len(e.Lines))
	for _, l := range e.Lines {
		qty := 1.0
		if l.Quantity.Found {
			q, err := strconv.ParseFloat(strings.ReplaceAll(l.Quantity.V, ",", "."), 64)
			if err != nil || q <= 0 {
				sure = false
				continue
			}
			qty = q
			if l.Quantity.Confidence != recognize.Certain {
				sure = false
			}
		} else {
			sure = false
		}
		if qty != math.Trunc(qty) {
			sure = false
		}
		var unit float64
		switch {
		case l.Price.Found:
			unit = float64(l.Price.V)
			if l.Price.Confidence != recognize.Certain {
				sure = false
			}
		case l.Total.Found:
			unit = float64(l.Total.V) / qty
			if l.Total.Confidence != recognize.Certain {
				sure = false
			}
		default:
			sure = false
			continue
		}
		if e.PricesInclTax.Found && e.PricesInclTax.V {
			rate, err := strconv.ParseFloat(l.TaxRate.V, 64)
			if !l.TaxRate.Found || err != nil {
				sure = false
			} else {
				unit = unit * 100 / (100 + rate)
			}
		}
		typ := procurementDomain.LineItemTypeProduct
		if unit < 0 {
			typ, unit = procurementDomain.LineItemTypeDiscount, -unit
		}
		out = append(out, procurementDomain.ExtractedLineItem{
			RawDescription: strings.TrimSpace(l.Description), Quantity: int64(math.Round(qty)),
			UnitCostMinorUnits: int64(math.Round(unit)), LineType: typ,
		})
	}
	return out, sure
}
