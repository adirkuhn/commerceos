// Package collections serves the admin Collections API (api/collections).
package collections

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	gencollections "github.com/adirkuhn/commerceos/api/collections"
	appcollections "github.com/adirkuhn/commerceos/application/collections"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type UseCases struct {
	List interface {
		Execute(ctx context.Context, publishedOnly bool, page, perPage int) ([]collections.Collection, int64, error)
	}
	Get interface {
		Execute(ctx context.Context, id string) (*appcollections.CollectionDetail, error)
	}
	Create interface {
		Execute(ctx context.Context, d collections.Draft, productIDs []string) (*collections.Collection, error)
	}
	Update interface {
		Execute(ctx context.Context, id string, d collections.Draft, productIDs []string) (*collections.Collection, error)
	}
	Delete interface {
		Execute(ctx context.Context, id string) error
	}
	SetProducts interface {
		Execute(ctx context.Context, id string, productIDs []string) error
	}
	ProductCollections interface {
		Execute(ctx context.Context, productID string) ([]collections.Collection, error)
	}
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ gencollections.ServerInterface = (*Handler)(nil)

// Register mounts the API on a JWT group. Who may write is the role
// guard's: owners and admins, and a customer_user holding the route's
// rule (pms.collections.create, ...), as for products (#231 follow-up).
func Register(rg gin.IRouter, h *Handler) {
	gencollections.RegisterHandlers(rg, h)
}

// NewUseCases wires the use cases on the real adapters.
func NewUseCases(db *gorm.DB) UseCases {
	deps := appcollections.Deps{DB: db, Repo: repositories.NewCollectionRepo(db), Outbox: repositories.NewOutboxRepository(db), Now: time.Now}
	getProduct := apppms.NewGetProductUseCase(db, repositories.NewProductRepo(db), repositories.NewVariantRepo(db), repositories.NewSKURepo(db))
	return UseCases{
		List: appcollections.NewListCollectionsUseCase(deps), Get: appcollections.NewGetCollectionUseCase(deps),
		Create: appcollections.NewCreateCollectionUseCase(deps), Update: appcollections.NewUpdateCollectionUseCase(deps),
		Delete: appcollections.NewDeleteCollectionUseCase(deps), SetProducts: appcollections.NewSetCollectionProductsUseCase(deps),
		// The product check goes through the PMS module's own use case.
		ProductCollections: appcollections.NewListProductCollectionsUseCase(db, getProduct, deps.Repo),
	}
}

func fail(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, collections.ErrCollectionNotFound), errors.Is(err, pms.ErrProductNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, collections.ErrSlugTaken), errors.Is(err, collections.ErrNotManual):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, collections.ErrInvalidCollection):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("collections: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return true
}

func (h *Handler) ListCollections(c *gin.Context, params gencollections.ListCollectionsParams) {
	page, perPage := 1, 20
	if params.Page != nil {
		page = *params.Page
	}
	if params.PerPage != nil {
		perPage = *params.PerPage
	}
	list, total, err := h.uc.List.Execute(c.Request.Context(), false, page, perPage)
	if fail(c, err) {
		return
	}
	data := make([]gencollections.Collection, len(list))
	for i, col := range list {
		data[i] = toGen(col, nil)
	}
	t := int(total)
	c.JSON(http.StatusOK, gencollections.CollectionListResponse{Data: &data, Total: &t})
}

func (h *Handler) GetCollection(c *gin.Context, id uuid.UUID) {
	d, err := h.uc.Get.Execute(c.Request.Context(), id.String())
	if fail(c, err) {
		return
	}
	middleware.OK(c, toGen(d.Collection, d.ProductIDs))
}

// productIDs turns product_ids into ids: nil when null or left out (the
// products stay as they are), an empty list when sent empty.
func productIDs(in *[]openapi_types.UUID) []string {
	if in == nil {
		return nil
	}
	ids := make([]string, len(*in))
	for i, p := range *in {
		ids[i] = p.String()
	}
	return ids
}

// CreateCollection creates a collection; a manual one with its products
// (product_ids) in the same call (#231).
func (h *Handler) CreateCollection(c *gin.Context) {
	var req gencollections.CollectionCreateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	d := fromInput(gencollections.CollectionInput{
		Name: req.Name, Slug: req.Slug, Description: req.Description, ImageAssetId: req.ImageAssetId, SeoTitle: req.SeoTitle,
		SeoDescription: req.SeoDescription, Type: req.Type, Match: req.Match, Rules: req.Rules, Sort: req.Sort,
		Published: req.Published, Translations: req.Translations,
	})
	ids := productIDs(req.ProductIds)
	col, err := h.uc.Create.Execute(c.Request.Context(), d, ids)
	if fail(c, err) {
		return
	}
	c.JSON(http.StatusCreated, middleware.APIResponse{Data: toGen(*col, ids)})
}

// UpdateCollection replaces a collection's settings; a manual one's
// products too (product_ids), in the same call and transaction (#243).
func (h *Handler) UpdateCollection(c *gin.Context, id uuid.UUID) {
	var req gencollections.CollectionUpdateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	d := fromInput(gencollections.CollectionInput{
		Name: req.Name, Slug: req.Slug, Description: req.Description, ImageAssetId: req.ImageAssetId, SeoTitle: req.SeoTitle,
		SeoDescription: req.SeoDescription, Type: req.Type, Match: req.Match, Rules: req.Rules, Sort: req.Sort,
		Published: req.Published, Translations: req.Translations,
	})
	ids := productIDs(req.ProductIds)
	col, err := h.uc.Update.Execute(c.Request.Context(), id.String(), d, ids)
	if fail(c, err) {
		return
	}
	middleware.OK(c, toGen(*col, ids))
}

func (h *Handler) DeleteCollection(c *gin.Context, id uuid.UUID) {
	if fail(c, h.uc.Delete.Execute(c.Request.Context(), id.String())) {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) SetCollectionProducts(c *gin.Context, id uuid.UUID) {
	var req gencollections.SetProductsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ids := productIDs(&req.ProductIds)
	if fail(c, h.uc.SetProducts.Execute(c.Request.Context(), id.String(), ids)) {
		return
	}
	h.GetCollection(c, id)
}

func (h *Handler) ListProductCollections(c *gin.Context, id uuid.UUID) {
	list, err := h.uc.ProductCollections.Execute(c.Request.Context(), id.String())
	if fail(c, err) {
		return
	}
	data := make([]gencollections.ProductCollection, len(list))
	for i, col := range list {
		data[i] = toProductCollection(col)
	}
	middleware.OK(c, data)
}
