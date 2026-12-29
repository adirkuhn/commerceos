package suppliers

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gensuppliers "github.com/adirkuhn/commerceos/api/suppliers"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/patch"
)

// ── Use-case interfaces (defined at point of use — ISP) ──────────────────────

type listSuppliersUC interface {
	Execute(ctx context.Context) ([]suppliersDomain.Supplier, error)
}
type getSupplierUC interface {
	Execute(ctx context.Context, id string) (*suppliersDomain.Supplier, error)
}
type createSupplierUC interface {
	Execute(ctx context.Context, in appsuppliers.CreateSupplierInput) (*suppliersDomain.Supplier, error)
}
type updateSupplierUC interface {
	Execute(ctx context.Context, in appsuppliers.UpdateSupplierInput) (*suppliersDomain.Supplier, error)
}
type deleteSupplierUC interface {
	Execute(ctx context.Context, id string) error
}

// ── Handler ───────────────────────────────────────────────────────────────────

type Handler struct {
	dedupe         partyDedupe
	listSuppliers  listSuppliersUC
	getSupplier    getSupplierUC
	createSupplier createSupplierUC
	updateSupplier updateSupplierUC
	deleteSupplier deleteSupplierUC
}

// NewHandler constructs a Handler with injected use cases (useful for testing).
func NewHandler(
	listSuppliers listSuppliersUC,
	getSupplier getSupplierUC,
	createSupplier createSupplierUC,
	updateSupplier updateSupplierUC,
	deleteSupplier deleteSupplierUC,
) *Handler {
	return &Handler{
		listSuppliers:  listSuppliers,
		getSupplier:    getSupplier,
		createSupplier: createSupplier,
		updateSupplier: updateSupplier,
		deleteSupplier: deleteSupplier,
	}
}

var _ gensuppliers.ServerInterface = (*Handler)(nil)

// Register is the production wiring: creates the repo + use cases, then
// mounts the generated routes (matching the OpenAPI spec exactly).
func Register(rg gin.IRouter, db *gorm.DB) {
	supplierRepo := repositories.NewSupplierRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)

	h := NewHandler(
		appsuppliers.NewListSuppliersUseCase(db, supplierRepo),
		appsuppliers.NewGetSupplierUseCase(db, supplierRepo),
		appsuppliers.NewCreateSupplierUseCase(db, supplierRepo, outboxRepo),
		appsuppliers.NewUpdateSupplierUseCase(db, supplierRepo, outboxRepo),
		appsuppliers.NewDeleteSupplierUseCase(db, supplierRepo, outboxRepo),
	)
	h.WithDedupe(appparties.NewService(appparties.Deps{DB: db, Store: repositories.NewPartyRepo(db),
		Customers: repositories.NewCustomerRepo(db), Suppliers: supplierRepo, Locks: repositories.NewPeriodsRepo(db), Outbox: outboxRepo}))
	gensuppliers.RegisterHandlers(rg, h)
}

// ── Route handlers ───────────────────────────────────────────────────────────

func (h *Handler) ListSuppliers(c *gin.Context) {
	suppliersList, err := h.listSuppliers.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	resp := make([]gensuppliers.Supplier, len(suppliersList))
	for i, s := range suppliersList {
		resp[i] = toGenSupplier(s)
	}
	c.JSON(http.StatusOK, gensuppliers.SupplierListResponse{Data: &resp})
}

func (h *Handler) GetSupplier(c *gin.Context, id gensuppliers.Id) {
	supplier, err := h.getSupplier.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenSupplier(*supplier)
	c.JSON(http.StatusOK, gensuppliers.SupplierResponse{Data: &resp})
}

func (h *Handler) CreateSupplier(c *gin.Context) {
	var req gensuppliers.CreateSupplierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if req.Name == "" {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrRequiredFieldsMissing)
		return
	}
	leadTimeDays := ptrToIntPtr(req.LeadTimeDays)
	supplier, err := h.createSupplier.Execute(c.Request.Context(), appsuppliers.CreateSupplierInput{
		Name: req.Name, Email: strPtrOr(req.Email), Phone: strPtrOr(req.Phone), Country: strPtrOr(req.Country),
		LeadTimeDays: leadTimeDays, Status: suppliersDomain.SupplierStatus(req.Status), Notes: strPtrOr(req.Notes),
		Details:         valueOr(toDomainDetails(req.Details)),
		PaymentTermDays: ptrToIntPtr(req.PaymentTermDays), DefaultLedgerAccountID: req.DefaultLedgerAccountId,
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenSupplier(*supplier)
	c.JSON(http.StatusCreated, gensuppliers.SupplierResponse{Data: &resp})
}

// UpdateSupplier is a partial update: a property the body leaves out keeps
// its saved value; null clears one that may be empty.
func (h *Handler) UpdateSupplier(c *gin.Context, id gensuppliers.Id) {
	raw, err := c.GetRawData()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var req gensuppliers.UpdateSupplierRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	keys, err := patch.Keys(raw)
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if _, ok := keys["name"]; ok && valueOr(req.Name) == "" {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrRequiredFieldsMissing)
		return
	}
	in := appsuppliers.UpdateSupplierInput{
		ID:                     id,
		Name:                   patch.From(keys, "name", valueOr(req.Name)),
		Email:                  patch.From(keys, "email", valueOr(req.Email)),
		Phone:                  patch.From(keys, "phone", valueOr(req.Phone)),
		Country:                patch.From(keys, "country", valueOr(req.Country)),
		LeadTimeDays:           patch.From(keys, "lead_time_days", ptrToIntPtr(req.LeadTimeDays)),
		PaymentTermDays:        patch.From(keys, "payment_term_days", ptrToIntPtr(req.PaymentTermDays)),
		DefaultLedgerAccountID: patch.From(keys, "default_ledger_account_id", req.DefaultLedgerAccountId),
		Notes:                  patch.From(keys, "notes", valueOr(req.Notes)),
	}
	if req.Status != nil {
		in.Status = patch.Of(suppliersDomain.SupplierStatus(*req.Status))
	}
	if d := toDomainDetails(req.Details); d != nil {
		in.Details = patch.Of(*d)
	}
	supplier, err := h.updateSupplier.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenSupplier(*supplier)
	c.JSON(http.StatusOK, gensuppliers.SupplierResponse{Data: &resp})
}

func (h *Handler) DeleteSupplier(c *gin.Context, id gensuppliers.Id) {
	err := h.deleteSupplier.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, gensuppliers.EmptyResponse{})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func strPtrOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrToIntPtr(i *int32) *int {
	if i == nil {
		return nil
	}
	v := int(*i)
	return &v
}

func toGenSupplier(s suppliersDomain.Supplier) gensuppliers.Supplier {
	var leadTimeDays *int32
	if s.LeadTimeDays != nil {
		v := int32(*s.LeadTimeDays) // #nosec G115 -- came in as an int32 (contract), stored as INTEGER
		leadTimeDays = &v
	}
	return gensuppliers.Supplier{
		Id: s.ID, TenantId: s.TenantID, Name: s.Name, Email: s.Email, Phone: s.Phone, Country: s.Country,
		LeadTimeDays: leadTimeDays, Status: gensuppliers.SupplierStatus(s.Status), Notes: s.Notes,
		Details: gensuppliers.SupplierDetails{
			Address1: s.Details.Address1, Address2: s.Details.Address2, Postcode: s.Details.Postcode, City: s.Details.City,
			VatNumber: s.Details.VATNumber, KvkNumber: s.Details.KVKNumber, Iban: s.Details.IBAN, Bic: s.Details.BIC,
		},
		PaymentTermDays: intToInt32Ptr(s.PaymentTermDays), DefaultLedgerAccountId: s.DefaultLedgerAccountID,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func intToInt32Ptr(i *int) *int32 {
	if i == nil {
		return nil
	}
	v := int32(*i) // #nosec G115 -- payment term days: 0-365 in the contract
	return &v
}

func toDomainDetails(d *gensuppliers.SupplierDetails) *suppliersDomain.Details {
	if d == nil {
		return nil
	}
	return &suppliersDomain.Details{
		Address1: d.Address1, Address2: d.Address2, Postcode: d.Postcode, City: d.City,
		VATNumber: d.VatNumber, KVKNumber: d.KvkNumber, IBAN: d.Iban, BIC: d.Bic,
	}
}

func valueOr[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, suppliersDomain.ErrSupplierNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, suppliersDomain.ErrInvalidIBAN), errors.Is(err, suppliersDomain.ErrInvalidBIC),
		errors.Is(err, suppliersDomain.ErrInvalidPaymentTerm), errors.Is(err, suppliersDomain.ErrCategoryNotCost):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("suppliers: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
