package ledger

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrAccountNotFound     = errs.New("LEDGER_ACCOUNT_NOT_FOUND", "the ledger account was not found")
	ErrAccountCodeRequired = errs.New("LEDGER_ACCOUNT_CODE_REQUIRED", "a ledger account needs a number")
	ErrAccountNameRequired = errs.New("LEDGER_ACCOUNT_NAME_REQUIRED", "a ledger account needs a name")
	ErrAccountTypeInvalid  = errs.New("LEDGER_ACCOUNT_TYPE_INVALID", "unknown ledger account type")
	ErrAccountCodeTaken    = errs.New("LEDGER_ACCOUNT_CODE_TAKEN", "another ledger account already has this number")
	// ErrAccountTypeBooked: moving a booked account to another type would
	// move its past amounts in reports already made, filed ones too.
	ErrAccountTypeBooked = errs.New("LEDGER_ACCOUNT_TYPE_BOOKED", "the account has entries, so its type stays; add a new account and archive this one")
	ErrAccountHasRole    = errs.New("LEDGER_ACCOUNT_HAS_ROLE", "the books rely on this account; move its use to another account first")
	ErrAccountInUse      = errs.New("LEDGER_ACCOUNT_IN_USE", "the account is used, so it can only be archived")
	// ErrRoleAccountArchived: an archived account takes no new bookings.
	ErrRoleAccountArchived = errs.New("LEDGER_ROLE_ACCOUNT_ARCHIVED", "the account picked is archived")
)

// Draft is what a new account is made of.
type Draft struct {
	Code string
	Name string
	Type Type
}

// Change is an edit of an account; nil fields stay as they are.
type Change struct {
	Code *string
	Name *string
	Type *Type
}

// Usage says what refers to an account.
type Usage struct {
	// Booked: the account has journal lines.
	Booked bool
	// Used: anything refers to it -- journal lines, document lines,
	// payments, bank rules, suppliers, assets, recognition memory.
	Used bool
}

// NewAccount is an account of the shop's own, added to the chart at
// position.
func NewAccount(tenantID string, d Draft, position int) (Account, error) {
	if !d.Type.Valid() {
		return Account{}, ErrAccountTypeInvalid
	}
	a := Account{TenantID: tenantID, Position: position}
	return a.Apply(Change{Code: &d.Code, Name: &d.Name, Type: &d.Type}, false)
}

// Apply edits the account. Its number and name can always change; its
// type only while it has no entries (booked).
func (a Account) Apply(c Change, booked bool) (Account, error) {
	if c.Code != nil {
		code := strings.TrimSpace(*c.Code)
		if code == "" {
			return Account{}, ErrAccountCodeRequired
		}
		a.Code = code
	}
	if c.Name != nil {
		name := strings.TrimSpace(*c.Name)
		if name == "" {
			return Account{}, ErrAccountNameRequired
		}
		a.Name = name
	}
	if c.Type != nil && *c.Type != a.Type {
		if !c.Type.Valid() {
			return Account{}, ErrAccountTypeInvalid
		}
		if booked {
			return Account{}, ErrAccountTypeBooked
		}
		if a.Role != "" && c.Type.ProfitAndLoss() != a.Role.ProfitAndLoss() {
			return Account{}, ErrRoleAccountType
		}
		a.Type = *c.Type
	}
	return a, nil
}

// CheckArchive says whether the account can be archived: not while the
// books rely on it.
func (a Account) CheckArchive() error {
	if a.Role != "" {
		return ErrAccountHasRole
	}
	return nil
}

// CheckDelete says whether the account can be deleted: only when nothing
// refers to it and the books do not rely on it; a used account is
// archived instead.
func (a Account) CheckDelete(u Usage) error {
	if a.Role != "" {
		return ErrAccountHasRole
	}
	if u.Used || u.Booked {
		return ErrAccountInUse
	}
	return nil
}

// NextPosition is the position after the chart's last account.
func NextPosition(chart []Account) int {
	next := 0
	for _, a := range chart {
		if a.Position >= next {
			next = a.Position + 1
		}
	}
	return next
}
