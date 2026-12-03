import { describe, expect, it } from 'vitest'
import { applyHints, descriptionKey, dueFromTerm, markOf, mergeReading } from '../reading'
import type { IncomingReading } from '../types'

const reading = (over: Partial<IncomingReading> = {}): IncomingReading => ({
  status: 'done', source: 'text', error_code: '', marks: { reference: 'read', due_date: 'unsure' }, touched: [], supplier: {}, ...over,
})

describe('markOf', () => {
  it('shows a mark while the field still holds what was filled in', () => {
    expect(markOf(reading(), 'reference', true)).toBe('read')
    expect(markOf(reading(), 'reference', false)).toBeNull()
    expect(markOf(reading({ touched: ['reference'] }), 'reference', true)).toBeNull()
    expect(markOf(reading(), 'currency', true)).toBeNull()
    expect(markOf(null, 'reference', true)).toBeNull()
  })
})

describe('mergeReading', () => {
  it('takes what the reading filled in, but keeps what the user typed meanwhile', () => {
    const before = { kind: 'purchase_invoice', supplier_id: null as string | null, reference: '', document_date: '', due_date: '', currency: 'EUR', prices_include_tax: false, notes: '', lines: [] as unknown[] }
    const form = { ...before, reference: 'MINE', notes: 'typed' }
    const after = { ...before, reference: 'F-17', document_date: '2026-05-12', supplier_id: 'sup-1', lines: [{ description: 'Paper' }] }

    const got = mergeReading(form, before, after)

    expect(got.reference).toBe('MINE')
    expect(got.document_date).toBe('2026-05-12')
    expect(got.supplier_id).toBe('sup-1')
    expect(got.lines).toEqual([{ description: 'Paper' }])
    expect(got.notes).toBe('typed')
  })
})

describe('descriptionKey', () => {
  it('matches the backend: lower case words without numbers', () => {
    expect(descriptionKey('Diesel 42,1 L 12-03')).toBe('diesel')
    expect(descriptionKey('Pão de queijo 1kg')).toBe('pão de queijo kg')
  })
})

describe('applyHints', () => {
  it('fills only empty categories and VAT codes', () => {
    const lines = [
      { description: 'Diesel 40 L', vat_code_id: null, ledger_account_id: null },
      { description: 'Car wash', vat_code_id: 'v9', ledger_account_id: 'mine' },
      { description: 'Coffee', vat_code_id: null, ledger_account_id: null },
    ]
    const got = applyHints(lines, {
      usual: { description_key: '', ledger_account_id: 'acc-usual' },
      lines: [{ description_key: 'diesel', ledger_account_id: 'acc-fuel', vat_code_id: 'v21' }],
    })
    expect(got.changed).toBe(true)
    expect(got.lines[0]).toMatchObject({ ledger_account_id: 'acc-fuel', vat_code_id: 'v21' })
    expect(got.lines[1]).toMatchObject({ ledger_account_id: 'mine', vat_code_id: 'v9' })
    expect(got.lines[2]).toMatchObject({ ledger_account_id: 'acc-usual', vat_code_id: null })
  })

  it('falls back to the default category and reports no change when nothing applies', () => {
    expect(applyHints([{ description: 'x', vat_code_id: null, ledger_account_id: null }], { lines: [], default_ledger_account_id: 'd' }).lines[0].ledger_account_id).toBe('d')
    expect(applyHints([{ description: 'x', vat_code_id: null, ledger_account_id: null }], { lines: [] }).changed).toBe(false)
  })
})

describe('dueFromTerm', () => {
  it('adds the payment term to the date', () => {
    expect(dueFromTerm('2026-05-12', 30)).toBe('2026-06-11')
    expect(dueFromTerm('', 30)).toBe('')
    expect(dueFromTerm('2026-05-12', null)).toBe('')
  })
})
