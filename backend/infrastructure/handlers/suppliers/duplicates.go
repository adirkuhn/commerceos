package suppliers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	gensuppliers "github.com/adirkuhn/commerceos/api/suppliers"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// partyDedupe is application/parties.Service, for suppliers.
type partyDedupe interface {
	Duplicates(ctx context.Context, kind parties.Kind) ([]parties.Pair, error)
	MergeSuppliers(ctx context.Context, keepID, dropID string) error
}

// WithDedupe serves the duplicates list and the merge.
func (h *Handler) WithDedupe(d partyDedupe) *Handler {
	h.dedupe = d
	return h
}

func (h *Handler) ListSupplierDuplicates(c *gin.Context) {
	pairs, err := h.dedupe.Duplicates(c.Request.Context(), parties.Supplier)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]gensuppliers.SupplierDuplicatePair, len(pairs))
	for i, p := range pairs {
		reasons := make([]gensuppliers.PartyReason, len(p.Reasons))
		for j, r := range p.Reasons {
			reasons[j] = gensuppliers.PartyReason(r)
		}
		out[i] = gensuppliers.SupplierDuplicatePair{Keep: toGenParty(p.Keep), Drop: toGenParty(p.Drop), Reasons: reasons, Strong: p.Strong}
	}
	c.JSON(http.StatusOK, gensuppliers.SupplierDuplicateListResponse{Data: &out})
}

func (h *Handler) MergeSuppliers(c *gin.Context, id gensuppliers.Id) {
	var body gensuppliers.PartyMergeInput
	if err := c.ShouldBindJSON(&body); err != nil || body.DuplicateId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "duplicate_id is required")
		return
	}
	if err := mapMergeError(c, h.dedupe.MergeSuppliers(c.Request.Context(), id, body.DuplicateId)); err != nil {
		return
	}
	h.GetSupplier(c, id)
}

// mapMergeError answers a merge's refusals; the rest as any supplier error.
func mapMergeError(c *gin.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, parties.ErrMergeLocked), errors.Is(err, parties.ErrMergeManual):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
		return err
	case errors.Is(err, parties.ErrMergeSame):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return err
	}
	return mapError(c, err)
}

func toGenParty(p parties.Party) gensuppliers.PartySummary {
	sources := []string{}
	seen := map[string]bool{}
	for _, o := range p.Origins {
		if !seen[o.Source] {
			seen[o.Source] = true
			sources = append(sources, o.Source)
		}
	}
	return gensuppliers.PartySummary{Id: p.ID, Name: p.Name, Email: p.Email, Phone: p.Phone, VatNumber: p.VATNumber,
		KvkNumber: p.KVKNumber, Iban: p.IBAN, Address: p.Address, Postcode: p.Postcode, City: p.City, Country: p.Country,
		CreatedAt: p.CreatedAt, Sources: sources}
}
