package banking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithPayouts lets a payment provider account read its provider's payout
// report: each payout with the payments, refunds, chargebacks and fees it
// settles.
func (s *Service) WithPayouts(r banking.PayoutRepository) *Service {
	s.payouts = r
	s.payoutFinder = banking.PayoutFinder{Repo: r}
	return s
}

// PayoutImport is what reading a payout report did.
type PayoutImport struct {
	Import banking.Import
	// Payouts are the report's payouts as stored, with their totals:
	// those added and those the account already had.
	Payouts []banking.PayoutSummary
	// Added counts the payouts added, Known those already there.
	Added, Known int
	// Booking is what booking the payouts did; nil when the service does
	// not book them.
	Booking *PayoutBooking
	// Skipped are the report's payouts in another currency than the
	// account's: not read.
	Skipped []banking.SkippedPayout
}

// payoutsPerPage bounds a page of an account's payouts.
const payoutsPerPage = 100

// ImportPayouts reads a payment provider's payout report into the
// provider account accountID: Stripe's itemized payout reconciliation
// report, or any CSV with the account's payout mapping. A payout the
// account already has (by the provider's payout id) is left as it is, so
// reading a report again adds nothing.
func (s *Service) ImportPayouts(ctx context.Context, accountID string, file Upload) (*PayoutImport, error) {
	if s.payouts == nil {
		return nil, errors.New("importPayouts: payouts not configured")
	}
	if err := checkFile(file.Data); err != nil {
		return nil, err
	}
	var out *PayoutImport
	err := s.run(ctx, "importProviderPayouts", func(ctx context.Context) error {
		a, err := s.repo.GetAccount(ctx, accountID)
		if err != nil {
			return err
		}
		if a.Kind != banking.KindPaymentProvider {
			return banking.ErrPayoutsNotProvider
		}
		read, format, err := s.readPayouts(ctx, file.Data, accountID)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		payouts, skipped, err := banking.PayoutsFromFile(a.Account, read, now)
		if err != nil {
			return err
		}
		known, err := s.payoutFinder.FindExisting(ctx, payouts)
		if err != nil {
			return err
		}
		ids, freshAt := splitKnown(payouts, known)
		var by *string
		if u := tenant.UserIDFromContext(ctx); u != "" {
			by = &u
		}
		imp := &banking.Import{TenantID: a.TenantID, AccountID: a.ID, Format: format, FileName: clipName(file.Name), CreatedBy: by, CreatedAt: now}
		fresh := make([]banking.ProviderPayout, len(freshAt))
		for j, i := range freshAt {
			fresh[j] = payouts[i]
		}
		var storedIDs []string
		for _, m := range known {
			storedIDs = append(storedIDs, m.ID)
		}
		stored, err := s.payouts.PayoutsByIDs(ctx, storedIDs)
		if err != nil {
			return err
		}
		// What to book: the fresh payouts and the stored ones of the
		// report, each as it is now.
		var work []*banking.ProviderPayout
		for i := range fresh {
			work = append(work, &fresh[i])
		}
		for i := range stored {
			work = append(work, &stored[i])
		}
		var plans []payoutPlan
		var rows []banking.Transaction
		var booking *PayoutBooking
		if s.payoutBooking != nil {
			if plans, rows, booking, err = s.planPayouts(ctx, a.Account, work, now); err != nil {
				return err
			}
		}
		added, err := s.store(ctx, imp, rows)
		if err != nil {
			return err
		}
		if booking != nil {
			if err := s.linkPlans(ctx, a.Account, plans, booking); err != nil {
				return err
			}
		}
		for i := range fresh {
			fresh[i].ImportID = &imp.ID
		}
		if err := s.payouts.AddPayouts(ctx, fresh); err != nil {
			return err
		}
		for j, i := range freshAt {
			ids[i] = fresh[j].ID
		}
		for _, p := range fresh {
			t := p.Totals()
			if err := eventrecord.Record(ctx, s.outbox, events.BankProviderPayoutImported, p.ID, eventrecord.Data{
				"account_id": a.ID, "import_id": imp.ID, "paid_on": p.PaidOn.Format(time.DateOnly), "lines": t.Lines,
				"charges_minor_units": t.ChargesMinor, "refunds_minor_units": t.RefundsMinor, "disputes_minor_units": t.DisputesMinor,
				"fees_minor_units": t.FeesMinor, "net_minor_units": t.NetMinor,
			}); err != nil {
				return err
			}
		}
		if booking != nil {
			if err := s.finishPlans(ctx, a.Account, plans, added, booking); err != nil {
				return err
			}
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankStatementImported, imp.ID, eventrecord.Data{
			"account_id": a.ID, "format": format, "added": imp.Added, "skipped": imp.Skipped, "adopted": imp.Adopted,
			"payouts_added": len(fresh), "payouts_known": len(known),
		}); err != nil {
			return err
		}
		out = &PayoutImport{Import: *imp, Added: len(fresh), Known: len(known), Booking: booking, Skipped: skipped}
		byID := map[string]banking.ProviderPayout{}
		for _, p := range work {
			byID[p.ID] = *p
		}
		for i := range payouts {
			p := byID[ids[i]]
			sum := banking.PayoutSummary{ProviderPayout: p, Totals: p.Totals()}
			sum.Lines = nil
			out.Payouts = append(out.Payouts, sum)
		}
		return nil
	})
	return out, err
}

// splitKnown returns the stored id of each known payout by its index,
// and the indexes of those not stored yet, in order.
func splitKnown(ps []banking.ProviderPayout, known []dedupe.Match) (map[int]string, []int) {
	ids := make(map[int]string, len(ps))
	for _, m := range known {
		ids[m.Index] = m.ID
	}
	var fresh []int
	for i := range ps {
		if _, ok := ids[i]; !ok {
			fresh = append(fresh, i)
		}
	}
	return ids, fresh
}

// readPayouts reads a payout report: Stripe's, else a CSV with the
// account's payout mapping.
func (s *Service) readPayouts(ctx context.Context, data []byte, accountID string) ([]bankfile.Payout, string, error) {
	ps, format, err := bankfile.ParsePayouts(data)
	var row *bankfile.RowError
	switch {
	case err == nil:
		return ps, string(format), nil
	case errors.As(err, &row):
		return nil, "", fmt.Errorf("%w: %s", banking.ErrRowUnreadable, row.Error())
	case !errors.Is(err, bankfile.ErrUnknownFormat):
		return nil, "", banking.ErrPayoutsUnreadable
	}
	m, err := s.repo.Mapping(ctx, accountID)
	if err != nil {
		return nil, "", err
	}
	if m == nil || m.Payout == nil {
		return nil, "", banking.ErrPayoutsNeedMapping
	}
	ps, err = bankfile.ParseMappedPayouts(data, *m)
	switch {
	case errors.As(err, &row):
		return nil, "", fmt.Errorf("%w: %s", banking.ErrRowUnreadable, row.Error())
	case err != nil:
		return nil, "", banking.ErrPayoutsUnreadable
	}
	return ps, banking.FormatPayoutsCSV, nil
}

// ListProviderPayouts is a page (from 1) of a provider account's payouts, latest
// first, with their totals, and how many there are.
func (s *Service) ListProviderPayouts(ctx context.Context, accountID string, page, perPage int) ([]banking.PayoutSummary, int, error) {
	if s.payouts == nil {
		return nil, 0, errors.New("listPayouts: payouts not configured")
	}
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > payoutsPerPage {
		perPage = payoutsPerPage
	}
	var out []banking.PayoutSummary
	var total int
	err := s.run(ctx, "listProviderPayouts", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		var err error
		out, total, err = s.payouts.ListPayouts(ctx, accountID, page, perPage)
		return err
	})
	return out, total, err
}

// GetProviderPayout is a provider payout with the movements it settles.
func (s *Service) GetProviderPayout(ctx context.Context, id string) (*banking.ProviderPayout, error) {
	if s.payouts == nil {
		return nil, errors.New("getProviderPayout: payouts not configured")
	}
	var out *banking.ProviderPayout
	err := s.run(ctx, "getProviderPayout", func(ctx context.Context) error {
		var err error
		out, err = s.payouts.GetPayout(ctx, id)
		return err
	})
	return out, err
}

// payoutsOfImport are the payouts an import brought, to report them gone
// once it is undone.
func (s *Service) payoutsOfImport(ctx context.Context, importID string) ([]string, error) {
	if s.payouts == nil {
		return nil, nil
	}
	return s.payouts.ImportPayouts(ctx, importID)
}
