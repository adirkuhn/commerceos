// Package mbimport serves the Moneybird import API (api/mbimport).
package mbimport

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	genmb "github.com/adirkuhn/commerceos/api/mbimport"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/mbimporttargets"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/moneybirdapi"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

// Service is application/mbimport.
type Service interface {
	Administrations(ctx context.Context, token string) ([]mbimport.Administration, error)
	Start(ctx context.Context, token, administrationID string) (*mbimport.Job, error)
	Status(ctx context.Context) (*appmb.Status, error)
	Cancel(ctx context.Context) (*mbimport.Job, error)
	Resume(ctx context.Context, token string) (*mbimport.Job, error)
	Decide(ctx context.Context, kind string, source mbimport.ID, d mbimport.Decision) (*mbimport.Review, error)
	Setup(ctx context.Context) (*appmb.Setup, error)
	SaveToken(ctx context.Context, token string) (*appmb.Setup, error)
	RemoveToken(ctx context.Context) (*appmb.Setup, error)
	TotalsService
}

type Handler struct{ svc Service }

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Sealer encrypts the token with the integrations secret.
type Sealer struct{ Secret string }

func (s Sealer) Seal(plain string) ([]byte, error) {
	out, err := crypto.Encrypt(s.Secret, plain)
	return []byte(out), err
}

func (s Sealer) Open(sealed []byte) (string, error) { return crypto.Decrypt(s.Secret, string(sealed)) }

// NewService wires the importer; the API and the scheduler share it.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer, files pms.FileStorage, secret string) *appmb.Service {
	return appmb.NewService(appmb.Deps{DB: db, Store: repositories.NewMoneybirdImportRepo(db), Source: moneybirdapi.Source{},
		Sealer: Sealer{Secret: secret}, Targets: mbimporttargets.New(db, outbox, files), Sales: mbimporttargets.NewSales(db, outbox), Outbox: outbox})
}

// Register mounts the API on rg: owners and admins see the import, only
// the owner starts, cancels or resumes it (checked by the service).
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, files pms.FileStorage, secret string) {
	Mount(rg, NewHandler(NewService(db, outbox, files, secret)))
}

func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genmb.RegisterHandlers(rg, h)
}

var conflict = []error{mbimport.ErrRunning, mbimport.ErrNotResumable, mbimport.ErrNotCancellable, mbimport.ErrReviewDecided}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	isAny := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	switch {
	case errors.Is(err, mbimport.ErrNotFound), errors.Is(err, appmb.ErrInvoiceNotImported):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, mbimport.ErrOwnerOnly):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case isAny(conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("moneybird import: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func partyOf(p mbimport.Party) genmb.MoneybirdContactParty {
	return genmb.MoneybirdContactParty{Name: p.Name(), Email: p.Email, Phone: p.Phone, VatNumber: p.VATNumber, KvkNumber: p.KVKNumber,
		Street: strings.TrimSpace(p.Street + " " + p.Street2), PostalCode: p.PostalCode, City: p.City, Country: p.Country}
}

func knownOf(k mbimport.Known) genmb.MoneybirdContactParty {
	return genmb.MoneybirdContactParty{Name: k.Name, Email: k.Email, Phone: k.Phone, VatNumber: k.VATNumber, KvkNumber: k.KVKNumber,
		PostalCode: k.PostalCode, City: k.City}
}

func toReview(rv mbimport.Review, candidates map[string]mbimport.Known) genmb.MoneybirdContactReview {
	id, _ := uuid.Parse(rv.CandidateID)
	out := genmb.MoneybirdContactReview{Kind: genmb.MoneybirdContactReviewKind(rv.Kind), SourceId: string(rv.SourceID), CandidateId: id,
		Contact: partyOf(rv.Party), CreatedAt: rv.CreatedAt}
	if k, ok := candidates[appmb.CandidateKey(rv.Kind, rv.CandidateID)]; ok {
		c := knownOf(k)
		out.Candidate = &c
	}
	if !rv.Pending() {
		d := genmb.MoneybirdContactReviewDecision(rv.Decision)
		out.Decision = &d
	}
	return out
}

func toImport(j *mbimport.Job, problems []mbimport.Problem, count int) genmb.MoneybirdImport {
	id, _ := uuid.Parse(j.ID)
	out := genmb.MoneybirdImport{Id: id, AdministrationId: j.AdministrationID, AdministrationName: j.AdministrationName,
		State: genmb.MoneybirdImportState(j.State), Step: j.Step, Failures: j.Failures, LastError: j.LastError,
		NextRunAt: j.NextRunAt, CreatedAt: j.CreatedAt, FinishedAt: j.FinishedAt, ProblemCount: count,
		Steps: []genmb.MoneybirdImportStep{}, Problems: []genmb.MoneybirdImportProblem{}, Reviews: []genmb.MoneybirdContactReview{}}
	for _, p := range j.Progress {
		out.Steps = append(out.Steps, genmb.MoneybirdImportStep{Kind: genmb.MoneybirdImportStepKind(p.Kind), Total: p.Total, Done: p.Done, Failed: p.Failed})
	}
	for _, p := range problems {
		out.Problems = append(out.Problems, genmb.MoneybirdImportProblem{Step: p.Step, SourceId: string(p.SourceID), Message: p.Message, At: p.At, Note: p.Note})
	}
	return out
}

func (h *Handler) GetMoneybirdImport(c *gin.Context) {
	st, err := h.svc.Status(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := toImport(st.Job, st.Problems, st.ProblemCount)
	out.Summary = genmb.MoneybirdImportSummary{Merged: st.Summary.Merged, Created: st.Summary.Created, ToReview: st.Summary.ToReview}
	out.ReviewCount = st.ReviewCount
	for _, rv := range st.Reviews {
		out.Reviews = append(out.Reviews, toReview(rv, st.Candidates))
	}
	c.JSON(http.StatusOK, genmb.MoneybirdImportResponse{Data: out})
}

func (h *Handler) DecideMoneybirdContact(c *gin.Context, kind genmb.DecideMoneybirdContactParamsKind, sourceID string) {
	var in genmb.MoneybirdContactDecision
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	rv, err := h.svc.Decide(c.Request.Context(), string(kind), mbimport.ID(sourceID), mbimport.Decision(in.Decision))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genmb.MoneybirdContactReviewResponse{Data: toReview(*rv, nil)})
}

func (h *Handler) StartMoneybirdImport(c *gin.Context) {
	var in genmb.StartMoneybirdImport
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	j, err := h.svc.Start(c.Request.Context(), in.Token, in.AdministrationId)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, genmb.MoneybirdImportResponse{Data: toImport(j, nil, 0)})
}

func (h *Handler) ListMoneybirdAdministrations(c *gin.Context) {
	var in genmb.MoneybirdToken
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	list, err := h.svc.Administrations(c.Request.Context(), in.Token)
	if err != nil {
		fail(c, err)
		return
	}
	out := genmb.MoneybirdAdministrationsResponse{Data: []genmb.MoneybirdAdministration{}}
	for _, a := range list {
		out.Data = append(out.Data, genmb.MoneybirdAdministration{Id: a.ID, Name: a.Name, Country: a.Country, Currency: a.Currency})
	}
	c.JSON(http.StatusOK, out)
}

func toSetup(s *appmb.Setup) genmb.MoneybirdImportSetupResponse {
	return genmb.MoneybirdImportSetupResponse{Data: genmb.MoneybirdImportSetup{TokenSaved: s.TokenSaved, TokenSetAt: s.TokenSetAt,
		ChartFromMoneybird: s.ChartFromMoneybird}}
}

func (h *Handler) GetMoneybirdImportSetup(c *gin.Context) {
	s, err := h.svc.Setup(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSetup(s))
}

func (h *Handler) SaveMoneybirdToken(c *gin.Context) {
	var in genmb.MoneybirdToken
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	s, err := h.svc.SaveToken(c.Request.Context(), in.Token)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSetup(s))
}

func (h *Handler) RemoveMoneybirdToken(c *gin.Context) {
	s, err := h.svc.RemoveToken(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSetup(s))
}

func (h *Handler) CancelMoneybirdImport(c *gin.Context) {
	j, err := h.svc.Cancel(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genmb.MoneybirdImportResponse{Data: toImport(j, nil, 0)})
}

func (h *Handler) ResumeMoneybirdImport(c *gin.Context) {
	var in genmb.MoneybirdToken
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	j, err := h.svc.Resume(c.Request.Context(), in.Token)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genmb.MoneybirdImportResponse{Data: toImport(j, nil, 0)})
}
