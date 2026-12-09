package bookkeeping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RevenueCodes are the VAT codes with their revenue accounts
// (repositories.VATCodeRepo).
type RevenueCodes interface {
	List(ctx context.Context) ([]vat.Code, error)
	// SetRevenueAccounts gives codes their account (account id by code
	// id; "" takes it away).
	SetRevenueAccounts(ctx context.Context, accounts map[string]string) error
}

// ChartLister lists the shop's ledger accounts (ledger.Repository).
type ChartLister interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// RevenueLinker gives the sales codes without a revenue account the
// chart's turnover account of their VAT return box
// (ledger.PlanRevenueAccounts). It runs inside the caller's tenant
// transaction, whenever a chart or codes come in; a code that has an
// account keeps it.
type RevenueLinker struct {
	chart ChartLister
	codes RevenueCodes
}

func NewRevenueLinker(chart ChartLister, codes RevenueCodes) *RevenueLinker {
	return &RevenueLinker{chart: chart, codes: codes}
}

// Link links what it can; a nil linker links nothing.
func (l *RevenueLinker) Link(ctx context.Context) error {
	if l == nil {
		return nil
	}
	chart, err := l.chart.List(ctx)
	if err != nil {
		return fmt.Errorf("linkRevenueAccounts: %w", err)
	}
	if len(chart) == 0 {
		return nil
	}
	codes, err := l.codes.List(ctx)
	if err != nil {
		return fmt.Errorf("linkRevenueAccounts: %w", err)
	}
	if err := l.codes.SetRevenueAccounts(ctx, ledger.PlanRevenueAccounts(chart, codes)); err != nil {
		return fmt.Errorf("linkRevenueAccounts: %w", err)
	}
	return nil
}

// SalesRecheck has the issued invoices with lines at a VAT code posted
// again (repositories.PostingRepo).
type SalesRecheck interface {
	ForgetSalesInvoicesAt(ctx context.Context, vatCodeID string) error
}

// SetRevenueAccountUseCase picks a sales code's revenue account, or takes
// it away (nil) so its lines book on the sales account. The invoices with
// lines at the code are posted again in the background: their entries
// are reversed and posted on the new account, never changed.
type SetRevenueAccountUseCase struct {
	db      *gorm.DB
	codes   RevenueCodes
	chart   ChartLister
	setups  ledger.SetupRepository
	recheck SalesRecheck
	outbox  eventrecord.Enqueuer
}

func NewSetRevenueAccountUseCase(db *gorm.DB, codes RevenueCodes, chart ChartLister, setups ledger.SetupRepository,
	recheck SalesRecheck, outbox eventrecord.Enqueuer) *SetRevenueAccountUseCase {
	return &SetRevenueAccountUseCase{db: db, codes: codes, chart: chart, setups: setups, recheck: recheck, outbox: outbox}
}

func (uc *SetRevenueAccountUseCase) Execute(ctx context.Context, codeID string, accountID *string) (vat.Code, error) {
	var out vat.Code
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		codes, err := uc.codes.List(ctx)
		if err != nil {
			return err
		}
		code, ok := findCode(codes, codeID)
		if !ok {
			return vat.ErrCodeNotFound
		}
		chart, err := uc.chart.List(ctx)
		if err != nil {
			return err
		}
		if err := vat.CheckRevenueAccount(code, accountID, revenueIDs(chart)); err != nil {
			return err
		}
		if sameAccount(code.RevenueAccountID, accountID) {
			out = code
			return nil
		}
		value := ""
		if accountID != nil {
			value = *accountID
		}
		if err := uc.codes.SetRevenueAccounts(ctx, map[string]string{code.ID: value}); err != nil {
			return err
		}
		code.RevenueAccountID = accountID
		out = code
		if err := uc.recheck.ForgetSalesInvoicesAt(ctx, code.ID); err != nil {
			return err
		}
		setup, err := uc.setups.Get(ctx)
		if err != nil || setup == nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.PostingCatchUpRequested, tenant.IDFromContext(ctx), eventrecord.Data{"full": false})
	})
	if err != nil {
		return vat.Code{}, fmt.Errorf("setRevenueAccount: %w", err)
	}
	return out, nil
}

func findCode(codes []vat.Code, id string) (vat.Code, bool) {
	for _, c := range codes {
		if c.ID == id {
			return c, true
		}
	}
	return vat.Code{}, false
}

func revenueIDs(chart []ledger.Account) map[string]bool {
	out := map[string]bool{}
	for _, a := range chart {
		if a.Type == ledger.Revenue {
			out[a.ID] = true
		}
	}
	return out
}

func sameAccount(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
