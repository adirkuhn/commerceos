package bank

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type proposalService interface {
	ListProposals(ctx context.Context, f banking.ProposalFilter) ([]banking.ProposalView, int, error)
	SearchProposals(ctx context.Context) (*appbanking.ProposalRun, error)
	ConfirmProposal(ctx context.Context, id string) (*appbanking.Matches, error)
	ConfirmProposals(ctx context.Context, ids []string) (*appbanking.ConfirmResult, error)
	RejectProposal(ctx context.Context, id string) error
}

// maxConfirmIDs bounds one confirm-all.
const maxConfirmIDs = 200

func reasons(rs []banking.Reason) []genbank.BankMatchReason {
	out := make([]genbank.BankMatchReason, len(rs))
	for i, r := range rs {
		out[i] = genbank.BankMatchReason(r)
	}
	return out
}

func (h *Handler) ListBankMatchProposals(c *gin.Context, p genbank.ListBankMatchProposalsParams) {
	f := banking.ProposalFilter{AccountID: deref(p.AccountId), Page: 1, PerPage: 50}
	if p.Page != nil {
		f.Page = *p.Page
	}
	if p.PerPage != nil {
		f.PerPage = *p.PerPage
	}
	list, total, err := h.proposal.ListProposals(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	cur, err := h.currencies(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankMatchProposal, len(list))
	for i, v := range list {
		out[i] = genbank.BankMatchProposal{Id: v.ID, Transaction: toTransaction(v.Transaction, cur[v.Transaction.AccountID]),
			Kind: genbank.BankMatchProposalKind(v.Kind), DocumentId: v.TargetID, Label: v.Label, PartyName: v.PartyName,
			Reasons: reasons(v.Reasons), CreatedAt: v.CreatedAt}
	}
	var resp genbank.BankMatchProposalListResponse
	resp.Data = out
	resp.Meta.Total, resp.Meta.Page, resp.Meta.PerPage = total, f.Page, f.PerPage
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) SearchBankMatchProposals(c *gin.Context) {
	run, err := h.proposal.SearchProposals(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankMatchProposalRunResponse{Data: genbank.BankMatchProposalRun{
		Checked: run.Checked, Added: run.Added, Dropped: run.Dropped, Open: run.Open}})
}

func (h *Handler) ConfirmBankMatchProposals(c *gin.Context) {
	var body genbank.BankMatchProposalConfirmInput
	if !bind(c, &body) {
		return
	}
	if len(body.Ids) == 0 || len(body.Ids) > maxConfirmIDs {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", errors.New("ids: between 1 and 200 proposals"))
		return
	}
	res, err := h.proposal.ConfirmProposals(c.Request.Context(), body.Ids)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankMatchProposalConfirmResponse{Data: genbank.BankMatchProposalConfirmResult{
		Confirmed: res.Confirmed, Skipped: res.Skipped}})
}

func (h *Handler) ConfirmBankMatchProposal(c *gin.Context, id string) {
	m, err := h.proposal.ConfirmProposal(c.Request.Context(), id)
	h.matches(c, m, err)
}

func (h *Handler) RejectBankMatchProposal(c *gin.Context, id string) {
	if err := h.proposal.RejectProposal(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
