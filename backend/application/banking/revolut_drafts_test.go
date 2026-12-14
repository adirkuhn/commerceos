package banking_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// fakeDrafts is Revolut's payment drafts.
type fakeDrafts struct {
	got    []bankfeed.Draft
	access []bankfeed.KeyAccess
	err    error
}

func (f *fakeDrafts) CreateDraft(_ context.Context, a bankfeed.KeyAccess, d bankfeed.Draft) (string, error) {
	f.got, f.access = append(f.got, d), append(f.access, a)
	if f.err != nil {
		return "", f.err
	}
	return "draft-1", nil
}

type draftDeps struct {
	batchDeps
	drafts   *fakeDrafts
	conns    *memConns
	settings *memSettings
	revolut  string
}

// setupDrafts is a shop paying from its main account, which it reads
// through a Revolut connection, with Revolut drafts switched on.
func setupDrafts(t *testing.T) (*bankingapp.Service, draftDeps, string) {
	t.Helper()
	svc, bd, acc := setupBatches(t)
	d := draftDeps{batchDeps: bd, drafts: &fakeDrafts{}, conns: newMemConns(), settings: newMemSettings()}
	shopSettings(t, d.settings, true)
	st := d.settings.byTenant[tenantID]
	st.SetRevolutDrafts(true, acc, now)
	d.settings.byTenant[tenantID] = st
	key, err := crypto.Encrypt(secret, "payments-key")
	require.NoError(t, err)
	c := banking.Connection{TenantID: tenantID, Provider: banking.FeedRevolut, BankName: "Revolut Business", KeyEncrypted: key}
	require.NoError(t, d.conns.CreateConnection(context.Background(), &c))
	c.Accounts = []banking.LinkedAccount{{AccountID: acc, ExternalID: "rev-eur"}}
	d.conns.byID[c.ID] = c
	d.revolut = c.ID
	svc.WithFeeds(bankingapp.Feeds{Keys: newFakeBank(), Drafts: d.drafts, Secret: secret}, d.conns, d.settings, nil)
	return svc, d, acc
}

func revolutBatch(acc string, docs ...string) banking.BatchInput {
	in := banking.BatchInput{Method: banking.MethodRevolut, AccountID: acc, ExecutionDate: tomorrow()}
	for _, id := range docs {
		in.Items = append(in.Items, banking.BatchItemInput{DocumentID: id})
	}
	return in
}

func TestRevolutDraft_PutsTheBatchInRevolutAndLeavesItUnpaid(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")

	b, problems, err := svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))

	require.NoError(t, err)
	assert.Empty(t, problems)
	assert.Equal(t, banking.MethodRevolut, b.Method)
	assert.Equal(t, "draft-1", b.RevolutDraftID)
	assert.Equal(t, banking.BatchExported, b.Status(), "waiting in Revolut")
	require.Len(t, d.drafts.got, 1)
	draft := d.drafts.got[0]
	assert.Equal(t, "rev-eur", draft.AccountID, "paid from the Revolut account read into the main account")
	assert.Equal(t, b.RevolutTitle(), draft.Title)
	assert.Equal(t, []bankfeed.DraftPayment{{Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", BIC: "INGBNL2A", AmountMinor: 6050, Currency: "EUR", Reference: "INV-1"}}, draft.Payments)
	assert.Equal(t, bankfeed.KeyAccess{Key: "payments-key"}, d.drafts.access[0])
	assert.Contains(t, d.outbox.Subjects(), "bank.payment_batch.sent_to_revolut")
	for _, e := range d.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "NL20INGB")
	}

	assert.Empty(t, d.inc.byID["doc-1"].Payments, "paid only when the bank shows it")
	payees, err := svc.Payables(shopCtx(), []string{"doc-1"})
	require.NoError(t, err)
	require.Len(t, payees, 1)
	require.NotNil(t, payees[0].Batch)
	assert.Equal(t, banking.MethodRevolut, payees[0].Batch.Method, "the invoice says it waits in a Revolut draft")
	assert.ErrorIs(t, payees[0].Problem(6050), banking.ErrBatchInOtherBatch)

	_, problems, err = svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))
	assert.ErrorIs(t, err, banking.ErrBatchItemsInvalid, "never in two drafts")
	require.Len(t, problems, 1)
	assert.ErrorIs(t, problems[0].Err, banking.ErrBatchInOtherBatch)
	assert.Len(t, d.drafts.got, 1)

	_, err = svc.ExportBatch(shopCtx(), b.ID)
	assert.ErrorIs(t, err, banking.ErrBatchRevolutDraft)
}

func TestRevolutDraft_SignsWithTheConnectionsKey(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	pem, err := crypto.NewSigningKey()
	require.NoError(t, err)
	sealed, err := crypto.Encrypt(secret, pem)
	require.NoError(t, err)
	c := d.conns.byID[d.revolut]
	c.SigningKeyEncrypted = sealed
	d.conns.byID[d.revolut] = c

	_, _, err = svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))

	require.NoError(t, err)
	assert.Equal(t, pem, d.drafts.access[0].SigningKey)
}

func TestRevolutDraft_ARefusalLeavesNothing(t *testing.T) {
	for cause, want := range map[error]error{
		&bankfeed.PayeeError{Index: 0, Err: fmt.Errorf("%w (400 Invalid IBAN)", bankfeed.ErrPayeeRefused)}: banking.ErrBatchRevolutCounterparty,
		fmt.Errorf("%w (403)", bankfeed.ErrPermission):                                                     banking.ErrBatchRevolutPermission,
		fmt.Errorf("%w (400)", bankfeed.ErrDraftRefused):                                                   banking.ErrBatchRevolutRefused,
		fmt.Errorf("%w (401)", bankfeed.ErrKeyRejected):                                                    banking.ErrConnectionKeyRejected,
		fmt.Errorf("%w (signature)", bankfeed.ErrSignature):                                                banking.ErrConnectionSignature,
	} {
		svc, d, acc := setupDrafts(t)
		d.supplierBill("doc-1", "INV-1", "sup-1")
		d.drafts.err = cause

		_, _, err := svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))

		assert.ErrorIs(t, err, want)
		assert.Empty(t, d.batches.byID, "%v: the invoice can be paid again", want)
		assert.NotContains(t, err.Error(), "Invalid IBAN", "Revolut's words stay in the log")
	}
}

func TestRevolutDraft_ARefusedPayeeIsNamed(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	d.drafts.err = &bankfeed.PayeeError{Index: 0, Err: bankfeed.ErrPayeeRefused}

	_, _, err := svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))

	detail, ok := errs.DetailOf(err)
	assert.True(t, ok)
	assert.Equal(t, "Beispiel GmbH", detail)
}

func TestRevolutDraft_NoAnswerKeepsTheBatchToSendAgain(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")
	d.drafts.err = fmt.Errorf("%w: 502", bankfeed.ErrFailed)

	_, _, err := svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))

	assert.ErrorIs(t, err, banking.ErrBatchRevolutUnsure)
	require.Len(t, d.batches.byID, 1, "kept: Revolut may have made the draft")
	var id string
	for id = range d.batches.byID {
	}
	assert.Equal(t, banking.BatchDraft, d.batches.byID[id].Status())

	d.drafts.err = nil
	b, err := svc.SendBatchToRevolut(shopCtx(), id)

	require.NoError(t, err)
	assert.Equal(t, "draft-1", b.RevolutDraftID)
	require.Len(t, d.drafts.got, 2)
	assert.Equal(t, d.drafts.got[0].Title, d.drafts.got[1].Title, "the same title finds a draft made the first time")
	_, err = svc.SendBatchToRevolut(shopCtx(), id)
	assert.ErrorIs(t, err, banking.ErrBatchRevolutSent)
}

func TestRevolutDraft_Refused(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	d.supplierBill("doc-1", "INV-1", "sup-1")

	other, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Other", Kind: banking.KindBank, IBAN: "NL20INGB0001234567", Currency: "EUR", Active: true})
	require.NoError(t, err)
	_, _, err = svc.CreateBatch(shopCtx(), revolutBatch(other.ID, "doc-1"))
	assert.ErrorIs(t, err, banking.ErrBatchRevolutAccount, "not read through Revolut")
	_, err = svc.CheckBatch(shopCtx(), revolutBatch(other.ID, "doc-1"))
	assert.ErrorIs(t, err, banking.ErrBatchRevolutAccount)

	st := d.settings.byTenant[tenantID]
	st.SetRevolutDrafts(false, acc, now)
	d.settings.byTenant[tenantID] = st
	_, _, err = svc.CreateBatch(shopCtx(), revolutBatch(acc, "doc-1"))
	assert.ErrorIs(t, err, banking.ErrBatchRevolutOff)
	assert.Empty(t, d.drafts.got)

	sepaBatch, _, err := svc.CreateBatch(shopCtx(), banking.BatchInput{AccountID: acc, ExecutionDate: tomorrow(), Items: []banking.BatchItemInput{{DocumentID: "doc-1"}}})
	require.NoError(t, err)
	_, err = svc.SendBatchToRevolut(shopCtx(), sepaBatch.ID)
	assert.ErrorIs(t, err, banking.ErrBatchNotRevolut)
}

func TestRevolutPayOptions(t *testing.T) {
	svc, d, acc := setupDrafts(t)

	o, err := svc.RevolutPayOptions(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, bankingapp.RevolutPayOptions{Offered: true, DefaultAccountID: acc, AccountIDs: []string{acc}}, o)

	st := d.settings.byTenant[tenantID]
	st.SetRevolutDrafts(false, "", now)
	d.settings.byTenant[tenantID] = st
	o, err = svc.RevolutPayOptions(shopCtx())
	require.NoError(t, err)
	assert.False(t, o.Offered)
}

func TestUpdateRevolutDrafts(t *testing.T) {
	svc, d, acc := setupDrafts(t)
	ctx := tenant.WithRole(shopCtx(), tenant.RoleCustomerAdmin)

	v, err := svc.UpdateRevolutDrafts(ctx, true, acc)
	require.NoError(t, err)
	assert.True(t, v.RevolutDrafts)
	assert.Equal(t, acc, v.RevolutDraftsAccountID)
	assert.True(t, v.RevolutDraftsOffered)
	assert.Contains(t, d.outbox.Subjects(), "bank.connection_settings.updated")

	_, err = svc.UpdateRevolutDrafts(ctx, true, "not-revolut")
	assert.ErrorIs(t, err, banking.ErrBatchRevolutAccount)
	_, err = svc.UpdateRevolutDrafts(tenant.WithRole(shopCtx(), tenant.RoleCustomerUser), false, "")
	assert.True(t, errors.Is(err, banking.ErrConnectionForbidden))
	v, err = svc.UpdateRevolutDrafts(ctx, false, "")
	require.NoError(t, err)
	assert.False(t, v.RevolutDrafts)
}
