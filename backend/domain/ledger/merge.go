package ledger

import "github.com/adirkuhn/commerceos/domain/errs"

// Merging an account listed as one account twice (SuspectedDuplicates)
// into the other: only while nothing booked or issued names it. The
// journal is append-only, so lines can't move; what moves is what only
// sets up future bookings (rules, defaults, mappings, VAT codes, bank
// account links, draft documents and templates). Then the account is
// deleted. One with entries or on issued documents is archived instead.
var (
	ErrMergeSameAccount  = errs.New("LEDGER_MERGE_SAME_ACCOUNT", "an account can't be merged into itself")
	ErrMergeNotDuplicate = errs.New("LEDGER_MERGE_NOT_DUPLICATE", "only two accounts listed as one account twice can be merged")
	ErrMergeIntoArchived = errs.New("LEDGER_MERGE_INTO_ARCHIVED", "the account to keep is archived; restore it first")
	ErrMergeAccountUsed  = errs.New("LEDGER_MERGE_ACCOUNT_USED",
		"the account has bookings, payments or issued documents, so it can't be merged; archive it instead")
	ErrMergeBothBankAccounts = errs.New("LEDGER_MERGE_BOTH_BANK_ACCOUNTS",
		"both accounts are a bank account's ledger account; each bank account needs its own")
)

// RefBankAccounts is the bank accounts (financial accounts) booked on an
// account: one account each, so a merge can't give the kept account a
// second.
const RefBankAccounts = "bank_accounts"

// MergeUse is what one kind of reference (Ref, e.g. bank_rules) to the
// account merged away does: Moves rows re-point to the kept account,
// Blocks rows (bookings, payments, issued documents) refuse the merge.
type MergeUse struct {
	Ref    string
	Moves  int
	Blocks int
}

// MergePlan is what merging one account into another would do.
type MergePlan struct {
	From, Into Account
	// Uses: each kind of reference to From; kinds without rows left out.
	Uses []MergeUse
	// IntoBankLinked: a bank account is booked on Into already.
	IntoBankLinked bool
}

// Moved is how many references re-point.
func (p MergePlan) Moved() int {
	n := 0
	for _, u := range p.Uses {
		n += u.Moves
	}
	return n
}

// Check says whether the plan can be carried out: nothing booked or
// issued names From, and the bank accounts stay one per account.
func (p MergePlan) Check() error {
	for _, u := range p.Uses {
		if u.Blocks > 0 {
			return ErrMergeAccountUsed
		}
	}
	for _, u := range p.Uses {
		if u.Ref == RefBankAccounts && u.Moves > 0 && p.IntoBankLinked {
			return ErrMergeBothBankAccounts
		}
	}
	return nil
}

// CheckMerge says whether from may be merged into into, as accounts of
// chart: two accounts listed as one twice (so of one type), into not
// archived, and from not an account the books rely on.
func CheckMerge(from, into Account, chart []Account) error {
	if from.ID == into.ID {
		return ErrMergeSameAccount
	}
	listed := false
	for _, p := range SuspectedDuplicates(chart) {
		if (p.A.ID == from.ID && p.B.ID == into.ID) || (p.A.ID == into.ID && p.B.ID == from.ID) {
			listed = true
			break
		}
	}
	if !listed {
		return ErrMergeNotDuplicate
	}
	if from.Role != "" {
		return ErrAccountHasRole
	}
	if into.Archived() {
		return ErrMergeIntoArchived
	}
	return nil
}
