import type { LedgerAccount, LedgerRole } from '../../bookkeeping/types'

// The roles the books post themselves: debtors and creditors from the
// documents, VAT from their lines, suspense, bank and cash from the bank.
// Mirrors ledger.PostedByTheBooks (backend/domain/ledger/paid_elsewhere.go).
const postedByTheBooks: readonly LedgerRole[] = ['debtors', 'creditors', 'vat_payable', 'input_vat', 'suspense', 'bank', 'cash']

// Whether a payment that comes in no bank account can be booked on a: a
// private, loan, cost or other account, not money (bank, cash, a payment
// provider) nor one the books post themselves, and not archived. The
// server checks it again (SUSPENSE_ACCOUNT_NOT_FOR_PAYMENT).
export function takesPaymentElsewhere(a: LedgerAccount): boolean {
  const liquid = a.type === 'liquid_assets' || a.taxonomy.toLowerCase().startsWith('blim')
  return !liquid && !postedByTheBooks.includes(a.role) && !a.archived
}
