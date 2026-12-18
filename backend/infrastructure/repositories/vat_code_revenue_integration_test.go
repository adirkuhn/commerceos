//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

func TestVATCodeRepo_Integration_revenueAccounts(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	codes, chart := repositories.NewVATCodeRepo(db), repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()
	other, otherCtx := newTestTenant()

	var foreign string
	require.NoError(t, tenant.WithTenant(otherCtx, db, func(ctx context.Context) error {
		list := []ledger.Account{{TenantID: other, Code: "8000", Name: "Omzet", Type: ledger.Revenue}}
		require.NoError(t, chart.CreateAll(ctx, list))
		foreign = list[0].ID
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, chart.CreateAll(ctx, []ledger.Account{{TenantID: tid, Code: "8002020", Name: "1b", Type: ledger.Revenue, Taxonomy: "WOmzNohOlv"}}))
		all, err := chart.List(ctx)
		require.NoError(t, err)
		var accounts []ledger.Account
		for _, a := range all {
			if a.TenantID == tid {
				accounts = append(accounts, a)
			}
		}
		require.Len(t, accounts, 1)
		seed := vat.SeedFor("NL", "en")
		for i := range seed {
			seed[i].TenantID = tid
		}
		require.NoError(t, codes.CreateAll(ctx, seed))
		byKey := func() map[string]vat.Code {
			list, err := codes.List(ctx)
			require.NoError(t, err)
			out := map[string]vat.Code{}
			for _, c := range list {
				if c.TenantID == tid {
					out[c.Key] = c
				}
			}
			return out
		}
		low := byKey()["sales_low"]
		assert.Nil(t, low.RevenueAccountID)

		require.NoError(t, codes.SetRevenueAccounts(ctx, map[string]string{low.ID: accounts[0].ID}))
		assert.Equal(t, &accounts[0].ID, byKey()["sales_low"].RevenueAccountID)
		require.NoError(t, codes.SetRevenueAccounts(ctx, map[string]string{low.ID: ""}))
		assert.Nil(t, byKey()["sales_low"].RevenueAccountID)

		assert.ErrorIs(t, codes.SetRevenueAccounts(ctx, map[string]string{byKey()["purchase_high"].ID: accounts[0].ID}), vat.ErrCodeNotFound,
			"a purchase code has no turnover")
		return nil
	}))

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		list, err := codes.List(ctx)
		require.NoError(t, err)
		for _, c := range list {
			if c.TenantID == tid && c.Kind == vat.Sales {
				return codes.SetRevenueAccounts(ctx, map[string]string{c.ID: foreign})
			}
		}
		return nil
	})
	assert.Error(t, err, "another shop's account")
}

func TestPostingRepo_Integration_forgetSalesInvoicesAtACode(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	posting := repositories.NewPostingRepo(db)
	exec := func(ctx context.Context, q string, args ...any) {
		tx, _ := txctx.FromContext(ctx)
		require.NoError(t, tx.Exec(q, args...).Error, q)
	}
	id := func(ctx context.Context, q string, args ...any) (out string) {
		tx, _ := txctx.FromContext(ctx)
		require.NoError(t, tx.Raw(q, args...).Row().Scan(&out), q)
		return out
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		low := id(ctx, `INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, position) VALUES (?, 'sales_low', '9%', 'sales', 900, 0) RETURNING id`, tid)
		high := id(ctx, `INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, position) VALUES (?, 'sales_high', '21%', 'sales', 2100, 1) RETURNING id`, tid)
		invoice := func(code string) string {
			inv := id(ctx, `INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld') RETURNING id`, tid)
			exec(ctx, `INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_code_id)
				VALUES (?, ?, 0, 'Carne Seca', 1000, 100, ?)`, tid, inv, code)
			exec(ctx, `INSERT INTO posting_checks (tenant_id, source_type, source_id) VALUES (?, 'sales_invoice', ?)`, tid, inv)
			return inv
		}
		atLow, atHigh := invoice(low), invoice(high)

		require.NoError(t, posting.ForgetSalesInvoicesAt(ctx, low))

		count := func(inv string) (n int64) {
			tx, _ := txctx.FromContext(ctx)
			require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM posting_checks WHERE source_id = ?`, inv).Scan(&n).Error)
			return n
		}
		assert.Zero(t, count(atLow), "posts again at the next catch-up")
		assert.Equal(t, int64(1), count(atHigh))

		// At volume the lines are found by their code, not read through.
		exec(ctx, `INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name)
			SELECT ?, 'draft', 'EUR', 'en', 'Jan Voorbeeld' FROM generate_series(1, ?)`, tid, volume(5000, 500))
		exec(ctx, `INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_code_id)
			SELECT ?, i.id, 0, 'Carne Seca', 1000, 100, ? FROM invoices i WHERE i.tenant_id = ? AND i.id NOT IN (?, ?)`, tid, high, tid, atLow, atHigh)
		exec(ctx, `ANALYZE invoice_lines`)
		var plan []string
		tx, _ := txctx.FromContext(ctx)
		require.NoError(t, tx.Exec(`SET LOCAL enable_seqscan = off`).Error)
		require.NoError(t, tx.Raw(`EXPLAIN SELECT l.invoice_id FROM invoice_lines l WHERE l.vat_code_id = ?`, low).Scan(&plan).Error)
		assert.Contains(t, strings.Join(plan, "\n"), "invoice_lines_vat_code_idx")
		start := time.Now()
		require.NoError(t, posting.ForgetSalesInvoicesAt(ctx, low))
		assertNotSlow(t, time.Since(start), time.Second)
		return nil
	}))
}

// A VAT code's revenue account is in use: it can be archived, not
// deleted.
func TestLedgerRepo_Integration_aVATCodesRevenueAccountIsUsed(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo, codes := repositories.NewLedgerRepo(db), repositories.NewVATCodeRepo(db)
	tid, ctx := newTestTenant()
	var account string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		list := []ledger.Account{{TenantID: tid, Code: "8002020", Name: "1b", Type: ledger.Revenue}}
		require.NoError(t, repo.CreateAll(ctx, list))
		account = list[0].ID
		code := []vat.Code{{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true}}
		require.NoError(t, codes.CreateAll(ctx, code))
		require.NoError(t, codes.SetRevenueAccounts(ctx, map[string]string{code[0].ID: account}))

		u, err := repo.Usage(ctx, []string{account})
		require.NoError(t, err)
		assert.Equal(t, ledger.Usage{Used: true}, u[account])
		return nil
	}))
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Delete(ctx, account) })
	assert.ErrorIs(t, err, ledger.ErrAccountInUse)
}
