package oms_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubDraftRepo struct {
	byID    map[string]*omsDomain.OrderDraft
	deleted []string
	limit   int
}

func newStubDraftRepo() *stubDraftRepo {
	return &stubDraftRepo{byID: map[string]*omsDomain.OrderDraft{}}
}

func (r *stubDraftRepo) Create(_ context.Context, d *omsDomain.OrderDraft) error {
	d.ID = "draft-1"
	cp := *d
	r.byID[d.ID] = &cp
	return nil
}

func (r *stubDraftRepo) FindByID(_ context.Context, id string) (*omsDomain.OrderDraft, error) {
	d, ok := r.byID[id]
	if !ok {
		return nil, omsDomain.ErrDraftNotFound
	}
	cp := *d
	return &cp, nil
}

func (r *stubDraftRepo) List(_ context.Context, limit int) ([]omsDomain.OrderDraft, error) {
	r.limit = limit
	var out []omsDomain.OrderDraft
	for _, d := range r.byID {
		out = append(out, *d)
	}
	return out, nil
}

func (r *stubDraftRepo) Update(_ context.Context, d *omsDomain.OrderDraft) error {
	if _, ok := r.byID[d.ID]; !ok {
		return omsDomain.ErrDraftNotFound
	}
	cp := *d
	r.byID[d.ID] = &cp
	return nil
}

func (r *stubDraftRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.byID[id]; !ok {
		return omsDomain.ErrDraftNotFound
	}
	delete(r.byID, id)
	r.deleted = append(r.deleted, id)
	return nil
}

func draftCtx() context.Context {
	return tenant.WithUserID(tenant.WithTenantID(context.Background(), "t-1"), "user-1")
}

func TestOrderDrafts_saveAndRevise(t *testing.T) {
	repo := newStubDraftRepo()
	uc := appoms.NewOrderDraftsUseCase(newMockGormDBN(t, 3), repo)

	d, err := uc.Create(draftCtx(), json.RawMessage(`{"customer_note":"a"}`))
	require.NoError(t, err)
	assert.Equal(t, "draft-1", d.ID)
	assert.Equal(t, "t-1", d.TenantID)
	assert.Equal(t, "user-1", d.CreatedBy)

	d, err = uc.Update(draftCtx(), "draft-1", json.RawMessage(`{"customer_note":"b"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"customer_note":"b"}`, string(d.Content))

	got, err := uc.Get(draftCtx(), "draft-1")
	require.NoError(t, err)
	assert.JSONEq(t, `{"customer_note":"b"}`, string(got.Content))
}

func TestOrderDrafts_badContentStoresNothing(t *testing.T) {
	repo := newStubDraftRepo()
	uc := appoms.NewOrderDraftsUseCase(nil, repo)

	_, err := uc.Create(draftCtx(), json.RawMessage(`[]`))

	assert.ErrorIs(t, err, omsDomain.ErrDraftContent)
	assert.Empty(t, repo.byID)
}

func TestOrderDrafts_listAndDelete(t *testing.T) {
	repo := newStubDraftRepo()
	uc := appoms.NewOrderDraftsUseCase(newMockGormDBN(t, 4), repo)
	_, err := uc.Create(draftCtx(), json.RawMessage(`{}`))
	require.NoError(t, err)

	list, err := uc.List(draftCtx())
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, appoms.MaxListedDrafts, repo.limit)

	require.NoError(t, uc.Delete(draftCtx(), "draft-1"))
	assert.ErrorIs(t, uc.Delete(draftCtx(), "draft-1"), omsDomain.ErrDraftNotFound)
}

func TestCreateSalesOrder_fromADraftRemovesTheDraft(t *testing.T) {
	drafts := newStubDraftRepo()
	drafts.byID["draft-1"] = &omsDomain.OrderDraft{ID: "draft-1"}
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewCreateSalesOrderUseCase(newMockGormDB(t), salesOrderRepo, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, noVATCodes()).WithDrafts(drafts)
	id := "draft-1"

	_, err := uc.Execute(draftCtx(), appoms.CreateSalesOrderInput{DraftID: &id, Status: omsDomain.SalesOrderStatusPending,
		LineItems: []appoms.CreateSalesOrderLineItemInput{{FreeLine: true, Name: "Installation", Quantity: 1}}})

	require.NoError(t, err)
	assert.Equal(t, []string{"draft-1"}, drafts.deleted)
}

func TestCreateSalesOrder_fromAGoneDraftCreatesNoOrder(t *testing.T) {
	salesOrderRepo := &stubSalesOrderRepo{}
	uc := appoms.NewCreateSalesOrderUseCase(newMockGormDB(t), salesOrderRepo, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, noVATCodes()).WithDrafts(newStubDraftRepo())
	id := "draft-9"

	_, err := uc.Execute(draftCtx(), appoms.CreateSalesOrderInput{DraftID: &id, Status: omsDomain.SalesOrderStatusPending,
		LineItems: []appoms.CreateSalesOrderLineItemInput{{FreeLine: true, Name: "Installation", Quantity: 1}}})

	assert.ErrorIs(t, err, omsDomain.ErrDraftNotFound, "confirming twice does not make two orders")
}

// #231: a caller let through only by an including rule ("create orders",
// tenant.OwnRecordsOnly) may change and discard their own draft, not a
// colleague's. Anyone else -- owner, admin, holder of the drafts' own
// rules -- may change any draft.
func TestOrderDrafts_includedRuleReachesOnlyOwnDrafts(t *testing.T) {
	repo := newStubDraftRepo()
	repo.byID["mine"] = &omsDomain.OrderDraft{ID: "mine", CreatedBy: "user-1", Content: json.RawMessage(`{}`)}
	repo.byID["theirs"] = &omsDomain.OrderDraft{ID: "theirs", CreatedBy: "user-2", Content: json.RawMessage(`{"customer_note":"keep"}`)}
	uc := appoms.NewOrderDraftsUseCase(newMockGormDBN(t, 6), repo)
	own := tenant.WithOwnRecordsOnly(draftCtx())

	_, err := uc.Update(own, "theirs", json.RawMessage(`{"customer_note":"x"}`))
	assert.ErrorIs(t, err, omsDomain.ErrOrderDraftNotYours)
	assert.JSONEq(t, `{"customer_note":"keep"}`, string(repo.byID["theirs"].Content), "a colleague's draft is untouched")
	assert.ErrorIs(t, uc.Delete(own, "theirs"), omsDomain.ErrOrderDraftNotYours)
	assert.Contains(t, repo.byID, "theirs")

	_, err = uc.Update(own, "mine", json.RawMessage(`{"customer_note":"x"}`))
	require.NoError(t, err)
	require.NoError(t, uc.Delete(own, "mine"))

	_, err = uc.Update(draftCtx(), "theirs", json.RawMessage(`{"customer_note":"y"}`))
	require.NoError(t, err, "the drafts' own rule, owner or admin: any draft")
	require.NoError(t, uc.Delete(draftCtx(), "theirs"))
}

// Follow-up to #231: confirming a draft removes it, so a caller who may
// create orders but not discard any draft (tenant.OwnRecordsOnly, set by
// the role guard) may confirm only a draft they started. A colleague's
// draft is refused before anything is written: no order, the draft stays.
func TestCreateSalesOrder_ownRecordsOnlyConfirmsOnlyOwnDraft(t *testing.T) {
	newUC := func(drafts *stubDraftRepo, orders *stubSalesOrderRepo) *appoms.CreateSalesOrderUseCase {
		return appoms.NewCreateSalesOrderUseCase(newMockGormDB(t), orders, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
			&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, noVATCodes()).WithDrafts(drafts)
	}
	fresh := func() *stubDraftRepo {
		repo := newStubDraftRepo()
		repo.byID["mine"] = &omsDomain.OrderDraft{ID: "mine", CreatedBy: "user-1", Content: json.RawMessage(`{}`)}
		repo.byID["theirs"] = &omsDomain.OrderDraft{ID: "theirs", CreatedBy: "user-2", Content: json.RawMessage(`{"customer_note":"keep"}`)}
		return repo
	}
	confirm := func(ctx context.Context, uc *appoms.CreateSalesOrderUseCase, id string) error {
		_, err := uc.Execute(ctx, appoms.CreateSalesOrderInput{DraftID: &id, Status: omsDomain.SalesOrderStatusPending,
			LineItems: []appoms.CreateSalesOrderLineItemInput{{FreeLine: true, Name: "Installation", Quantity: 1}}})
		return err
	}
	own := tenant.WithOwnRecordsOnly(draftCtx())

	drafts, orders := fresh(), &stubSalesOrderRepo{}
	assert.ErrorIs(t, confirm(own, newUC(drafts, orders), "theirs"), omsDomain.ErrOrderDraftNotYours)
	assert.Empty(t, orders.created, "no order for a colleague's draft")
	require.Contains(t, drafts.byID, "theirs", "the colleague's draft stays")
	assert.JSONEq(t, `{"customer_note":"keep"}`, string(drafts.byID["theirs"].Content))
	assert.Empty(t, drafts.deleted)

	drafts, orders = fresh(), &stubSalesOrderRepo{}
	require.NoError(t, confirm(own, newUC(drafts, orders), "mine"))
	assert.Len(t, orders.created, 1)
	assert.Equal(t, []string{"mine"}, drafts.deleted)

	drafts, orders = fresh(), &stubSalesOrderRepo{}
	require.NoError(t, confirm(draftCtx(), newUC(drafts, orders), "theirs"), "owner, admin or the drafts' delete rule: any draft")
	assert.Len(t, orders.created, 1)
	assert.Equal(t, []string{"theirs"}, drafts.deleted)
}
