package incoming

import (
	"context"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// readingService is the service's reading half; a handler without it
// shows no readings.
type readingService interface {
	Recognition(ctx context.Context, id string) (*incoming.Recognition, error)
	ReadAgain(ctx context.Context, id string) (*incoming.Recognition, error)
	SupplierFromReading(ctx context.Context, id string) (*incoming.Document, error)
	Hints(ctx context.Context, supplierID string, kind incoming.Kind) (*appincoming.SupplierHints, error)
}

func (h *Handler) ReadIncomingDocumentAgain(c *gin.Context, id string) {
	rec, err := h.svc.ReadAgain(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genincoming.ReadingResponse{Data: readingOut(*rec)})
}

func (h *Handler) CreateSupplierFromReading(c *gin.Context, id string) {
	d, err := h.svc.SupplierFromReading(c.Request.Context(), id)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) GetIncomingSupplierHints(c *gin.Context, supplierID string, p genincoming.GetIncomingSupplierHintsParams) {
	hints, err := h.svc.Hints(c.Request.Context(), supplierID, incoming.Kind(p.Kind))
	if err != nil {
		fail(c, err)
		return
	}
	out := genincoming.SupplierHints{PaymentTermDays: hints.PaymentTermDays, DefaultLedgerAccountId: hints.DefaultLedgerAccountID, Lines: []genincoming.Remembered{}}
	if u := hints.Memory.Usual; u != nil {
		r := remembered("", *u)
		out.Usual = &r
	}
	keys := make([]string, 0, len(hints.Memory.Lines))
	for k := range hints.Memory.Lines {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Lines = append(out.Lines, remembered(k, hints.Memory.Lines[k]))
	}
	c.JSON(http.StatusOK, genincoming.SupplierHintsResponse{Data: out})
}

func remembered(key string, r incoming.Remembered) genincoming.Remembered {
	out := genincoming.Remembered{DescriptionKey: key, LedgerAccountId: r.LedgerAccountID, VatCodeId: r.VATCodeID}
	if r.DocumentID != "" {
		id := r.DocumentID
		out.DocumentId = &id
	}
	return out
}

// withReading adds what reading the file did to a document's answer.
func (h *Handler) withReading(ctx context.Context, d *genincoming.IncomingDocument) error {
	rec, err := h.svc.Recognition(ctx, d.Id)
	if err != nil || rec == nil {
		return err
	}
	r := readingOut(*rec)
	d.Reading = &r
	return nil
}

func readingOut(r incoming.Recognition) genincoming.Reading {
	out := genincoming.Reading{
		Status: genincoming.ReadingStatus(r.Status), Source: genincoming.ReadingSource(r.Source), ErrorCode: r.ErrorCode,
		Marks: map[string]genincoming.Mark{}, Touched: []string{}, ReadTotalMinor: r.ReadTotalMinor, MemoryDocumentId: r.MemoryDocumentID, ReadAt: r.ReadAt,
	}
	for f, m := range r.Marks {
		out.Marks[string(f)] = genincoming.Mark(m)
	}
	for _, f := range r.Touched {
		out.Touched = append(out.Touched, string(f))
	}
	s := r.Supplier
	out.Supplier = genincoming.ReadSupplier{
		Name: opt(s.Name), VatNumber: opt(s.VATNumber), Kvk: opt(s.KVK), Iban: opt(s.IBAN), Email: opt(s.Email), Website: opt(s.Website),
		Address1: opt(s.Address1), Zipcode: opt(s.Zipcode), City: opt(s.City), Country: opt(s.Country),
	}
	return out
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
