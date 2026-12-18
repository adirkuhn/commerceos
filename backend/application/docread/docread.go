// Package docread is how the app reads a supplier's document, whatever it is
// read for (an incoming document, a purchase order, a delivery's invoice):
// an e-invoice is taken as it is; a PDF, scan or photo is read by the OCR
// service, or from a PDF's text layer without one; the rules of
// domain/recognize make a reading of the text; and the shop's own AI
// connection may be asked when they are unsure.
package docread

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
)

// Why a file could not be read.
var (
	ErrNotAnEInvoice = errors.New("docread: the XML is no e-invoice")
	// ErrNeedsOCR means a scan or photo without an OCR service to read it.
	ErrNeedsOCR  = errors.New("docread: no text to read without OCR")
	ErrOCRFailed = errors.New("docread: OCR failed")
	// ErrNoAI means the shop has no AI connection.
	ErrNoAI = errors.New("docread: no AI connection")
)

// ocrTimeout bounds reading one file with OCR: a scan of many pages takes
// a while, a service that hangs must not hold the reading forever.
const ocrTimeout = 3 * time.Minute

// Deps are the Reader's collaborators. Each may be nil.
type Deps struct {
	TextLayer procurementDomain.PDFTextExtractor
	OCR       ocr.Service
	AI        procurementDomain.AIParserResolver
}

// Reader reads documents.
type Reader struct{ d Deps }

func NewReader(d Deps) *Reader { return &Reader{d: d} }

// File is a document as stored.
type File struct {
	// Ref names the file in the log; its name and content are not logged.
	Ref         string
	Name        string
	ContentType string
	Data        []byte
}

// Read reads a file for the shop whose own company is self. Its Text is the
// text the values come from, to give to the AI; an e-invoice has none.
func (r *Reader) Read(ctx context.Context, f File, self recognize.Self, today time.Time) (recognize.Extraction, error) {
	if f.ContentType == "application/xml" || f.ContentType == "text/xml" {
		e, err := recognize.ParseEInvoice(f.Data)
		if err != nil {
			return recognize.Extraction{}, fmt.Errorf("%w: %w", ErrNotAnEInvoice, err)
		}
		return e, nil
	}
	if e, ok, err := r.withOCR(ctx, f, self, today); ok || err != nil {
		return e, err
	}
	return r.locally(f, self, today)
}

// withOCR reads through the OCR service: false when there is none or it
// could not, so the file is read here as far as it can be.
func (r *Reader) withOCR(ctx context.Context, f File, self recognize.Self, today time.Time) (recognize.Extraction, bool, error) {
	if r.d.OCR == nil {
		return recognize.Extraction{}, false, nil
	}
	octx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()
	t, err := r.d.OCR.Read(octx, ocr.File{Name: f.Name, ContentType: f.ContentType, Data: f.Data})
	if errors.Is(err, ocr.ErrUnavailable) {
		return recognize.Extraction{}, false, nil
	}
	if err != nil {
		log.Printf("docread: ocr: file %s: %v", f.Ref, err)
		if f.ContentType != "application/pdf" {
			return recognize.Extraction{}, false, ErrOCRFailed
		}
		return recognize.Extraction{}, false, nil
	}
	for _, a := range t.Embedded {
		if e, err := recognize.ParseEInvoice(a.Data); err == nil {
			return e, true, nil
		}
	}
	texts := []string{t.Text}
	for _, a := range t.Alternatives {
		texts = append(texts, a.Text)
	}
	e := recognize.ReadReadings(texts, today, self)
	e.Source = recognize.SourceOCR
	if t.Method == "text" {
		e.Source = recognize.SourceText
	}
	return e, true, nil
}

// locally reads a PDF's text layer; a scan or photo needs the OCR service.
func (r *Reader) locally(f File, self recognize.Self, today time.Time) (recognize.Extraction, error) {
	if f.ContentType != "application/pdf" || r.d.TextLayer == nil {
		return recognize.Extraction{}, ErrNeedsOCR
	}
	text, err := r.d.TextLayer.ExtractText(f.Data)
	if err != nil {
		return recognize.Extraction{}, fmt.Errorf("%w: %w", ErrNeedsOCR, err)
	}
	if strings.TrimSpace(text) == "" {
		return recognize.Extraction{}, ErrNeedsOCR
	}
	return recognize.ReadReadings([]string{text}, today, self), nil
}

// AskAI has the shop's AI connection read a file, of which text is what was
// read; supplierOnly asks for the supplier's name only, no lines. Only a shop
// that set up a connection has its file sent to it; without one it returns
// ErrNoAI. What came of it is logged, without any content.
func (r *Reader) AskAI(ctx context.Context, f File, text string, supplierOnly bool) (procurementDomain.DocumentExtractionResult, error) {
	var none procurementDomain.DocumentExtractionResult
	if r.d.AI == nil {
		return none, ErrNoAI
	}
	parser, err := r.d.AI.Resolve(ctx)
	if err != nil {
		log.Printf("docread: ai: file %s: connection: %v", f.Ref, err)
		return none, fmt.Errorf("docread: ai connection: %w", err)
	}
	if parser == nil {
		log.Printf("docread: ai: file %s: no AI connection set up", f.Ref)
		return none, ErrNoAI
	}
	res, err := parser.ExtractLineItems(ctx, procurementDomain.DocumentInput{FileName: f.Name, ContentType: f.ContentType, Data: f.Data, ExtractedText: text, SupplierOnly: supplierOnly})
	if err != nil {
		log.Printf("docread: ai: file %s: %v", f.Ref, err)
		return none, fmt.Errorf("docread: ai: %w", err)
	}
	log.Printf("docread: ai: file %s: read %d lines, supplier name %t", f.Ref, len(res.LineItems), res.SupplierName != "")
	return res, nil
}
