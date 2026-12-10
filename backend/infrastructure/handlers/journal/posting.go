package journal

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appjournal "github.com/adirkuhn/commerceos/application/journal"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Posting is what the API needs of application/posting.
type Posting interface {
	Status(ctx context.Context) (apposting.Status, error)
	Problems(ctx context.Context) ([]apposting.Problem, error)
	Retry(ctx context.Context, problemID string) (*apposting.Problem, error)
	RequestCatchUp(ctx context.Context, full bool) error
}

// NewPostingService wires application/posting to its repositories; the
// API and the scheduler share it.
func NewPostingService(db *gorm.DB, outbox eventrecord.Enqueuer) *apposting.Service {
	journalRepo := repositories.NewJournalRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	bankRepo := repositories.NewBankingRepo(db)
	return apposting.NewService(apposting.Deps{
		DB: db, Poster: appjournal.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(db), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(db), Chart: ledgerRepo, Setups: repositories.NewLedgerSetupRepo(db),
		Settings: repositories.NewTenantSettingsRepo(db), Invoices: repositories.NewInvoiceRepo(db),
		Documents: repositories.NewIncomingDocumentRepo(db), Bank: bankRepo, Matches: bankRepo, VATCodes: repositories.NewVATCodeRepo(db),
		Stock: repositories.NewStockBooksRepo(db), Assets: repositories.NewFixedAssetRepo(db), Rates: repositories.NewExchangeRateRepo(db),
		Outbox: outbox,
	}).WithOrderVATCodes(apptax.NewFillOrderVATCodes(repositories.NewVATCodeRepo(db), repositories.NewSalesOrderLineItemRepo(db),
		repositories.NewSalesOrderOriginRepo(db)))
}

func toProblem(p apposting.Problem) genjournal.PostingProblem {
	out := genjournal.PostingProblem{Id: p.ID, SourceType: genjournal.PostingSourceType(p.SourceType), SourceId: p.SourceID,
		Label: p.Label, Code: p.Code, Attempts: p.Attempts, FirstSeenAt: p.FirstSeenAt, LastSeenAt: p.LastSeenAt}
	if p.ParentID != "" {
		out.ParentId = &p.ParentID
	}
	return out
}

func (h *Handler) GetPostingStatus(c *gin.Context) {
	st, err := h.posting.Status(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PostingStatusResponse{Data: genjournal.PostingStatus{
		Ledger: st.Ledger, Problems: st.Problems}})
}

func (h *Handler) ListPostingProblems(c *gin.Context) {
	list, err := h.posting.Problems(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genjournal.PostingProblem, len(list))
	for i, p := range list {
		out[i] = toProblem(p)
	}
	c.JSON(http.StatusOK, genjournal.PostingProblemListResponse{Data: out})
}

func (h *Handler) RetryPostingProblem(c *gin.Context, id string) {
	p, err := h.posting.Retry(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.PostingProblemResponse{}
	if p != nil {
		v := toProblem(*p)
		out.Data = &v
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) RequestPostingCatchUp(c *gin.Context, params genjournal.RequestPostingCatchUpParams) {
	if err := h.posting.RequestCatchUp(c.Request.Context(), params.Full != nil && *params.Full); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusAccepted)
}
