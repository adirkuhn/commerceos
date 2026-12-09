package procurement

import (
	"context"
	"errors"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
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

// documentReaders are what reads an unstructured (PDF) supplier document:
// its text layer, the OCR service for a scan (nil or unavailable without
// one), and the tenant's AI connection.
type documentReaders struct {
	pdf procurementDomain.PDFTextExtractor
	ocr ocr.Service
	ai  procurementDomain.AIParserResolver
}

// extractLineItemsFromDocument is the parse dispatch shared by
// RunDocumentParsingJobUseCase (PO documents) and
// RunReceivingParsingJobUseCase (supplier invoices): a CSV/XLSX is parsed
// as it is; a PDF is read from its text layer, or by OCR when it has none
// (a scan), and the document reader's rules (domain/recognize) take its
// lines when they are sure of all of them and they add up. Otherwise the
// tenant's AI parser reads it, as before; without one, lines the rules
// are not sure of are still better than nothing.
func extractLineItemsFromDocument(
	ctx context.Context,
	readers documentReaders,
	contentType, fileName string,
	data []byte,
) (extractedDocumentInfo, error) {
	if IsStructuredDocument(contentType, fileName) {
		items, err := ParseStructuredDocument(contentType, fileName, data)
		if err != nil {
			return extractedDocumentInfo{}, err
		}
		return extractedDocumentInfo{LineItems: items}, nil
	}

	text, err := readers.pdf.ExtractText(data)
	if err != nil && readers.ocr == nil {
		return extractedDocumentInfo{}, err
	}
	texts := []string{text}
	if strings.TrimSpace(text) == "" && readers.ocr != nil {
		if t, oerr := readers.ocr.Read(ctx, ocr.File{Name: fileName, ContentType: contentType, Data: data}); oerr == nil {
			text, texts = t.Text, []string{t.Text}
			for _, a := range t.Alternatives {
				texts = append(texts, a.Text)
			}
		} else if !errors.Is(oerr, ocr.ErrUnavailable) {
			log.Printf("procurement: ocr: %v", oerr)
		}
	}
	if strings.TrimSpace(text) == "" {
		if err != nil {
			return extractedDocumentInfo{}, err
		}
		return extractedDocumentInfo{}, procurementDomain.ErrPDFHasNoExtractableText
	}
	currencyCode, _ := DetectCurrencyCode(text)
	read := recognize.ReadReadings(texts, time.Now().UTC(), recognize.Self{})
	items, sure := recognizedLineItems(read)
	fromRules := extractedDocumentInfo{LineItems: items, SuggestedSupplierName: read.Supplier.Name, SuggestedCurrencyCode: currencyCode}
	if len(items) > 0 && sure {
		return fromRules, nil
	}

	var aiParser procurementDomain.AIDocumentParser
	if readers.ai != nil {
		if aiParser, err = readers.ai.Resolve(ctx); err != nil {
			return extractedDocumentInfo{}, err
		}
	}
	if aiParser == nil {
		if len(items) > 0 {
			return fromRules, nil
		}
		return extractedDocumentInfo{}, procurementDomain.ErrAIParsingNotConfigured
	}
	result, err := aiParser.ExtractLineItems(ctx, procurementDomain.DocumentInput{
		FileName: fileName, ContentType: contentType, Data: data, ExtractedText: text,
	})
	if err != nil {
		if len(items) > 0 {
			log.Printf("procurement: ai parser failed, keeping the rules' lines: %v", err)
			return fromRules, nil
		}
		return extractedDocumentInfo{}, err
	}
	// A populated supplier_name with an empty line_items array is a valid
	// AI response shape (the schema requires both fields but doesn't
	// forbid an empty array) -- without this guard that silently "succeeds"
	// with a correct supplier suggestion and zero line items, same failure
	// mode ParseStructuredDocument already guards against for CSV/XLSX.
	if len(result.LineItems) == 0 {
		if len(items) > 0 {
			return fromRules, nil
		}
		return extractedDocumentInfo{}, procurementDomain.ErrNoLineItemsExtracted
	}
	return extractedDocumentInfo{
		LineItems: result.LineItems, SuggestedSupplierName: result.SupplierName, SuggestedCurrencyCode: currencyCode,
	}, nil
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
