package collections_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcollections "github.com/adirkuhn/commerceos/application/collections"
	"github.com/adirkuhn/commerceos/domain/collections"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/domain/locale"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/collections"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

const (
	secret = "s"
	colID  = "11111111-1111-4111-8111-111111111111"
	prodID = "22222222-2222-4222-8222-222222222222"
)

type stub struct {
	err      error
	gotDraft collections.Draft
	gotIDs   []string
	gotProd  string
}

func (s *stub) sample() collections.Collection {
	c := collections.Collection{ID: colID, CreatedAt: time.Unix(0, 0), UpdatedAt: time.Unix(0, 0)}
	c.Draft = collections.Draft{Name: "Sale", Slug: "sale", Type: collections.TypeSmart, Match: collections.MatchAny, Sort: collections.SortNewest,
		Rules:        []collections.Rule{{Field: collections.FieldAddedWithinDays, Days: 30}},
		Translations: map[locale.Locale]collections.Texts{locale.English: {Name: "Deals"}}}
	return c
}

type listF func(context.Context, bool, int, int) ([]collections.Collection, int64, error)

func (f listF) Execute(ctx context.Context, p bool, a, b int) ([]collections.Collection, int64, error) {
	return f(ctx, p, a, b)
}

type getF func(context.Context, string) (*appcollections.CollectionDetail, error)

func (f getF) Execute(ctx context.Context, id string) (*appcollections.CollectionDetail, error) {
	return f(ctx, id)
}

type createF func(context.Context, collections.Draft, []string) (*collections.Collection, error)

func (f createF) Execute(ctx context.Context, d collections.Draft, ids []string) (*collections.Collection, error) {
	return f(ctx, d, ids)
}

type updateF func(context.Context, string, collections.Draft, []string) (*collections.Collection, error)

func (f updateF) Execute(ctx context.Context, id string, d collections.Draft, ids []string) (*collections.Collection, error) {
	return f(ctx, id, d, ids)
}

type deleteF func(context.Context, string) error

func (f deleteF) Execute(ctx context.Context, id string) error { return f(ctx, id) }

type setF func(context.Context, string, []string) error

func (f setF) Execute(ctx context.Context, id string, ids []string) error { return f(ctx, id, ids) }

type productCollectionsF func(context.Context, string) ([]collections.Collection, error)

func (f productCollectionsF) Execute(ctx context.Context, id string) ([]collections.Collection, error) {
	return f(ctx, id)
}

func router(s *stub) *gin.Engine { return routerGuarded(s, nil) }

// permissions answers the role guard: the rules a customer_user holds.
type permissions map[iamDomain.Rule]bool

func (p permissions) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	return p[rule], nil
}

// routerGuarded mounts the API behind the role guard (as the API does)
// when perms is given.
func routerGuarded(s *stub, perms permissions) *gin.Engine {
	uc := handler.UseCases{
		List: listF(func(context.Context, bool, int, int) ([]collections.Collection, int64, error) {
			return []collections.Collection{s.sample()}, 1, s.err
		}),
		Get: getF(func(context.Context, string) (*appcollections.CollectionDetail, error) {
			return &appcollections.CollectionDetail{Collection: s.sample(), ProductIDs: []string{prodID}}, s.err
		}),
		Create: createF(func(_ context.Context, d collections.Draft, ids []string) (*collections.Collection, error) {
			s.gotDraft, s.gotIDs = d, ids
			c := s.sample()
			return &c, s.err
		}),
		Update: updateF(func(_ context.Context, _ string, d collections.Draft, ids []string) (*collections.Collection, error) {
			s.gotDraft, s.gotIDs = d, ids
			c := s.sample()
			return &c, s.err
		}),
		Delete:      deleteF(func(context.Context, string) error { return s.err }),
		SetProducts: setF(func(_ context.Context, _ string, ids []string) error { s.gotIDs = ids; return s.err }),
		ProductCollections: productCollectionsF(func(_ context.Context, id string) ([]collections.Collection, error) {
			s.gotProd = id
			return []collections.Collection{s.sample()}, s.err
		}),
	}
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	var guard *middleware.RoleGuard
	if perms != nil {
		guard = middleware.NewRoleGuard(middleware.RouteAccess{Systems: map[string]middleware.System{"collections": {Name: "pms"}}}, perms)
		g.Use(guard.Handler())
	}
	handler.Register(g, handler.NewHandler(uc))
	if guard != nil {
		guard.Load(r.Routes())
	}
	return r
}

func token(t *testing.T, role middleware.Role) string {
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "t", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	return s
}

func do(r *gin.Engine, method, path, body, tok string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCollections_authAndRoles(t *testing.T) {
	r := routerGuarded(&stub{}, permissions{})
	assert.Equal(t, http.StatusUnauthorized, do(r, http.MethodGet, "/api/v1/collections", "", "").Code)
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/collections", "", token(t, middleware.RoleCustomerUser)).Code)
	assert.Equal(t, http.StatusForbidden, do(r, http.MethodPost, "/api/v1/collections", `{}`, token(t, middleware.RoleCustomerUser)).Code)
}

// #231 follow-up: collections are open to rules, like products. A
// customer_user holding pms.collections.create creates a manual collection
// with its products in one call; without it, READ_ONLY_ROLE naming that
// rule. No fixed owner/admin gate stands in between.
func TestCollections_customerUserWithTheCreateRule(t *testing.T) {
	body := `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":["` + prodID + `"]}`
	user := token(t, middleware.RoleCustomerUser)

	s := &stub{}
	w := do(routerGuarded(s, permissions{"pms.collections.create": true}), http.MethodPost, "/api/v1/collections", body, user)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, []string{prodID}, s.gotIDs)

	s = &stub{}
	w = do(routerGuarded(s, permissions{"pms.collections.update": true}), http.MethodPost, "/api/v1/collections", body, user)
	require.Equal(t, http.StatusForbidden, w.Code)
	var resp middleware.APIResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Error)
	assert.Equal(t, "READ_ONLY_ROLE", resp.Error.Code)
	assert.Equal(t, "pms.collections.create", resp.Error.Detail)
	assert.Nil(t, s.gotIDs, "nothing created")
}

func TestCollections_createMapsRules(t *testing.T) {
	s := &stub{}
	body := `{"name":"Sale","slug":"sale","type":"smart","match":"any","sort":"price_asc","published":true,
		"rules":[{"field":"category","value":"c1","include_subcategories":true},{"field":"price","min_minor_units":100}]}`
	w := do(router(s), http.MethodPost, "/api/v1/collections", body, token(t, middleware.RoleCustomerOwner))

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, collections.MatchAny, s.gotDraft.Match)
	assert.True(t, s.gotDraft.Published)
	require.Len(t, s.gotDraft.Rules, 2)
	assert.True(t, s.gotDraft.Rules[0].IncludeSubcategories)
	assert.Equal(t, int64(100), *s.gotDraft.Rules[1].MinMinorUnits)
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, "sale", out["data"].(map[string]any)["slug"])
}

func TestCollections_errorMapping(t *testing.T) {
	owner := token(t, middleware.RoleCustomerOwner)
	cases := []struct {
		err    error
		method string
		path   string
		body   string
		status int
	}{
		{collections.ErrCollectionNotFound, http.MethodGet, "/api/v1/collections/" + colID, "", http.StatusNotFound},
		{collections.ErrSlugTaken, http.MethodPost, "/api/v1/collections", `{"name":"a","slug":"a","type":"manual","sort":"manual"}`, http.StatusConflict},
		{collections.ErrInvalidCollection, http.MethodPut, "/api/v1/collections/" + colID, `{"name":"a","slug":"a","type":"manual","sort":"manual"}`, http.StatusUnprocessableEntity},
		{collections.ErrNotManual, http.MethodPut, "/api/v1/collections/" + colID + "/products", `{"product_ids":[]}`, http.StatusConflict},
		{assert.AnError, http.MethodDelete, "/api/v1/collections/" + colID, "", http.StatusInternalServerError},
	}
	for _, tc := range cases {
		w := do(router(&stub{err: tc.err}), tc.method, tc.path, tc.body, owner)
		assert.Equal(t, tc.status, w.Code, "%v %s", tc.err, w.Body.String())
	}
}

func TestCollections_setProductsReturnsTheCollection(t *testing.T) {
	s := &stub{}
	w := do(router(s), http.MethodPut, "/api/v1/collections/"+colID+"/products", `{"product_ids":["`+prodID+`"]}`, token(t, middleware.RoleCustomerAdmin))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{prodID}, s.gotIDs)
	assert.Contains(t, w.Body.String(), prodID)
}

func TestCollections_createPassesTranslations(t *testing.T) {
	s := &stub{}
	body := `{"name":"Verão","slug":"verao","type":"manual","sort":"manual",
		"translations":{"en":{"name":"Summer","seo_title":"Summer deals"}}}`
	w := do(router(s), http.MethodPost, "/api/v1/collections", body, token(t, middleware.RoleCustomerOwner))

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, collections.Texts{Name: "Summer", SEOTitle: "Summer deals"}, s.gotDraft.Translations[locale.English])
	assert.Contains(t, w.Body.String(), `"translations":{"en":{"name":"Deals"}}`)
}

// #231: a manual collection is created with its products in the same call.
func TestCollections_createWithProducts(t *testing.T) {
	s := &stub{}
	body := `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":["` + prodID + `"]}`
	w := do(router(s), http.MethodPost, "/api/v1/collections", body, token(t, middleware.RoleCustomerOwner))

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, []string{prodID}, s.gotIDs)
	assert.Contains(t, w.Body.String(), `"product_ids":["`+prodID+`"]`)

	s = &stub{}
	w = do(router(s), http.MethodPost, "/api/v1/collections", `{"name":"Picks","slug":"picks","type":"manual","sort":"manual"}`, token(t, middleware.RoleCustomerOwner))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Nil(t, s.gotIDs)

	w = do(router(&stub{err: collections.ErrNotManual}), http.MethodPost, "/api/v1/collections", body, token(t, middleware.RoleCustomerOwner))
	assert.Equal(t, http.StatusConflict, w.Code)
}

// #243: an existing manual collection is saved with its products in the
// same call; with product_ids null the products are left alone.
func TestCollections_updateWithProducts(t *testing.T) {
	owner := token(t, middleware.RoleCustomerOwner)
	s := &stub{}
	body := `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":["` + prodID + `"]}`
	w := do(router(s), http.MethodPut, "/api/v1/collections/"+colID, body, owner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Picks", s.gotDraft.Name)
	assert.Equal(t, []string{prodID}, s.gotIDs)
	assert.Contains(t, w.Body.String(), `"product_ids":["`+prodID+`"]`)

	s = &stub{}
	w = do(router(s), http.MethodPut, "/api/v1/collections/"+colID, `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":[]}`, owner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotNil(t, s.gotIDs, "an empty list empties the collection")
	assert.Empty(t, s.gotIDs)

	s = &stub{}
	w = do(router(s), http.MethodPut, "/api/v1/collections/"+colID, `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":null}`, owner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, s.gotIDs, "product_ids null: the products stay")

	w = do(router(&stub{err: collections.ErrNotManual}), http.MethodPut, "/api/v1/collections/"+colID, body, owner)
	assert.Equal(t, http.StatusConflict, w.Code)
}

// #243: "update collections" alone saves a manual collection's details and
// products: one call, one rule.
func TestCollections_customerUserWithTheUpdateRule(t *testing.T) {
	body := `{"name":"Picks","slug":"picks","type":"manual","sort":"manual","product_ids":["` + prodID + `"]}`
	user := token(t, middleware.RoleCustomerUser)

	s := &stub{}
	w := do(routerGuarded(s, permissions{"pms.collections.update": true}), http.MethodPut, "/api/v1/collections/"+colID, body, user)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{prodID}, s.gotIDs)

	s = &stub{}
	w = do(routerGuarded(s, permissions{"pms.collection_products.update": true}), http.MethodPut, "/api/v1/collections/"+colID, body, user)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "pms.collections.update")
	assert.Nil(t, s.gotIDs, "nothing saved")
}
