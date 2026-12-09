package suppliers

import (
	"github.com/adirkuhn/commerceos/domain/errs"
)

// MaxPaymentTermDays bounds a supplier's payment term.
const MaxPaymentTermDays = 365

// CheckPaymentTerm checks a payment term; nil is none.
func CheckPaymentTerm(days *int) error {
	if days != nil && (*days < 0 || *days > MaxPaymentTermDays) {
		return ErrInvalidPaymentTerm
	}
	return nil
}

var (
	ErrSupplierNotFound   = errs.New("SUPPLIER_NOT_FOUND", "supplier not found")
	ErrInvalidPaymentTerm = errs.New("SUPPLIER_INVALID_PAYMENT_TERM", "a payment term is 0 to 365 days")
	ErrCategoryNotCost    = errs.New("SUPPLIER_CATEGORY_NOT_COST", "a supplier's default category is one of the shop's cost, expense or asset accounts")
)
