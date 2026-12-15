import { describe, expect, it } from 'vitest'
import type { TFunction } from 'i18next'
import { KIND_ENTITY, rowsOf, SEARCH_KINDS } from '../results'
import type { GlobalSearchResult } from '../types'

const t = ((key: string) => key) as unknown as TFunction<'layout'>

const empty: GlobalSearchResult = { products: [], suppliers: [], customers: [], sales_orders: [] }

describe('search results: financial kinds', () => {
  it('come after the daily kinds, each with its card', () => {
    expect(SEARCH_KINDS.slice(4)).toEqual(['incoming_documents', 'bank_transactions', 'journal_entries'])
    expect(KIND_ENTITY.incoming_documents).toBe('incoming')
    expect(KIND_ENTITY.bank_transactions).toBe('bank-transaction')
    expect(KIND_ENTITY.journal_entries).toBe('journal-entry')
  })

  it('are empty when the response has none (Financial off, older responses)', () => {
    for (const kind of ['incoming_documents', 'bank_transactions', 'journal_entries'] as const) {
      expect(rowsOf(kind, empty, t)).toEqual([])
    }
  })

  it('open the document, the transaction on its account, and the entry', () => {
    const result: GlobalSearchResult = {
      ...empty,
      incoming_documents: [{ id: 'in-1', kind: 'purchase_invoice', status: 'booked', reference: 'INV-77', supplier_name: 'Beispiel GmbH', document_date: '2026-03-01' }],
      bank_transactions: [{ id: 'tx-1', account_id: 'acc-1', booking_date: '2026-03-02', amount_minor: -12100, counterparty_name: 'Beispiel GmbH', description: 'INV-77' }],
      journal_entries: [{ id: 'je-1', date: '2026-03-03', description: '', kind: 'manual' }],
    }
    const [doc] = rowsOf('incoming_documents', result, t)
    expect(doc.label).toBe('INV-77')
    expect(doc.sublabel).toContain('Beispiel GmbH')
    expect(doc.to).toBe('/incoming/in-1')
    const [tx] = rowsOf('bank_transactions', result, t)
    expect(tx.label).toBe('Beispiel GmbH')
    expect(tx.to).toBe('/bank/acc-1?tx=tx-1')
    const [entry] = rowsOf('journal_entries', result, t)
    expect(entry.label).toBe('ui.searchEntryFallback')
    expect(entry.to).toBe('/bookkeeping/entries/je-1')
  })
})
