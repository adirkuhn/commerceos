import type { LedgerAccount } from '../../bookkeeping/types'
import type { JournalEntry } from '../types'

export const ledger: LedgerAccount[] = [
  { id: 'bank', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank', archived: false },
  { id: 'vat', code: '1600', name: 'VAT to pay', type: 'current_liabilities', taxonomy: '', role: 'vat_payable', archived: false },
  { id: 'sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  { id: 'rent', code: '4000', name: 'Rent', type: 'expenses', taxonomy: '', role: '', archived: false },
]

export function entry(over: Partial<JournalEntry> = {}): JournalEntry {
  return {
    id: 'e1', kind: 'manual', entry_date: '2026-03-31', document_date: null, corrects_vat_period: null, description: 'Cash sale', source: null,
    reverses_entry_id: null, reversed_by_entry_id: null, total_minor: 12100, created_at: '2026-04-01T09:00:00Z',
    lines: [
      { id: 'l1', position: 0, ledger_account_id: 'bank', debit_minor: 12100, credit_minor: 0, description: 'till' },
      { id: 'l2', position: 1, ledger_account_id: 'sales', debit_minor: 0, credit_minor: 10000, description: '' },
      { id: 'l3', position: 2, ledger_account_id: 'vat', debit_minor: 0, credit_minor: 2100, description: '' },
    ],
    ...over,
  }
}
