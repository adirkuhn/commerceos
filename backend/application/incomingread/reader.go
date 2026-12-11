// Package incomingread reads the file of a draft incoming document and
// fills the draft in with what it finds: an e-invoice is taken as it is;
// a PDF is read from its text layer, a scan or photo by the OCR service
// when one is set up; the rules of domain/recognize make a reading of the
// text; and when they are unsure, the shop's own AI connection may help,
// only when the shop set one up. The supplier is matched among the shop's
// suppliers, and its earlier documents and payment term fill in what the
// file does not say. Nothing the user changed is ever filled in again.
package incomingread

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/ocr"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/domain/recognize"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Codes of a reading that did not work, kept on the recognition.
const (
	CodeNoFile          = "NO_READABLE_FILE"
	CodeNeedsOCR        = "NEEDS_OCR"
	CodeNotAnEInvoice   = "NOT_AN_E_INVOICE"
	CodeNothingRead     = "NOTHING_READ"
	CodeFileUnavailable = "FILE_UNAVAILABLE"
	CodeOCRFailed       = "OCR_FAILED"
)

// ocrTimeout bounds reading one file with OCR: a scan of many pages takes
// a while, a service that hangs must not hold the reading forever.
const ocrTimeout = 3 * time.Minute

// Files is the file storage the documents' files are in.
type Files interface {
	Get(ctx context.Context, url string) (io.ReadCloser, error)
}

// Deps are the Reader's collaborators. OCR and AI may be nil.
type Deps struct {
	DB           *gorm.DB
	Documents    incoming.Repository
	Recognitions incoming.RecognitionRepository
	Memory       incoming.MemoryRepository
	Suppliers    suppliersDomain.SupplierRepository
	VATCodes     vat.Repository
	Company      settingsDomain.CompanyProfileRepository
	Shop         settingsDomain.Repository
	Files        Files
	TextLayer    procurementDomain.PDFTextExtractor
	OCR          ocr.Service
	AI           procurementDomain.AIParserResolver
	Outbox       eventrecord.Enqueuer
	Now          func() time.Time
}

// Reader reads incoming documents' files.
type Reader struct{ d Deps }

func NewReader(d Deps) *Reader {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Reader{d: d}
}

// reading is what came out of a file.
type reading struct {
	e      recognize.Extraction
	source string
	// text is what the rules made most of, for the AI model.
	text string
	// status and code are set when nothing could be read.
	status incoming.ReadStatus
	code   string
}

// Read reads a draft's file when its reading is pending (or it never had
// one) and fills the draft in. It returns an error only when trying again
// may work: a file that cannot be read is recorded as such.
func (r *Reader) Read(ctx context.Context, documentID string) error {
	var (
		att  incoming.Attachment
		kind incoming.Kind
		self recognize.Self
		skip bool
	)
	err := tenant.WithTenant(ctx, r.d.DB, func(ctx context.Context) error {
		d, rec, err := r.load(ctx, documentID)
		if err != nil || d == nil || (rec != nil && rec.Status != incoming.ReadPending) {
			skip = d == nil || rec != nil && rec.Status != incoming.ReadPending
			return err
		}
		kind = d.Kind
		a, ok := readable(d.Attachments)
		if !ok {
			skip = true
			return r.finish(ctx, d, rec, reading{status: incoming.ReadUnreadable, code: CodeNoFile}, proposalInput{})
		}
		att = a
		self, err = r.self(ctx)
		return err
	})
	if err != nil || skip {
		return err
	}

	rd := r.readFile(ctx, att, kind, self)

	return tenant.WithTenant(ctx, r.d.DB, func(ctx context.Context) error {
		d, rec, err := r.load(ctx, documentID)
		if err != nil || d == nil {
			return err
		}
		if rec != nil && rec.Status != incoming.ReadPending {
			return nil
		}
		in, err := r.context(ctx, *d, rd, self)
		if err != nil {
			return err
		}
		return r.finish(ctx, d, rec, rd, in)
	})
}

// load returns the draft and its recognition; a nil document when it is
// gone or no longer a draft.
func (r *Reader) load(ctx context.Context, id string) (*incoming.Document, *incoming.Recognition, error) {
	d, err := r.d.Documents.Get(ctx, id)
	if errors.Is(err, incoming.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if d.Status != incoming.Draft {
		return nil, nil, nil
	}
	rec, err := r.d.Recognitions.GetRecognition(ctx, id)
	return d, rec, err
}

// readable picks the file to read: an e-invoice first, else the first PDF
// or image.
func readable(atts []incoming.Attachment) (incoming.Attachment, bool) {
	for _, want := range [][]string{{"application/xml", "text/xml"}, {"application/pdf", "image/png", "image/jpeg"}} {
		for _, a := range atts {
			if slices.Contains(want, incoming.BaseType(a.ContentType)) {
				return a, true
			}
		}
	}
	return incoming.Attachment{}, false
}

// self is the shop's own company, never the supplier of what it reads.
func (r *Reader) self(ctx context.Context) (recognize.Self, error) {
	c, err := r.d.Company.Get(ctx)
	if err != nil || c == nil {
		return recognize.Self{}, err
	}
	s := recognize.Self{
		Name: firstOf(c.LegalName, c.TradingName), Address1: strings.TrimSpace(c.Address.Street + " " + c.Address.HouseNumber),
		Zipcode: c.Address.PostalCode, VATNumber: c.VATNumber, KVK: c.ChamberOfCommerce, Email: c.Email, Website: c.Website,
	}
	if c.IBAN != "" {
		s.IBANs = []string{c.IBAN}
	}
	return s, nil
}

// readFile reads one file; it never fails, a reading that did not work
// says so in its status.
func (r *Reader) readFile(ctx context.Context, att incoming.Attachment, kind incoming.Kind, self recognize.Self) reading {
	data, err := r.fetch(ctx, att.URL)
	if err != nil {
		log.Printf("incomingread: get file: %v", err)
		return reading{status: incoming.ReadFailed, code: CodeFileUnavailable}
	}
	today := r.d.Now().UTC()
	ct := incoming.BaseType(att.ContentType)
	if ct == "application/xml" || ct == "text/xml" {
		e, err := recognize.ParseEInvoice(data)
		if err != nil {
			return reading{status: incoming.ReadUnreadable, code: CodeNotAnEInvoice}
		}
		return reading{e: e, source: string(recognize.SourceEInvoice)}
	}
	rd, ok := r.readWithOCR(ctx, att, ct, data, today, self)
	if !ok {
		rd = r.readLocally(ct, data, today, self)
	}
	if rd.status == "" && !rd.e.Good() || rd.status == "" && len(rd.e.Lines) == 0 && kind.Payable() {
		r.askAI(ctx, att, ct, data, &rd)
	}
	if rd.status == "" && empty(rd.e) {
		rd.status, rd.code = incoming.ReadUnreadable, CodeNothingRead
	}
	return rd
}

func (r *Reader) fetch(ctx context.Context, url string) ([]byte, error) {
	rc, err := r.d.Files.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, incoming.MaxFileBytes+1))
}

// readWithOCR reads through the OCR service: false when there is none or
// it could not, so the file is read here as far as it can be.
func (r *Reader) readWithOCR(ctx context.Context, att incoming.Attachment, ct string, data []byte, today time.Time, self recognize.Self) (reading, bool) {
	if r.d.OCR == nil {
		return reading{}, false
	}
	octx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()
	t, err := r.d.OCR.Read(octx, ocr.File{Name: att.FileName, ContentType: ct, Data: data})
	if err != nil {
		if !errors.Is(err, ocr.ErrUnavailable) {
			log.Printf("incomingread: ocr: %v", err)
		}
		if ct != "application/pdf" && !errors.Is(err, ocr.ErrUnavailable) {
			return reading{status: incoming.ReadFailed, code: CodeOCRFailed}, true
		}
		return reading{}, false
	}
	for _, f := range t.Embedded {
		if e, err := recognize.ParseEInvoice(f.Data); err == nil {
			return reading{e: e, source: string(recognize.SourceEInvoice)}, true
		}
	}
	texts := []string{t.Text}
	for _, a := range t.Alternatives {
		texts = append(texts, a.Text)
	}
	e := recognize.ReadReadings(texts, today, self)
	source := recognize.SourceOCR
	if t.Method == "text" {
		source = recognize.SourceText
	}
	e.Source = source
	return reading{e: e, source: string(source), text: e.Text}, true
}

// readLocally reads a PDF's text layer; a scan or photo needs the OCR
// service.
func (r *Reader) readLocally(ct string, data []byte, today time.Time, self recognize.Self) reading {
	if ct != "application/pdf" || r.d.TextLayer == nil {
		return reading{status: incoming.ReadUnreadable, code: CodeNeedsOCR}
	}
	text, err := r.d.TextLayer.ExtractText(data)
	if err != nil || strings.TrimSpace(text) == "" {
		return reading{status: incoming.ReadUnreadable, code: CodeNeedsOCR}
	}
	return reading{e: recognize.ParseTextFor(text, today, self), source: string(recognize.SourceText), text: text}
}

// askAI lets the shop's AI connection read the lines when the rules found
// none, and the supplier name when they found none or an unbacked one. Only
// a shop that set up a connection has its file sent to it; a failing model
// changes nothing. What came of it is logged, without the file's content.
func (r *Reader) askAI(ctx context.Context, att incoming.Attachment, ct string, data []byte, rd *reading) {
	if r.d.AI == nil {
		return
	}
	parser, err := r.d.AI.Resolve(ctx)
	if err != nil {
		log.Printf("incomingread: ai: attachment %s: connection: %v", att.ID, err)
		return
	}
	if parser == nil {
		log.Printf("incomingread: ai: attachment %s: no AI connection set up", att.ID)
		return
	}
	res, err := parser.ExtractLineItems(ctx, procurementDomain.DocumentInput{FileName: att.FileName, ContentType: ct, Data: data, ExtractedText: rd.text})
	if err != nil {
		log.Printf("incomingread: ai: attachment %s: %v", att.ID, err)
		return
	}
	used := false
	if len(rd.e.Lines) == 0 && len(res.LineItems) > 0 {
		for _, it := range res.LineItems {
			qty := it.Quantity
			if qty == 0 {
				qty = 1
			}
			unit := it.UnitCostMinorUnits
			if it.LineType.IsReduction() {
				unit = -unit
			}
			rd.e.Lines = append(rd.e.Lines, recognize.Line{
				Description: firstOf(it.RawDescription, it.RawSKU),
				Quantity:    recognize.Value[string]{V: fmt.Sprint(qty), Found: true, Confidence: recognize.Uncertain},
				Price:       recognize.Value[recognize.Amount]{V: recognize.Amount(unit), Found: true, Confidence: recognize.Uncertain},
			})
		}
		used = true
	}
	if name := strings.TrimSpace(res.SupplierName); name != "" && (rd.e.Supplier.Name == "" || rd.e.NameUnbacked) {
		rd.e.Supplier.Name, rd.e.NameUnbacked, used = name, true, true
		if rd.e.SupplierFound != recognize.Certain {
			rd.e.SupplierFound = recognize.Uncertain
		}
	}
	log.Printf("incomingread: ai: attachment %s: read %d lines, supplier name %t, used %t", att.ID, len(res.LineItems), res.SupplierName != "", used)
	if used {
		rd.source = string(recognize.SourceAI)
		rd.status = ""
	}
}

func empty(e recognize.Extraction) bool {
	return !e.TotalInclTax.Found && !e.Date.Found && !e.Reference.Found && len(e.Lines) == 0 && len(e.VAT) == 0 && e.Supplier == (recognize.Supplier{})
}

// context gathers what proposing needs: the supplier matched by what was
// read (else the document's), its memory, the VAT codes and language.
func (r *Reader) context(ctx context.Context, d incoming.Document, rd reading, self recognize.Self) (proposalInput, error) {
	in := proposalInput{kind: d.Kind, docDate: d.DocumentDate}
	if rd.status != "" {
		return in, nil
	}
	codes, err := r.d.VATCodes.List(ctx)
	if err != nil {
		return in, err
	}
	in.codes = codes
	if shop, err := r.d.Shop.Get(ctx); err == nil && shop != nil {
		in.language = shop.Language
	} else if err != nil {
		return in, err
	}
	if in.language == "" {
		in.language = locale.English
	}
	all, err := r.d.Suppliers.List(ctx)
	if err != nil {
		return in, err
	}
	byID := map[string]*suppliersDomain.Supplier{}
	cands := make([]recognize.Candidate, 0, len(all))
	for i, s := range all {
		byID[s.ID] = &all[i]
		if s.Status != suppliersDomain.SupplierStatusActive {
			continue
		}
		c := recognize.Candidate{ID: s.ID, Name: s.Name, VATNumber: s.Details.VATNumber, KVK: s.Details.KVKNumber}
		if s.Details.IBAN != "" {
			c.IBANs = []string{s.Details.IBAN}
		}
		if s.Email != "" {
			c.Emails = []string{s.Email}
		}
		cands = append(cands, c)
	}
	if c, by, ok := recognize.Match(rd.e.Supplier, cands, self); ok {
		in.supplier, in.matchedBy = byID[c.ID], by
	}
	if in.supplier == nil && d.SupplierID != nil {
		in.supplier = byID[*d.SupplierID]
	}
	if in.supplier != nil && d.Kind.Payable() {
		kind := d.Kind
		if rd.e.Kind.Found && (rd.e.Kind.V == recognize.KindPurchaseInvoice || rd.e.Kind.V == recognize.KindReceipt) {
			kind = incoming.Kind(rd.e.Kind.V)
		}
		if in.memory, err = r.d.Memory.Memory(ctx, in.supplier.ID, kind); err != nil {
			return in, err
		}
	}
	return in, nil
}

// finish fills the draft in and records the reading.
func (r *Reader) finish(ctx context.Context, d *incoming.Document, rec *incoming.Recognition, rd reading, in proposalInput) error {
	now := r.d.Now().UTC()
	if rec == nil {
		rec = incoming.NewRecognition(*d, now)
	}
	filled := 0
	if rd.status != "" {
		rec.Fail(rd.status, rd.code, now)
	} else {
		p := propose(rd.e, in)
		fields, err := rec.Apply(d, p.Proposal, now)
		if err != nil {
			return err
		}
		filled = len(fields)
		if len(fields) > 0 {
			if err := r.d.Documents.Update(ctx, d); err != nil {
				return err
			}
		}
		rec.Status, rec.Source, rec.ErrorCode = incoming.ReadDone, rd.source, ""
		rec.Supplier, rec.ReadTotalMinor = p.readSupplier, p.readTotal
		rec.MemoryDocumentID = nil
		if p.memorySource != "" && slices.Contains(fields, incoming.FieldCategories) {
			src := p.memorySource
			rec.MemoryDocumentID = &src
		}
	}
	rec.ReadAt, rec.UpdatedAt = &now, now
	if err := r.d.Recognitions.SaveRecognition(ctx, rec); err != nil {
		return err
	}
	return eventrecord.Record(ctx, r.d.Outbox, events.IncomingDocumentRead, d.ID,
		eventrecord.Data{"status": string(rec.Status), "source": rec.Source, "filled": filled})
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
