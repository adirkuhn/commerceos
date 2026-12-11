package journal

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

type partyNames struct{ customers, suppliers map[string]string }

func (p partyNames) of(l journal.Line) string {
	switch {
	case l.CustomerID != nil:
		return p.customers[*l.CustomerID]
	case l.SupplierID != nil:
		return p.suppliers[*l.SupplierID]
	}
	return ""
}

// partiesOf reads the names of the lines' customers and suppliers, one
// query for each kind.
func (s *Service) partiesOf(ctx context.Context, lines []journal.Line) (partyNames, error) {
	var out partyNames
	customers, suppliers := map[string]bool{}, map[string]bool{}
	for _, l := range lines {
		if l.CustomerID != nil {
			customers[*l.CustomerID] = true
		}
		if l.SupplierID != nil {
			suppliers[*l.SupplierID] = true
		}
	}
	if s.names == nil || len(customers)+len(suppliers) == 0 {
		return out, nil
	}
	var err error
	if out.customers, err = s.names.CustomerNames(ctx, keys(customers)); err != nil {
		return out, fmt.Errorf("customer names: %w", err)
	}
	if out.suppliers, err = s.names.SupplierNames(ctx, keys(suppliers)); err != nil {
		return out, fmt.Errorf("supplier names: %w", err)
	}
	return out, nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// nameParties fills in the name of each line's customer or supplier.
func (s *Service) nameParties(ctx context.Context, e *journal.Entry) error {
	if e == nil {
		return nil
	}
	names, err := s.partiesOf(ctx, e.Lines)
	if err != nil {
		return err
	}
	for i := range e.Lines {
		e.Lines[i].PartyName = names.of(e.Lines[i])
	}
	return nil
}

// checkParties: a customer on the debtors account only, a supplier on the
// creditors account only, and both the shop's own.
func (s *Service) checkParties(ctx context.Context, lines []journal.Line) error {
	chart, err := s.poster.accounts.List(ctx)
	if err != nil {
		return fmt.Errorf("accounts: %w", err)
	}
	roles := make(map[string]ledger.Role, len(chart))
	for _, a := range chart {
		roles[a.ID] = a.Role
	}
	names, err := s.partiesOf(ctx, lines)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if l.CustomerID != nil && roles[l.AccountID] != ledger.RoleDebtors ||
			l.SupplierID != nil && roles[l.AccountID] != ledger.RoleCreditors {
			return journal.ErrPartyAccount
		}
		if l.CustomerID != nil {
			if _, ok := names.customers[*l.CustomerID]; !ok {
				return journal.ErrUnknownParty
			}
		}
		if l.SupplierID != nil {
			if _, ok := names.suppliers[*l.SupplierID]; !ok {
				return journal.ErrUnknownParty
			}
		}
	}
	return nil
}
