package statements

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/finoverview"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	journalhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	vatreturnhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Overview is application/finoverview.
type Overview interface {
	Get(ctx context.Context) (finoverview.Overview, error)
}

// WithOverview adds the Today page's financial overview to h.
func (h *Handler) WithOverview(o Overview) *Handler {
	h.overview = o
	return h
}

// NewOverviewService wires application/finoverview to the use cases whose
// figures it shows.
func NewOverviewService(db *gorm.DB, outbox eventrecord.Enqueuer, reports *appstatements.Service) *finoverview.Service {
	bank := repositories.NewBankingRepo(db)
	return finoverview.NewService(finoverview.Deps{
		DB: db, Settings: repositories.NewTenantSettingsRepo(db), Reports: reports,
		VAT:     vatreturnhandler.NewService(db, outbox),
		Bank:    appbanking.NewService(db, bank, outbox),
		Posting: journalhandler.NewPostingService(db, outbox), Stock: journalhandler.NewStockBooksService(db, outbox), Assets: NewAssetService(db, outbox),
		Counts: repositories.NewFinancialOverviewRepo(db),
	})
}

func (h *Handler) GetFinancialOverview(c *gin.Context) {
	o, err := h.overview.Get(c.Request.Context())
	if errors.Is(err, finoverview.ErrAdminOnly) {
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.FinancialOverviewResponse{Data: toOverview(o)})
}

func toOverview(o finoverview.Overview) genstatements.FinancialOverview {
	out := genstatements.FinancialOverview{Today: date(o.Today), Currency: o.Currency, Ledger: o.Ledger,
		Unavailable: []genstatements.FinancialOverviewUnavailable{}}
	for _, u := range o.Unavailable {
		out.Unavailable = append(out.Unavailable, genstatements.FinancialOverviewUnavailable(u))
	}
	if o.Cash != nil {
		cash := genstatements.OverviewCash{TotalMinor: o.Cash.TotalMinor, Accounts: []genstatements.OverviewCashAccount{}}
		for _, a := range o.Cash.Accounts {
			row := genstatements.OverviewCashAccount{LedgerAccountId: uuidFrom(a.LedgerAccountID), Name: a.Name, BalanceMinor: a.BalanceMinor,
				LastImportAt: a.LastImportAt}
			if a.FinancialAccountID != "" {
				id := uuidFrom(a.FinancialAccountID)
				kind := genstatements.OverviewCashAccountKind(a.Kind)
				row.FinancialAccountId, row.Kind = &id, &kind
			}
			cash.Accounts = append(cash.Accounts, row)
		}
		out.Cash = &cash
	}
	out.Receivables, out.Payables = toOpen(o.Receivables), toOpen(o.Payables)
	if o.VAT != nil {
		out.Vat = &genstatements.OverviewVat{PeriodId: uuidFrom(o.VAT.Period.ID), Start: date(o.VAT.Period.Start), End: date(o.VAT.Period.End),
			Status: genstatements.OverviewVatStatus(o.VAT.Status), PayableMinor: o.VAT.Boxes.Payable() * 100, Deadline: date(o.VAT.Deadline)}
	}
	if o.OSS != nil {
		out.Oss = &genstatements.OverviewOss{Start: date(o.OSS.Start), End: date(o.OSS.End), Over: o.OSS.Over, VatMinor: o.OSS.VATMinor,
			Deadline: date(o.OSS.Deadline)}
	}
	if p := o.Profit; p != nil {
		out.Profit = &genstatements.OverviewProfit{From: date(p.Range.From), To: date(p.Range.To), CompareFrom: date(p.Compare.From),
			CompareTo: date(p.Compare.To), RevenueMinor: p.RevenueMinor, ResultMinor: p.ResultMinor,
			CompareRevenueMinor: p.CompareRevenue, CompareResultMinor: p.CompareResult}
	}
	if a := o.Attention; a != nil {
		att := genstatements.OverviewAttention{PostingProblems: a.PostingProblems, OpenTransactions: a.OpenTransactions,
			DraftDocuments: a.DraftDocuments, RulePaymentFailed: a.RulePaymentFailed, MissingRoles: []genstatements.OverviewAttentionMissingRoles{}}
		for _, r := range a.MissingRoles {
			att.MissingRoles = append(att.MissingRoles, genstatements.OverviewAttentionMissingRoles(r))
		}
		out.Attention = &att
	}
	return out
}

func toOpen(o *finoverview.Open) *genstatements.OverviewOpen {
	if o == nil {
		return nil
	}
	return &genstatements.OverviewOpen{TotalMinor: o.TotalMinor, OverdueMinor: o.OverdueMinor, Documents: o.Documents, Overdue: o.Overdue}
}
