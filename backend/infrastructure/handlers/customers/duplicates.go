package customers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// partyDedupe is application/parties.Service, for customers.
type partyDedupe interface {
	Duplicates(ctx context.Context, kind parties.Kind) ([]parties.Pair, error)
	MergeCustomers(ctx context.Context, keepID, dropID string) error
}

// WithDedupe serves the duplicates list and the merge.
func (h *Handler) WithDedupe(d partyDedupe) *Handler {
	h.dedupe = d
	return h
}

func (h *Handler) ListCustomerDuplicates(c *gin.Context) {
	pairs, err := h.dedupe.Duplicates(c.Request.Context(), parties.Customer)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]gencustomers.CustomerDuplicatePair, len(pairs))
	for i, p := range pairs {
		reasons := make([]gencustomers.PartyReason, len(p.Reasons))
		for j, r := range p.Reasons {
			reasons[j] = gencustomers.PartyReason(r)
		}
		out[i] = gencustomers.CustomerDuplicatePair{Keep: toGenParty(p.Keep), Drop: toGenParty(p.Drop), Reasons: reasons, Strong: p.Strong}
	}
	c.JSON(http.StatusOK, gencustomers.CustomerDuplicateListResponse{Data: &out})
}

func (h *Handler) MergeCustomers(c *gin.Context, id gencustomers.Id) {
	var body gencustomers.PartyMergeInput
	if err := c.ShouldBindJSON(&body); err != nil || body.DuplicateId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "duplicate_id is required")
		return
	}
	if err := mapMergeError(c, h.dedupe.MergeCustomers(c.Request.Context(), id, body.DuplicateId)); err != nil {
		return
	}
	h.GetCustomer(c, id)
}

// mapMergeError answers a merge's refusals; the rest as any customer error.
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

func toGenParty(p parties.Party) gencustomers.PartySummary {
	sources := []string{}
	seen := map[string]bool{}
	for _, o := range p.Origins {
		if !seen[o.Source] {
			seen[o.Source] = true
			sources = append(sources, o.Source)
		}
	}
	return gencustomers.PartySummary{Id: p.ID, Name: p.Name, Email: p.Email, Phone: p.Phone, VatNumber: p.VATNumber,
		KvkNumber: p.KVKNumber, Iban: p.IBAN, Address: p.Address, Postcode: p.Postcode, City: p.City, Country: p.Country,
		CreatedAt: p.CreatedAt, Sources: sources}
}
