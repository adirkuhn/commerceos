//go:build integration

package repositories_test

import (
	"bytes"
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/incomingread"
	"github.com/adirkuhn/commerceos/domain/incoming"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type capFiles struct{}

func (capFiles) Get(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader([]byte("%PDF-1.4"))), nil
}

// capText is a text layer the rules find no lines in, so the AI is wanted.
type capText struct{}

func (capText) ExtractText([]byte) (string, error) {
	return "Factuurdatum: 12-05-2026\nTe betalen: 30,25\n", nil
}

type capCompany struct {
	settingsDomain.CompanyProfileRepository
}

func (capCompany) Get(context.Context) (*settingsDomain.CompanyProfile, error) {
	return &settingsDomain.CompanyProfile{LegalName: "Example Shop B.V."}, nil
}

// capAI is a slow AI connection counting how often it is asked.
type capAI struct{ calls atomic.Int32 }

func (a *capAI) Resolve(context.Context) (procurementDomain.AIDocumentParser, error) { return a, nil }
func (a *capAI) ExtractLineItems(context.Context, procurementDomain.DocumentInput) (procurementDomain.DocumentExtractionResult, error) {
	a.calls.Add(1)
	time.Sleep(300 * time.Millisecond)
	return procurementDomain.DocumentExtractionResult{}, nil
}

// QA3 (#210): many readers of one document at once (clicks on "Read
// again", a job delivered twice) ask the AI at most incoming.MaxAIReads
// times in all, and every ask is counted.
func TestIncomingRead_ConcurrentReadersAskTheAIAtMostMaxAIReads(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	var docID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		seedIncoming(t, ctx, gdb)
		now := time.Now().UTC()
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: d.ID, FileName: "scan.pdf", ContentType: "application/pdf",
			SizeBytes: 8, SHA256: "cd0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcd", URL: "mem://scan", CreatedAt: now}))
		docID = d.ID
		return nil
	}))

	ai := &capAI{}
	reader := incomingread.NewReader(incomingread.Deps{
		DB: gdb, Documents: repo, Recognitions: repo, Memory: repo, Suppliers: repositories.NewSupplierRepo(gdb),
		VATCodes: repositories.NewVATCodeRepo(gdb), Company: capCompany{}, Shop: repositories.NewTenantSettingsRepo(gdb),
		Files: capFiles{}, TextLayer: capText{}, AI: ai, Outbox: repositories.NewOutboxRepository(gdb),
	})

	const readers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- reader.Read(ctx, docID)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var rec *incoming.Recognition
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var err error
		rec, err = repo.GetRecognition(ctx, docID)
		return err
	}))
	require.NotNil(t, rec)
	calls := int(ai.calls.Load())
	assert.GreaterOrEqual(t, calls, 1)
	assert.LessOrEqual(t, calls, incoming.MaxAIReads, "never more AI calls than the cap")
	assert.Equal(t, calls, rec.AIReads, "every ask counted, none left reserved")
	assert.Empty(t, rec.AIReadReservations, "every reader ended its reservation (#224)")
	assert.Equal(t, incoming.ReadDone, rec.Status)
}

// QA4 (#224): a reader that crashed after taking the last AI read left it
// reserved in the database. The next reading, once the reservation is
// older than incoming.AIReadReservationTimeout, gives it back in its first
// transaction and asks the AI; the reservations round-trip, each with its
// own id, and a younger one of a reader still at work stands (#232).
func TestIncomingRead_AStaleAIReadReservationIsGivenBack(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC()
	var docID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		seedIncoming(t, ctx, gdb)
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))
		require.NoError(t, repo.AddAttachment(ctx, &incoming.Attachment{DocumentID: d.ID, FileName: "scan.pdf", ContentType: "application/pdf",
			SizeBytes: 8, SHA256: "cd0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcd", URL: "mem://scan", CreatedAt: now}))
		docID = d.ID
		rec, err := repo.LockRecognition(ctx, *d, now)
		require.NoError(t, err)
		crashed := now.Add(-incoming.AIReadReservationTimeout - time.Minute)
		rec.AIReads = incoming.MaxAIReads
		rec.AIReadReservations = []incoming.AIReadReservation{{ID: "crashed", At: crashed}, {ID: "at-work", At: now.Add(-time.Minute)}}
		return repo.SaveRecognition(ctx, rec)
	}))
	get := func() *incoming.Recognition {
		var rec *incoming.Recognition
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			rec, err = repo.GetRecognition(ctx, docID)
			return err
		}))
		require.NotNil(t, rec)
		return rec
	}
	stored := get()
	require.Len(t, stored.AIReadReservations, 2)
	assert.Equal(t, "crashed", stored.AIReadReservations[0].ID)
	assert.WithinDuration(t, now.Add(-incoming.AIReadReservationTimeout-time.Minute), stored.AIReadReservations[0].At, time.Millisecond)
	assert.Equal(t, "at-work", stored.AIReadReservations[1].ID)

	ai := &capAI{}
	reader := incomingread.NewReader(incomingread.Deps{
		DB: gdb, Documents: repo, Recognitions: repo, Memory: repo, Suppliers: repositories.NewSupplierRepo(gdb),
		VATCodes: repositories.NewVATCodeRepo(gdb), Company: capCompany{}, Shop: repositories.NewTenantSettingsRepo(gdb),
		Files: capFiles{}, TextLayer: capText{}, AI: ai, Outbox: repositories.NewOutboxRepository(gdb),
	})
	require.NoError(t, reader.Read(ctx, docID))

	assert.EqualValues(t, 1, ai.calls.Load(), "the read the crashed reader took is given back and asked")
	rec := get()
	assert.Equal(t, incoming.MaxAIReads, rec.AIReads)
	require.Len(t, rec.AIReadReservations, 1, "the stale one is gone and this read's ended")
	assert.Equal(t, "at-work", rec.AIReadReservations[0].ID, "the other reader's reservation stands")
	assert.Equal(t, incoming.ReadDone, rec.Status)
}
