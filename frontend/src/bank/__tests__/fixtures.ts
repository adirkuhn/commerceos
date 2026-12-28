import type { BankAccount, BankTransaction } from '../types'

export function bankAccount(over: Partial<BankAccount> = {}): BankAccount {
  return {
    id: 'acc-1', name: 'Main account', kind: 'bank', provider: '', iban: 'NL91ABNA0417164300', currency: 'EUR', active: true,
    opening_balance_minor: 0, opening_date: null, ledger_account_id: null, balance_minor: 125000, statement_balance_minor: null, missing_opening_minor: 0, unbooked_minor: 0, transactions: 2,
    last_import_at: null, created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-01T10:00:00Z',
    ...over,
  }
}

export function bankTransaction(over: Partial<BankTransaction> = {}): BankTransaction {
  return {
    id: 'tx-1', account_id: 'acc-1', booking_date: '2026-11-03', value_date: null, amount_minor: 2500, currency: 'EUR',
    counterparty_name: 'Example Client B.V.', counterparty_iban: 'NL02RABO0123456789', description: 'Invoice 2026-0001',
    bank_reference: '', source: 'file', import_id: 'imp-1', payout_of: null, linked_minor: 0, state: 'unmatched', created_at: '2026-11-03T10:00:00Z',
    ...over,
  }
}
