// Package vatreturn serves the VAT return API (api/vatreturn): the Dutch
// return per VAT period, its corrections, the EU sales listing and the
// one-stop-shop return.
package vatreturn

import (
	"context"
	"errors"
	"log"
	"mime"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genvat "github.com/adirkuhn/commerceos/api/vatreturn"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appjournal "github.com/adirkuhn/commerceos/application/journal"
	appperiods "github.com/adirkuhn/commerceos/application/periods"
	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Service is what the API needs of application/vatreturn.
type Service interface {
	Returns(ctx context.Context) ([]appvat.Summary, error)
	FileElsewhere(ctx context.Context, throughID string) ([]appvat.Summary, error)
	Return(ctx context.Context, id string) (appvat.Detail, error)
	File(ctx context.Context, id string) (appvat.Detail, error)
	FileCorrection(ctx context.Context, id string) (appvat.Detail, error)
	BoxLines(ctx context.Context, id string, q vatreturn.LineQuery) (vatreturn.LinePage, error)
	ICP(ctx context.Context, id string) (appvat.ICPListing, error)
	OSS(ctx context.Context) (appvat.OSSOverview, error)
	SetOSSRegistered(ctx context.Context, on bool) (appvat.OSSOverview, error)
	SetOSSRate(ctx context.Context, id string, rate int) (vat.Code, error)
	FileOSS(ctx context.Context, start time.Time) (appvat.OSSQuarter, error)
}

type Handler struct{ svc Service }

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// layout lays out the VAT periods through application/periods.
type layout struct{ svc *appperiods.Service }

func (l layout) LayOut(ctx context.Context) error {
	_, err := l.svc.Overview(ctx)
	return err
}

// NewService is the production VAT return service; it also tells
// invoicing whether OSS applies (OSSFor).
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appvat.Service {
	store := repositories.NewVATReturnRepo(db)
	journalRepo := repositories.NewJournalRepo(db)
	periodsRepo := repositories.NewPeriodsRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	periodsSvc := appperiods.NewService(appperiods.Deps{DB: db, Store: periodsRepo,
		Poster: appjournal.NewPoster(journalRepo, ledgerRepo, periodsRepo, outbox), Entries: journalRepo, Chart: ledgerRepo, Outbox: outbox})
	codes := repositories.NewVATCodeRepo(db)
	return appvat.NewService(appvat.Deps{DB: db, Store: store, OSS: store, Layout: layout{periodsSvc}, Codes: codes,
		Profile: repositories.NewCompanyProfileRepo(db), Checks: repositories.NewLookupRepo(),
		Revenue: appbookkeeping.NewRevenueLinker(ledgerRepo, codes), Outbox: outbox, Reopened: repositories.NewInvoiceRepo(db)})
}

// Register mounts the VAT return API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	Mount(rg, NewHandler(NewService(db, outbox)))
}

// Mount registers h on rg: every role reads, only owners and admins file
// (and only owners mark returns filed elsewhere, checked by the service).
func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genvat.RegisterHandlers(rg, h)
}

var (
	forbidden = []error{appvat.ErrOwnerOnly}
	notFound  = []error{vatreturn.ErrPeriodNotFound, vat.ErrCodeNotFound}
	conflict  = []error{vatreturn.ErrPeriodNotOver, vatreturn.ErrAlreadyFiled, vatreturn.ErrEarlierOpen, vatreturn.ErrNotFiled,
		vatreturn.ErrNothingToCorrect, periods.ErrHasReopenedInvoice, vatreturn.ErrOSSNotOver, vatreturn.ErrOSSFiled}
)

func fail(c *gin.Context, err error) {
	is := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	var coded *errs.Coded
	switch {
	case is(forbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case is(notFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case is(conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("vatreturn: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func toBoxes(w vatreturn.Whole) genvat.VatBoxes {
	out := genvat.VatBoxes{Boxes: make([]genvat.VatBox, len(vatreturn.Boxes)), Owed: w.Owed(), Reclaim: w.Reclaim(), Payable: w.Payable()}
	for i, b := range vatreturn.Boxes {
		a := w[b]
		out.Boxes[i] = genvat.VatBox{Box: genvat.VatBoxName(b), Turnover: a.Turnover, Vat: a.VAT}
	}
	return out
}

func ref(p vatreturn.Period) genvat.VatPeriodRef {
	return genvat.VatPeriodRef{Id: p.ID, StartDate: date(p.Start), EndDate: date(p.End)}
}

func strRef(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toSummary(s appvat.Summary) genvat.VatReturnSummary {
	out := genvat.VatReturnSummary{Period: ref(s.Period), Status: genvat.VatReturnStatus(s.Status), Boxes: toBoxes(s.Boxes),
		ChangedSinceFiled: s.Changed}
	if f := s.Period.Filed; f != nil {
		at := f.FiledAt
		out.FiledAt, out.FiledBy, out.FiledElsewhere = &at, strRef(f.FiledBy), f.Elsewhere
	}
	if c := s.Correction; c != nil {
		out.Correction = &genvat.VatPendingCorrection{Boxes: toBoxes(c.Boxes), Entries: c.Entries, NeedsSuppletie: c.NeedsSuppletie}
	}
	return out
}

func toDetail(d appvat.Detail) genvat.VatReturn {
	s := toSummary(d.Summary)
	out := genvat.VatReturn{Period: s.Period, Status: s.Status, Boxes: s.Boxes, FiledAt: s.FiledAt, FiledBy: s.FiledBy,
		FiledElsewhere: s.FiledElsewhere, ChangedSinceFiled: s.ChangedSinceFiled, Correction: s.Correction,
		Now: toBoxes(d.Now), CanFile: d.CanFile == nil, Corrections: []genvat.VatFiledCorrection{}}
	var coded *errs.Coded
	if errors.As(d.CanFile, &coded) {
		code := coded.Code()
		out.BlockedCode = &code
	}
	for _, f := range d.Period.Corrects {
		out.Corrections = append(out.Corrections, genvat.VatFiledCorrection{Id: f.ID, FiledAt: f.FiledAt, FiledBy: strRef(f.FiledBy),
			Boxes: toBoxes(f.Boxes)})
	}
	return out
}

func (h *Handler) ListVatReturns(c *gin.Context) {
	list, err := h.svc.Returns(c.Request.Context())
	h.list(c, list, err)
}

func (h *Handler) FileVatReturnsElsewhere(c *gin.Context) {
	var body genvat.FileVatReturnsElsewhereJSONRequestBody
	if err := c.ShouldBindJSON(&body); err != nil || body.ThroughPeriodId == (openapi_types.UUID{}) {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_BODY", "through_period_id is required")
		return
	}
	list, err := h.svc.FileElsewhere(c.Request.Context(), body.ThroughPeriodId.String())
	h.list(c, list, err)
}

func (h *Handler) list(c *gin.Context, list []appvat.Summary, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genvat.VatReturnSummary, len(list))
	for i, s := range list {
		out[i] = toSummary(s)
	}
	c.JSON(http.StatusOK, genvat.VatReturnListResponse{Data: out})
}

func (h *Handler) detail(c *gin.Context, d appvat.Detail, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.VatReturnResponse{Data: toDetail(d)})
}

func (h *Handler) GetVatReturn(c *gin.Context, periodId openapi_types.UUID) {
	d, err := h.svc.Return(c.Request.Context(), periodId.String())
	h.detail(c, d, err)
}

func (h *Handler) FileVatReturn(c *gin.Context, periodId openapi_types.UUID) {
	d, err := h.svc.File(c.Request.Context(), periodId.String())
	h.detail(c, d, err)
}

func (h *Handler) FileVatCorrection(c *gin.Context, periodId openapi_types.UUID) {
	d, err := h.svc.FileCorrection(c.Request.Context(), periodId.String())
	h.detail(c, d, err)
}

func (h *Handler) ListVatBoxLines(c *gin.Context, periodId openapi_types.UUID, box genvat.VatBoxName, params genvat.ListVatBoxLinesParams) {
	b, err := vatreturn.ParseBox(string(box))
	if err != nil {
		fail(c, err)
		return
	}
	q := vatreturn.LineQuery{Box: b, Page: 1, PerPage: 50, Correction: params.Correction != nil && *params.Correction,
		IncludeCancelled: params.IncludeCancelled != nil && *params.IncludeCancelled}
	if params.Page != nil {
		q.Page = *params.Page
	}
	if params.PerPage != nil {
		q.PerPage = *params.PerPage
	}
	p, err := h.svc.BoxLines(c.Request.Context(), periodId.String(), q)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genvat.VatBoxLine, len(p.Lines))
	for i, l := range p.Lines {
		out[i] = genvat.VatBoxLine{EntryId: l.EntryID, EntryDate: date(l.EntryDate), Description: l.Description,
			SourceType: strRef(l.SourceType), SourceId: strRef(l.SourceID), AccountCode: l.AccountCode, AccountName: l.AccountName,
			VatCodeName: l.VATCodeName, Side: genvat.VatBoxLineSide(l.Side), AmountMinor: l.AmountMinor}
	}
	c.JSON(http.StatusOK, genvat.VatBoxLinesResponse{Data: out,
		Meta: genvat.VatBoxLinesMeta{Total: p.Total, Cancelled: p.Cancelled, Page: q.Page, PerPage: q.PerPage}})
}

func download(c *gin.Context, name, contentType string, data []byte) {
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, contentType, data)
}

func (h *Handler) ExportVatReturn(c *gin.Context, periodId openapi_types.UUID, params genvat.ExportVatReturnParams) {
	d, err := h.svc.Return(c.Request.Context(), periodId.String())
	if err != nil {
		fail(c, err)
		return
	}
	lang := "nl"
	if params.Lang != nil {
		lang = *params.Lang
	}
	name := "vat-return-" + d.Period.Start.Format("2006-01-02") + "-" + d.Period.End.Format("2006-01-02")
	if params.Format != nil && *params.Format == "csv" {
		data, err := returnCSV(d, lang)
		if err != nil {
			fail(c, err)
			return
		}
		download(c, name+".csv", "text/csv; charset=utf-8", data)
		return
	}
	data, err := returnPDF(d, lang)
	if err != nil {
		fail(c, err)
		return
	}
	download(c, name+".pdf", "application/pdf", data)
}

func toICP(l appvat.ICPListing) genvat.IcpListing {
	out := genvat.IcpListing{Period: ref(l.Period), Lines: []genvat.IcpLine{}, Missing: []genvat.IcpMissing{}}
	for _, x := range l.Lines {
		line := genvat.IcpLine{Country: x.Country, VatNumber: x.VATNumber, Goods: x.Goods, Services: x.Services}
		if c, ok := l.Checks[x.VATNumber]; ok {
			line.VatCheck = &genvat.IcpVatCheck{Valid: c.Valid, CheckedAt: c.CheckedAt}
		}
		out.Lines = append(out.Lines, line)
	}
	for _, m := range l.Missing {
		out.Missing = append(out.Missing, genvat.IcpMissing{EntryId: m.EntryID, Description: m.Description, AmountMinor: m.AmountMinor})
	}
	return out
}

func (h *Handler) GetIcpListing(c *gin.Context, periodId openapi_types.UUID) {
	l, err := h.svc.ICP(c.Request.Context(), periodId.String())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.IcpListingResponse{Data: toICP(l)})
}

func (h *Handler) ExportIcpListing(c *gin.Context, periodId openapi_types.UUID) {
	l, err := h.svc.ICP(c.Request.Context(), periodId.String())
	if err != nil {
		fail(c, err)
		return
	}
	data, err := icpCSV(l)
	if err != nil {
		fail(c, err)
		return
	}
	download(c, "icp-"+l.Period.Start.Format("2006-01-02")+"-"+l.Period.End.Format("2006-01-02")+".csv", "text/csv; charset=utf-8", data)
}

func toRate(c vat.Code) genvat.OssRate {
	tier, _ := vat.TierOf(c)
	return genvat.OssRate{Id: c.ID, Country: c.Country, Name: c.Name, Tier: genvat.OssRateTier(tier), RateBasisPoints: c.RateBasisPoints}
}

func toQuarter(q appvat.OSSQuarter) genvat.OssQuarter {
	out := genvat.OssQuarter{StartDate: date(q.Start), EndDate: date(q.End), Over: q.Over, Lines: []genvat.OssLine{}}
	if q.Filed != nil {
		at := q.Filed.FiledAt
		out.FiledAt = &at
	}
	for _, l := range q.Lines {
		out.Lines = append(out.Lines, genvat.OssLine{Country: l.Country, RateBasisPoints: l.RateBasisPoints, BaseMinor: l.BaseMinor, VatMinor: l.VATMinor})
		out.VatMinor += l.VATMinor
	}
	return out
}

func threshold(t vatreturn.Threshold) genvat.OssThreshold {
	return genvat.OssThreshold{Year: t.Year, SalesMinor: t.SalesMinor, Status: genvat.OssThresholdStatus(t.Status)}
}

func toOSS(o appvat.OSSOverview) genvat.Oss {
	out := genvat.Oss{Home: o.Home, Registered: o.Registered, Active: o.Active, ThresholdMinor: vatreturn.OSSThresholdMinor,
		ThisYear: threshold(o.ThisYear), LastYear: threshold(o.LastYear), Rates: []genvat.OssRate{}, Quarters: []genvat.OssQuarter{}}
	for _, c := range o.Rates {
		out.Rates = append(out.Rates, toRate(c))
	}
	for _, q := range o.Quarters {
		out.Quarters = append(out.Quarters, toQuarter(q))
	}
	return out
}

func (h *Handler) GetOss(c *gin.Context) {
	o, err := h.svc.OSS(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.OssResponse{Data: toOSS(o)})
}

func (h *Handler) SetOssRegistration(c *gin.Context) {
	var body genvat.SetOssRegistrationJSONRequestBody
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_BODY", "invalid body")
		return
	}
	o, err := h.svc.SetOSSRegistered(c.Request.Context(), body.Registered)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.OssResponse{Data: toOSS(o)})
}

func (h *Handler) SetOssRate(c *gin.Context, codeId openapi_types.UUID) {
	var body genvat.SetOssRateJSONRequestBody
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "INVALID_BODY", "invalid body")
		return
	}
	code, err := h.svc.SetOSSRate(c.Request.Context(), codeId.String(), body.RateBasisPoints)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.OssRateResponse{Data: toRate(code)})
}

func (h *Handler) FileOssReturn(c *gin.Context, start openapi_types.Date) {
	q, err := h.svc.FileOSS(c.Request.Context(), start.Time)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genvat.OssQuarterResponse{Data: toQuarter(q)})
}

func (h *Handler) ExportOssReturn(c *gin.Context, start openapi_types.Date) {
	qs, _, err := vatreturn.ParseQuarter(start.Time)
	if err != nil {
		fail(c, err)
		return
	}
	o, err := h.svc.OSS(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	for _, q := range o.Quarters {
		if q.Start.Equal(qs) {
			data, err := ossCSV(q)
			if err != nil {
				fail(c, err)
				return
			}
			download(c, "oss-"+q.Start.Format("2006-01-02")+".csv", "text/csv; charset=utf-8", data)
			return
		}
	}
	middleware.Fail(c, http.StatusNotFound, "NOT_FOUND", "quarter not found")
}
