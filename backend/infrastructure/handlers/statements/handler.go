// Package statements serves the bookkeeping reports API (api/statements):
// the balance sheet, the profit and loss account, the ageing and the XAF
// audit file, as JSON and as files.
package statements

import (
	"context"
	"errors"
	"log"
	"mime"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	guuid "github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	journalhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Service is application/statements.
type Service interface {
	BalanceSheet(ctx context.Context, dates []time.Time) (statements.BalanceSheet, error)
	ProfitAndLoss(ctx context.Context, ranges []statements.Range) (statements.ProfitAndLoss, error)
	Ageing(ctx context.Context, side appstatements.Side, date time.Time) (statements.Ageing, error)
	AuditFile(ctx context.Context, yearID, lang string) ([]byte, periods.Year, error)
}

type Handler struct {
	svc      Service
	stock    StockValuer
	fin      FinancialService
	assets   AssetRegister
	overview Overview
}

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// WithFinancial adds the cash flow, revenue and costs, party and VAT by
// code reports to h.
func (h *Handler) WithFinancial(f FinancialService) *Handler {
	h.fin = f
	return h
}

// StockValuer is application/stockbooks.
type StockValuer interface {
	Valuation(ctx context.Context, asOf time.Time) (stockbooks.Valuation, error)
}

// WithStock adds the stock valuation to h.
func (h *Handler) WithStock(s StockValuer) *Handler {
	h.stock = s
	return h
}

// NewService is the production reports service.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appstatements.Service {
	ledgerRepo := repositories.NewLedgerRepo(db)
	return appstatements.NewService(appstatements.Deps{DB: db, Journal: repositories.NewJournalRepo(db), Chart: ledgerRepo,
		Setup: repositories.NewLedgerSetupRepo(db), Years: repositories.NewPeriodsRepo(db), Invoices: repositories.NewInvoiceRepo(db),
		Incoming: repositories.NewIncomingDocumentRepo(db), Codes: repositories.NewVATCodeRepo(db), Reports: repositories.NewFinancialReportsRepo(db),
		Profile: repositories.NewCompanyProfileRepo(db), Settings: repositories.NewTenantSettingsRepo(db), Outbox: outbox})
}

// Register mounts the reports API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	svc := NewService(db, outbox)
	Mount(rg, NewHandler(svc).WithStock(journalhandler.NewStockBooksService(db, outbox)).WithFinancial(svc).
		WithAssets(NewAssetService(db, outbox)).WithOverview(NewOverviewService(db, outbox, svc)))
}

// Mount registers h on rg; every role reads the reports.
func Mount(rg gin.IRouter, h *Handler) { genstatements.RegisterHandlers(rg, h) }

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	switch {
	case errors.Is(err, periods.ErrYearNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("statements: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func dates(in []time.Time) []openapi_types.Date {
	out := make([]openapi_types.Date, len(in))
	for i, t := range in {
		out[i] = date(t)
	}
	return out
}

func amounts(in []int64) []int64 {
	if in == nil {
		return []int64{}
	}
	return in
}

func toSections(in []statements.Section) []genstatements.StatementSection {
	out := make([]genstatements.StatementSection, len(in))
	for i, s := range in {
		gs := make([]genstatements.StatementGroup, len(s.Groups))
		for j, g := range s.Groups {
			rows := make([]genstatements.StatementRow, len(g.Rows))
			for k, r := range g.Rows {
				rows[k] = genstatements.StatementRow{AccountId: uuid(r.AccountID), Code: r.Code, Name: r.Name, Taxonomy: r.Taxonomy, Amounts: amounts(r.Amounts)}
			}
			gs[j] = genstatements.StatementGroup{HeadingCode: g.Heading.Code, HeadingName: g.Heading.Name, Rows: rows, Totals: amounts(g.Totals)}
		}
		out[i] = genstatements.StatementSection{Type: genstatements.AccountType(s.Type), Groups: gs, Totals: amounts(s.Totals)}
	}
	return out
}

func toBalanceSheet(b statements.BalanceSheet) genstatements.BalanceSheet {
	years := make([]genstatements.OpenYear, len(b.OpenYears))
	for i, y := range b.OpenYears {
		years[i] = genstatements.OpenYear{Year: y.Label, From: date(y.Start), To: date(y.End), Amounts: amounts(y.Amounts)}
	}
	return genstatements.BalanceSheet{Dates: dates(b.Dates), Assets: toSections(b.Assets), Liabilities: toSections(b.Liabilities),
		Result: amounts(b.Result), OpenYears: years, TotalAssets: amounts(b.TotalAssets), TotalLiabilities: amounts(b.TotalLiabilities), Balanced: b.Balanced()}
}

func toProfitAndLoss(p statements.ProfitAndLoss) genstatements.ProfitAndLoss {
	ranges := make([]genstatements.Range, len(p.Ranges))
	for i, r := range p.Ranges {
		ranges[i] = genstatements.Range{From: date(r.From), To: date(r.To)}
	}
	return genstatements.ProfitAndLoss{Ranges: ranges, Sections: toSections(p.Sections), GrossMargin: amounts(p.GrossMargin), Result: amounts(p.Result)}
}

func toAgeing(side appstatements.Side, a statements.Ageing) genstatements.Ageing {
	parties := make([]genstatements.PartyAgeing, len(a.Parties))
	for i, p := range a.Parties {
		items := make([]genstatements.AgedItem, len(p.Items))
		for j, it := range p.Items {
			items[j] = genstatements.AgedItem{DocumentId: uuid(it.DocumentID), DocumentType: genstatements.AgedItemDocumentType(it.DocumentType),
				Number: it.Number, Date: date(it.Date), Days: it.Days, Bucket: it.Bucket, OpenMinor: it.Open}
			if it.DueDate != nil {
				d := date(*it.DueDate)
				items[j].DueDate = &d
			}
		}
		parties[i] = genstatements.PartyAgeing{PartyId: p.PartyID, Name: p.Name, Buckets: p.Buckets[:], Total: p.Total, Items: items}
	}
	return genstatements.Ageing{Side: genstatements.AgeingSide(side), Date: date(a.Date), Parties: parties, Totals: a.Totals[:], Total: a.Total}
}

func times(in []openapi_types.Date) []time.Time {
	out := make([]time.Time, len(in))
	for i, d := range in {
		out[i] = d.Time
	}
	return out
}

// ranges pairs a profit and loss account's from and to dates into its
// columns' periods.
func ranges(from, to []openapi_types.Date) ([]statements.Range, error) {
	return statements.PairRanges(times(from), times(to))
}

func (h *Handler) GetBalanceSheet(c *gin.Context, params genstatements.GetBalanceSheetParams) {
	b, err := h.svc.BalanceSheet(c.Request.Context(), times(params.Date))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.BalanceSheetResponse{Data: toBalanceSheet(b)})
}

func (h *Handler) GetProfitAndLoss(c *gin.Context, params genstatements.GetProfitAndLossParams) {
	rs, err := ranges(params.From, params.To)
	if err != nil {
		fail(c, err)
		return
	}
	p, err := h.svc.ProfitAndLoss(c.Request.Context(), rs)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.ProfitAndLossResponse{Data: toProfitAndLoss(p)})
}

func (h *Handler) GetAgeing(c *gin.Context, params genstatements.GetAgeingParams) {
	side := appstatements.Side(params.Side)
	a, err := h.svc.Ageing(c.Request.Context(), side, params.Date.Time)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.AgeingResponse{Data: toAgeing(side, a)})
}

func download(c *gin.Context, name, contentType string, data []byte) {
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, contentType, data)
}

func lang(l *string) string {
	if l == nil {
		return "nl"
	}
	return *l
}

func str[T ~string](p *T) *string {
	if p == nil {
		return nil
	}
	s := string(*p)
	return &s
}

// file sends a report as CSV or (the default) PDF.
func file(c *gin.Context, name string, format *string, r report) {
	var data []byte
	var err error
	if format != nil && *format == "csv" {
		if data, err = r.csv(); err == nil {
			download(c, name+".csv", "text/csv; charset=utf-8", data)
			return
		}
	} else if data, err = r.pdf(); err == nil {
		download(c, name+".pdf", "application/pdf", data)
		return
	}
	fail(c, err)
}

func (h *Handler) ExportBalanceSheet(c *gin.Context, params genstatements.ExportBalanceSheetParams) {
	b, err := h.svc.BalanceSheet(c.Request.Context(), times(params.Date))
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "balance-sheet-"+b.Dates[0].Format("2006-01-02"), str(params.Format), balanceSheetReport(b, lang(str(params.Lang))))
}

func (h *Handler) ExportProfitAndLoss(c *gin.Context, params genstatements.ExportProfitAndLossParams) {
	rs, err := ranges(params.From, params.To)
	if err != nil {
		fail(c, err)
		return
	}
	p, err := h.svc.ProfitAndLoss(c.Request.Context(), rs)
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "profit-and-loss-"+rs[0].From.Format("2006-01-02")+"-"+rs[0].To.Format("2006-01-02"), str(params.Format),
		profitAndLossReport(p, lang(str(params.Lang))))
}

func (h *Handler) ExportAgeing(c *gin.Context, params genstatements.ExportAgeingParams) {
	side := appstatements.Side(params.Side)
	a, err := h.svc.Ageing(c.Request.Context(), side, params.Date.Time)
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "ageing-"+string(side)+"-"+params.Date.Format("2006-01-02"), str(params.Format), ageingReport(side, a, lang(str(params.Lang))))
}

func (h *Handler) ExportAuditFile(c *gin.Context, id openapi_types.UUID, params genstatements.ExportAuditFileParams) {
	data, y, err := h.svc.AuditFile(c.Request.Context(), id.String(), lang(str(params.Lang)))
	if err != nil {
		fail(c, err)
		return
	}
	download(c, "auditfile-"+y.Start.Format("2006-01-02")+"-"+y.End.Format("2006-01-02")+".xaf", "application/xml", data)
}

func uuid(s string) openapi_types.UUID {
	var u openapi_types.UUID
	_ = u.UnmarshalText([]byte(s))
	return u
}

func (h *Handler) GetStockValuation(c *gin.Context, params genstatements.GetStockValuationParams) {
	v, err := h.stock.Valuation(c.Request.Context(), params.Date.Time)
	if err != nil {
		fail(c, err)
		return
	}
	out := genstatements.StockValuation{Date: date(v.AsOf), Rows: []genstatements.StockValuationRow{}, Total: v.Total,
		Unvalued: v.Unvalued, Booked: v.Booked, Difference: v.Difference()}
	for _, r := range v.Rows {
		out.Rows = append(out.Rows, genstatements.StockValuationRow{SkuId: uuidFrom(r.SKUID), SkuCode: r.SKUCode, Name: r.Name,
			Quantity: r.Quantity, UnitCost: r.UnitCost, Value: r.Value()})
	}
	c.JSON(http.StatusOK, genstatements.StockValuationResponse{Data: out})
}

func (h *Handler) ExportStockValuation(c *gin.Context, params genstatements.ExportStockValuationParams) {
	v, err := h.stock.Valuation(c.Request.Context(), params.Date.Time)
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "stock-valuation-"+params.Date.Format("2006-01-02"), str(params.Format), stockValuationReport(v, lang(str(params.Lang))))
}

func uuidFrom(s string) openapi_types.UUID {
	id, _ := guuid.Parse(s)
	return id
}
