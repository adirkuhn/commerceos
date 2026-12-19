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

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/docread"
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

// Files is the file storage the documents' files are in.
type Files interface {
	Get(ctx context.Context, url string) (io.ReadCloser, error)
}

// Deps are the Reader's collaborators. OCR and AI may be nil.
type Deps struct {
	DB           *gorm.DB
	Documents    incoming.Repository
	Recognitions incoming.RecognitionLocker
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
type Reader struct {
	d    Deps
	docs *docread.Reader
}

func NewReader(d Deps) *Reader {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Reader{d: d, docs: docread.NewReader(docread.Deps{TextLayer: d.TextLayer, OCR: d.OCR, AI: d.AI})}
}

// reading is what came out of a file.
type reading struct {
	e      recognize.Extraction
	source string
	// aiLines and aiName tell what the AI read (proposalInput).
	aiLines, aiName bool
	// askedAI is set when the AI connection was asked (the AI read taken
	// for it is kept, else given back).
	askedAI bool
	// status and code are set when nothing could be read.
	status incoming.ReadStatus
	code   string
}

// Read reads a draft's file when its reading is pending (or it never had
// one) and fills the draft in. It returns an error only when trying again
// may work: a file that cannot be read is recorded as such.
//
// The AI connection is asked outside any transaction, so one of the
// document's AI reads is taken first, under the recognition's lock, and
// given back when the AI was not asked: two readers at once never ask it
// more than incoming.MaxAIReads times in all. Each reading ends only its
// own reservation. A reservation a crashed reader left is given back by a
// later reading, once older than incoming.AIReadReservationTimeout; the AI
// is given less time than that (incoming.AIReadTimeout), counted from the
// reservation: a file slow to read takes from the AI's time, and once it
// is up the AI is not asked. So no reservation is taken as stale while
// its reader may still ask the AI.
func (r *Reader) Read(ctx context.Context, documentID string) error {
	var (
		att  incoming.Attachment
		kind incoming.Kind
		self recognize.Self
		// known are the shop's suppliers, to tell a supplier name nothing
		// backs (docread.Unidentified) before the AI may be asked.
		known []suppliersDomain.Supplier
		skip  bool
		// reserved is set when one of the document's AI reads was taken
		// for this reading (incoming.MaxAIReads), as reservation.
		reserved    bool
		reservation = uuid.NewString()
		// aiUntil is when this reading's time for the AI is up: zero
		// when it may not ask the AI.
		aiUntil time.Time
	)
	err := tenant.WithTenant(ctx, r.d.DB, func(ctx context.Context) error {
		d, rec, err := r.lock(ctx, documentID)
		if err != nil {
			return err
		}
		if d == nil || rec.Status != incoming.ReadPending {
			skip = true
			return nil
		}
		kind = d.Kind
		a, ok := readable(d.Attachments)
		if !ok {
			skip = true
			return r.finish(ctx, d, rec, reading{status: incoming.ReadUnreadable, code: CodeNoFile}, proposalInput{})
		}
		att = a
		if self, err = r.self(ctx); err != nil {
			return err
		}
		if known, err = r.d.Suppliers.List(ctx); err != nil {
			return err
		}
		now := r.d.Now().UTC()
		if reserved = rec.ReserveAIRead(reservation, now); reserved {
			aiUntil = now.Add(incoming.AIReadTimeout)
			return r.d.Recognitions.SaveRecognition(ctx, rec)
		}
		return nil
	})
	if err != nil || skip {
		return err
	}

	rd := r.readFile(ctx, att, kind, self, known, aiUntil)
	release := reserved && !rd.askedAI

	err = tenant.WithTenant(ctx, r.d.DB, func(ctx context.Context) error {
		d, rec, err := r.lock(ctx, documentID)
		if err != nil || d == nil {
			return err
		}
		if reserved {
			endReservation(rec, reservation, release)
		}
		if rec.Status != incoming.ReadPending {
			if reserved {
				return r.d.Recognitions.SaveRecognition(ctx, rec)
			}
			return nil
		}
		in, err := r.context(ctx, *d, rd, self)
		if err != nil {
			return err
		}
		return r.finish(ctx, d, rec, rd, in)
	})
	if err != nil && reserved {
		r.endReservation(ctx, documentID, reservation, release)
	}
	return err
}

// endReservation ends the reservation of an AI read: given back when the
// AI was not asked (release), else kept.
func endReservation(rec *incoming.Recognition, id string, release bool) {
	if release {
		rec.ReleaseAIRead(id)
	} else {
		rec.KeepAIRead(id)
	}
}

// endReservation ends the AI read reserved for a reading that failed
// before it was recorded: given back when the AI was not asked, so trying
// again may still ask it, else kept. Should this fail too, a later reading
// gives the reservation back once it is stale.
func (r *Reader) endReservation(ctx context.Context, documentID, id string, release bool) {
	err := tenant.WithTenant(ctx, r.d.DB, func(ctx context.Context) error {
		d, rec, err := r.lock(ctx, documentID)
		if err != nil || d == nil {
			return err
		}
		endReservation(rec, id, release)
		return r.d.Recognitions.SaveRecognition(ctx, rec)
	})
	if err != nil {
		log.Printf("incomingread: document %s: end the AI read's reservation: %v", documentID, err)
	}
}

// lock returns the draft and its recognition, locked until the
// transaction ends; a nil document when it is gone or no longer a draft.
func (r *Reader) lock(ctx context.Context, id string) (*incoming.Document, *incoming.Recognition, error) {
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
	rec, err := r.d.Recognitions.LockRecognition(ctx, *d, r.d.Now().UTC())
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
	if err != nil {
		return recognize.Self{}, err
	}
	return docread.Self(c), nil
}

// readFile reads one file; it never fails, a reading that did not work
// says so in its status. The AI may be asked until aiUntil (zero: not at
// all).
func (r *Reader) readFile(ctx context.Context, att incoming.Attachment, kind incoming.Kind, self recognize.Self, known []suppliersDomain.Supplier, aiUntil time.Time) reading {
	data, err := r.fetch(ctx, att.URL)
	if err != nil {
		log.Printf("incomingread: get file: %v", err)
		return reading{status: incoming.ReadFailed, code: CodeFileUnavailable}
	}
	f := docread.File{Ref: att.ID, Name: att.FileName, ContentType: incoming.BaseType(att.ContentType), Data: data}
	e, err := r.docs.Read(ctx, f, self, r.d.Now().UTC())
	if err != nil {
		return unread(err)
	}
	rd := reading{e: e, source: string(e.Source)}
	if e.Source == recognize.SourceEInvoice {
		return rd
	}
	unidentified := kind.Payable() && docread.Unidentified(rd.e.Supplier, known, self)
	wantsAI := !rd.e.Good() || len(rd.e.Lines) == 0 && kind.Payable() || unidentified
	// aiTime is what is left of the reading's time for the AI.
	aiTime := aiUntil.Sub(r.d.Now().UTC())
	mayAskAI := !aiUntil.IsZero() && aiTime > 0
	switch {
	case wantsAI && aiUntil.IsZero():
		log.Printf("incomingread: file %s: asked the AI model %d times already, not again", att.ID, incoming.MaxAIReads)
	case wantsAI && !mayAskAI:
		log.Printf("incomingread: file %s: took too long to read to ask the AI model still", att.ID)
	}
	switch {
	case !mayAskAI:
	case !rd.e.Good() || len(rd.e.Lines) == 0 && kind.Payable():
		r.askAI(ctx, aiTime, f, &rd, unidentified, false)
	case unidentified:
		// The rules read the rest well: the AI only names the supplier.
		r.askAI(ctx, aiTime, f, &rd, true, true)
	}
	if empty(rd.e) {
		rd.status, rd.code = incoming.ReadUnreadable, CodeNothingRead
	}
	return rd
}

// unread is the reading of a file that could not be read.
func unread(err error) reading {
	switch {
	case errors.Is(err, docread.ErrNotAnEInvoice):
		return reading{status: incoming.ReadUnreadable, code: CodeNotAnEInvoice}
	case errors.Is(err, docread.ErrOCRFailed):
		return reading{status: incoming.ReadFailed, code: CodeOCRFailed}
	}
	return reading{status: incoming.ReadUnreadable, code: CodeNeedsOCR}
}

func (r *Reader) fetch(ctx context.Context, url string) ([]byte, error) {
	rc, err := r.d.Files.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, incoming.MaxFileBytes+1))
}

// askAI lets the shop's AI connection read the lines when the rules found
// none (unless it is asked for the supplier only), and the supplier name
// when they found none or an unbacked one. A failing model changes nothing
// (docread logs it). It is given aiTime, what is left of
// incoming.AIReadTimeout from the reading's reservation: less than the
// reservation stands.
func (r *Reader) askAI(ctx context.Context, aiTime time.Duration, f docread.File, rd *reading, unidentified, supplierOnly bool) {
	ctx, cancel := context.WithTimeout(ctx, aiTime)
	defer cancel()
	res, err := r.docs.AskAI(ctx, f, rd.e.Text, supplierOnly)
	// Without a connection nothing was sent; a model that failed was
	// still asked.
	rd.askedAI = !errors.Is(err, docread.ErrNoAI)
	if err != nil {
		return
	}
	if !supplierOnly && len(rd.e.Lines) == 0 && len(res.LineItems) > 0 {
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
		rd.aiLines = true
	}
	rd.aiName = docread.TakeName(&rd.e, res.SupplierName, unidentified)
	if rd.aiLines || rd.aiName {
		rd.source = string(recognize.SourceAI)
	}
}

func empty(e recognize.Extraction) bool {
	return !e.TotalInclTax.Found && !e.Date.Found && !e.Reference.Found && len(e.Lines) == 0 && len(e.VAT) == 0 && e.Supplier == (recognize.Supplier{})
}

// context gathers what proposing needs: the supplier matched by what was
// read (else the document's), its memory, the VAT codes and language.
func (r *Reader) context(ctx context.Context, d incoming.Document, rd reading, self recognize.Self) (proposalInput, error) {
	in := proposalInput{kind: d.Kind, docDate: d.DocumentDate, aiLines: rd.aiLines, aiName: rd.aiName}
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
	in.supplier, in.matchedBy = docread.MatchSupplier(rd.e.Supplier, all, self)
	if in.supplier == nil && d.SupplierID != nil {
		if i := slices.IndexFunc(all, func(s suppliersDomain.Supplier) bool { return s.ID == *d.SupplierID }); i >= 0 {
			in.supplier = &all[i]
		}
	}
	if in.supplier != nil && d.Kind.Payable() {
		kind := d.Kind
		if read, ok := kindRead(rd.e); ok {
			kind = read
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
		log.Printf("incomingread: document %s: filled %v, the user's %v", d.ID, fields, rec.Touched)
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
		eventrecord.Data{"status": string(rec.Status), "source": rec.Source, "filled": filled, "ai_reads": rec.AIReads})
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
