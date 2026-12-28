package ledger

import "strings"

// liquidTaxonomy is the standard chart's (RGS) heading of liquid funds:
// bank, cash and money on its way.
const liquidTaxonomy = "blim"

// PostedByTheBooks says the books post a on their own -- from documents
// (debtors, creditors, VAT), from bank transactions (bank, cash) or while
// something waits to be sorted out (suspense) -- so nothing is booked on
// it by hand in their place.
func PostedByTheBooks(a Account) bool {
	switch a.Role {
	case RoleDebtors, RoleCreditors, RoleVATPayable, RoleInputVAT, RoleSuspense, RoleBank, RoleCash:
		return true
	}
	return false
}

// Liquid says a holds money: a bank or cash account, or money on its way.
func Liquid(a Account) bool {
	return a.Type == LiquidAssets || strings.HasPrefix(strings.ToLower(a.Taxonomy), liquidTaxonomy)
}

// TakesPaymentElsewhere says a payment that will not pass the bank -- paid
// privately, from a loan or lease, or written off -- can be booked on a:
// not money (its bank transaction books that), not an account the books
// post themselves, not archived.
func TakesPaymentElsewhere(a Account) bool {
	return !Liquid(a) && !PostedByTheBooks(a) && !a.Archived()
}
