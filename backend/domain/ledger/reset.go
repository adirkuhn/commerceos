package ledger

import (
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrResetBlocked: the chart holds more than what posting made from
	// it, so starting over would lose the shop's own work. The detail
	// lists the reasons (ResetBlocker values).
	ErrResetBlocked = errs.NewWithCause("CHART_RESET_BLOCKED", "the chart of accounts cannot be reset")
	// ErrChartConfirmed: the shop already started bookkeeping.
	ErrChartConfirmed = errs.New("CHART_ALREADY_CONFIRMED", "bookkeeping has already started on this chart")
)

// ResetBlocker is one reason a chart cannot be reset.
type ResetBlocker string

const (
	// BlockImported: the chart came in, or was used, by an import.
	BlockImported ResetBlocker = "imported"
	// BlockOwnEntries: entries made by hand or as opening balances.
	BlockOwnEntries ResetBlocker = "own_entries"
	// BlockVATFiled: a VAT return was filed (or corrected) on the books.
	BlockVATFiled ResetBlocker = "vat_filed"
	// BlockYearClosed: a financial year is closed.
	BlockYearClosed ResetBlocker = "year_closed"
	// BlockAccountsInUse: documents, bank rules, suppliers or assets
	// point at the accounts.
	BlockAccountsInUse ResetBlocker = "accounts_in_use"
)

// ResetState is what a reset would undo beyond the entries posting made.
type ResetState struct {
	Imported   bool
	OwnEntries bool
	VATFiled   bool
	YearClosed bool
	// InUse names the tables, other than the journal and the links a
	// chart setup makes itself, that point at the accounts.
	InUse []string
}

// Blockers lists why the chart cannot be reset; none means it can.
func (s ResetState) Blockers() []ResetBlocker {
	var out []ResetBlocker
	for _, b := range []struct {
		on bool
		b  ResetBlocker
	}{
		{s.Imported, BlockImported},
		{s.OwnEntries, BlockOwnEntries},
		{s.VATFiled, BlockVATFiled},
		{s.YearClosed, BlockYearClosed},
		{len(s.InUse) > 0, BlockAccountsInUse},
	} {
		if b.on {
			out = append(out, b.b)
		}
	}
	return out
}

// Check is ErrResetBlocked, with the reasons, unless the chart can be
// reset.
func (s ResetState) Check() error {
	bs := s.Blockers()
	if len(bs) == 0 {
		return nil
	}
	names := make([]string, len(bs))
	for i, b := range bs {
		names[i] = string(b)
	}
	return fmt.Errorf("%w: %s", ErrResetBlocked, strings.Join(names, ", "))
}
