package incoming

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// readingService is the service's reading half; a handler without it
// shows no readings.
type readingService interface {
	Recognition(ctx context.Context, id string) (*incoming.Recognition, error)
	ReadAgain(ctx context.Context, id string) (*incoming.Recognition, error)
	SupplierFromReading(ctx context.Context, id, useID string) (*incoming.Document, error)
	SupplierSuggestions(ctx context.Context, id string) ([]parties.Party, error)
	ChooseReadLines(ctx context.Context, id string, useReading bool) (*incoming.Document, error)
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

func (h *Handler) ChooseIncomingReadLines(c *gin.Context, id string) {
	var req genincoming.ReadLinesChoiceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if !req.Use.Valid() {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", errors.New("use is mine or reading"))
		return
	}
	d, err := h.svc.ChooseReadLines(c.Request.Context(), id, req.Use == genincoming.ReadLinesChoiceInputUseReading)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) CreateSupplierFromReading(c *gin.Context, id string) {
	// The body is optional: without one a new supplier is made, as before.
	var req genincoming.SupplierFromReadingInput
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	useID := ""
	if req.SupplierId != nil {
		useID = *req.SupplierId
	}
	d, err := h.svc.SupplierFromReading(c.Request.Context(), id, useID)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ListIncomingSupplierSuggestions(c *gin.Context, id string) {
	ps, err := h.svc.SupplierSuggestions(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genincoming.SupplierSuggestion, 0, len(ps))
	for _, p := range ps {
		out = append(out, genincoming.SupplierSuggestion{Id: p.ID, Name: p.Name})
	}
	c.JSON(http.StatusOK, genincoming.SupplierSuggestionsResponse{Data: out})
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
		Marks: map[string]genincoming.Mark{}, Origins: map[string]genincoming.FieldOrigin{}, LineOrigins: []genincoming.LineOrigin{}, Touched: []string{}, ReadTotalMinor: r.ReadTotalMinor, MemoryDocumentId: r.MemoryDocumentID, ReadAt: r.ReadAt,
		AiReads: r.AIReads, AiReadsMax: incoming.MaxAIReads,
	}
	for f, m := range r.Marks {
		out.Marks[string(f)] = genincoming.Mark(m)
	}
	for f, o := range r.Origins {
		out.Origins[string(f)] = genincoming.FieldOrigin{Source: genincoming.FieldOriginSource(o.Source), Reason: genincoming.FieldOriginReason(o.Reason),
			Matched: append([]string{}, o.Matched...), Words: append([]string{}, o.Words...)}
	}
	for _, o := range r.LineOrigins {
		out.LineOrigins = append(out.LineOrigins, genincoming.LineOrigin{Source: genincoming.LineOriginSource(o.Source),
			Category: genincoming.LineOriginCategory(o.Category), Vat: genincoming.LineOriginVat(o.VAT), DocumentId: opt(o.DocumentID)})
	}
	for _, f := range r.Touched {
		out.Touched = append(out.Touched, string(f))
	}
	if c := r.LineChoice; c != nil {
		lc := lineChoiceOut(*c)
		out.LineChoice = &lc
	}
	s := r.Supplier
	out.Supplier = genincoming.ReadSupplier{
		Name: opt(s.Name), VatNumber: opt(s.VATNumber), Kvk: opt(s.KVK), Iban: opt(s.IBAN), Email: opt(s.Email), Website: opt(s.Website),
		Address1: opt(s.Address1), Zipcode: opt(s.Zipcode), City: opt(s.City), Country: opt(s.Country), Phone: opt(s.Phone),
	}
	return out
}

func lineChoiceOut(c incoming.LineChoice) genincoming.LineChoice {
	out := genincoming.LineChoice{Lines: make([]genincoming.ReadLine, 0, len(c.Lines)), PricesIncludeTax: c.PricesIncludeTax, Totals: totalsOut(c.Totals())}
	for _, l := range c.Lines {
		out.Lines = append(out.Lines, genincoming.ReadLine{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, UnitPrice: l.UnitPrice(),
			VatCodeId: l.VATCodeID, VatRateBasisPoints: l.VATRateBasisPoints, LedgerAccountId: l.LedgerAccountID, AmountMinor: l.Amount()})
	}
	return out
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
