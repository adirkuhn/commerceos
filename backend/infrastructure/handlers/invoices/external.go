package invoices

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// maxExternalForm bounds an external invoice's form: the original and
// room for the fields.
const maxExternalForm = invoices.MaxExternalFileBytes + 1<<20

func (h *Handler) RecordExternalInvoice(c *gin.Context) {
	in, file, _, ok := readExternalForm(c)
	if !ok {
		return
	}
	inv, err := h.svc.RecordExternal(c.Request.Context(), in, file)
	h.respond(c, http.StatusCreated, inv, err)
}

func (h *Handler) UpdateExternalInvoice(c *gin.Context, id string) {
	in, file, drop, ok := readExternalForm(c)
	if !ok {
		return
	}
	inv, err := h.svc.UpdateExternal(c.Request.Context(), id, in, file, drop)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) DeleteExternalInvoice(c *gin.Context, id string) {
	if err := h.svc.DeleteExternal(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) GetExternalInvoiceOriginal(c *gin.Context, id string) {
	o, err := h.svc.ExternalOriginal(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	kind := "application/octet-stream"
	switch o.ContentType {
	case "application/pdf", "image/png", "image/jpeg":
		kind = o.ContentType
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", contentdisposition.Format("inline", o.Name))
	c.Data(http.StatusOK, kind, o.Data)
}

// readExternalForm reads the multipart form: the invoice's fields as JSON,
// the original if one is sent, and drop_file. It answers the request
// itself when the form is unusable.
func readExternalForm(c *gin.Context) (appinvoices.ExternalInput, *appinvoices.Upload, bool, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxExternalForm)
	if err := c.Request.ParseMultipartForm(maxExternalForm); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", invoices.ErrExternalFileTooLarge)
		} else {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		}
		return appinvoices.ExternalInput{}, nil, false, false
	}
	var req geninvoices.ExternalInvoiceInput
	raw := c.Request.FormValue("invoice")
	if raw == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "the form needs the invoice's fields")
		return appinvoices.ExternalInput{}, nil, false, false
	}
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appinvoices.ExternalInput{}, nil, false, false
	}
	if req.Date.IsZero() {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "an external invoice needs its invoice date")
		return appinvoices.ExternalInput{}, nil, false, false
	}
	in := appinvoices.ExternalInput{Number: req.Number, Date: req.Date.Time, Draft: toDraftInput(geninvoices.DraftInput{
		CustomerId: req.CustomerId, BillTo: req.BillTo, Reference: req.Reference, Currency: req.Currency,
		PricesIncludeTax: req.PricesIncludeTax, Language: req.Language, Notes: req.Notes, Lines: req.Lines,
	})}
	if req.DueDate != nil {
		d := req.DueDate.Time
		in.DueDate = &d
	}
	drop, _ := strconv.ParseBool(c.Request.FormValue("drop_file"))
	fh, header, err := c.Request.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) {
		return in, nil, drop, true
	}
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appinvoices.ExternalInput{}, nil, false, false
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, invoices.MaxExternalFileBytes+1))
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appinvoices.ExternalInput{}, nil, false, false
	}
	name := "original"
	if header.Filename != "" {
		name = header.Filename
	}
	return in, &appinvoices.Upload{Name: name, Data: data}, drop, true
}
