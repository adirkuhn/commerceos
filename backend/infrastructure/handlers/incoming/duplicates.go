package incoming

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Dedupe is the production wiring of finding and merging documents stored
// twice; repo is the document store.
func Dedupe(db *gorm.DB, repo *repositories.IncomingDocumentRepo) appincoming.Dedupe {
	return appincoming.Dedupe{Store: repo, Refs: repositories.NewPartyRepo(db), Merger: repo, Bookings: repo,
		Locks: repositories.NewPeriodsRepo(db), NotDuplicates: repositories.NewNotDuplicateRepo()}
}

// mergeRefusals are a merge's refusals the shop can resolve (409).
var mergeRefusals = []error{incoming.ErrMergeLocked, incoming.ErrMergePaymentsOnDraft, incoming.ErrMergeKindsDiffer,
	incoming.ErrMergeCurrencies, incoming.ErrMergeOverpaid, incoming.ErrMergeTwoOrders, incoming.ErrMergeSameBatch, incoming.ErrMergeAssets}

func (h *Handler) ListIncomingDocumentDuplicates(c *gin.Context) {
	pairs, err := h.svc.SuspectedDuplicates(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genincoming.IncomingDuplicatePair, len(pairs))
	for i, p := range pairs {
		reasons := make([]genincoming.DuplicateReason, len(p.Reasons))
		for j, r := range p.Reasons {
			reasons[j] = genincoming.DuplicateReason(r)
		}
		out[i] = genincoming.IncomingDuplicatePair{Keep: summary(p.Keep), Drop: summary(p.Drop), Reasons: reasons, Strong: p.Strong}
	}
	c.JSON(http.StatusOK, genincoming.IncomingDuplicatePairListResponse{Data: out})
}

func summary(s incoming.Stored) genincoming.DuplicateSummary {
	files := make([]string, 0, len(s.Attachments))
	for _, a := range s.Attachments {
		files = append(files, a.FileName)
	}
	_, preview := incoming.ThumbnailFile(s.Document)
	sources := []genincoming.DuplicateSource{}
	seen := map[string]bool{}
	for _, o := range s.Sources {
		if !seen[o.Source] {
			seen[o.Source] = true
			sources = append(sources, genincoming.DuplicateSource(o.Source))
		}
	}
	var gross int64
	if s.HasTotal() {
		gross = s.Owed()
	}
	return genincoming.DuplicateSummary{Id: s.ID, Kind: genincoming.Kind(s.Kind), Status: genincoming.Status(s.Status),
		SupplierId: s.SupplierID, SupplierName: s.SupplierName, Reference: s.Reference, DocumentDate: dateOut(s.DocumentDate),
		Currency: s.Currency, GrossMinor: gross, PaidMinor: s.PaidMinor, Payments: s.Payments, Files: files, HasPreview: preview,
		Sources: sources, CreatedAt: s.CreatedAt}
}

func (h *Handler) MergeIncomingDocuments(c *gin.Context, id string) {
	var body genincoming.MergeInput
	if err := c.ShouldBindJSON(&body); err != nil || body.DuplicateId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "duplicate_id is required")
		return
	}
	d, err := h.svc.Merge(c.Request.Context(), id, body.DuplicateId)
	switch {
	case err == nil:
	case is(err, mergeRefusals):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
		return
	case errors.Is(err, incoming.ErrMergeSame):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	h.answer(c, http.StatusOK, d, err)
}

// MarkIncomingNotDuplicate keeps a suspected pair as two documents.
func (h *Handler) MarkIncomingNotDuplicate(c *gin.Context, id string) {
	var body genincoming.NotDuplicateInput
	if err := c.ShouldBindJSON(&body); err != nil || body.OtherId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "other_id is required")
		return
	}
	if err := h.svc.MarkNotDuplicate(c.Request.Context(), id, body.OtherId); err != nil {
		if errors.Is(err, dedupe.ErrNotDuplicateSame) {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
			return
		}
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
