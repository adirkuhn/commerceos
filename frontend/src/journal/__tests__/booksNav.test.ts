import { describe, expect, it } from 'vitest'
import { BOOKS_GROUPS, booksPath, groupOf, pageOf, booksLink } from '../booksNav'

describe('bookkeeping navigation', () => {
  it('puts VAT first, then reports, then the accountant views', () => {
    expect(BOOKS_GROUPS.map(g => g.id)).toEqual(['vat', 'reports', 'owners', 'advanced'])
    expect(BOOKS_GROUPS[0].pages).toEqual(['vatReturns', 'oss'])
    expect(BOOKS_GROUPS[2].pages).toEqual(['partners', 'incomeTax'])
    expect(BOOKS_GROUPS[3].pages).toEqual(['journal', 'trialBalance', 'opening', 'periods'])
  })

  it('opens the VAT returns at /bookkeeping', () => {
    expect(booksPath('vatReturns')).toBe('/bookkeeping')
    expect(pageOf('')).toBe('vatReturns')
  })

  it('moves the journal to its own path', () => {
    expect(booksPath('journal')).toBe('/bookkeeping/journal')
    expect(pageOf('journal')).toBe('journal')
  })

  it('keeps the old deep links on their page', () => {
    expect(pageOf('vat')).toBe('vatReturns')
    expect(pageOf('vat/p1')).toBe('vatReturns')
    expect(pageOf('vat/oss')).toBe('oss')
    expect(pageOf('reports')).toBe('balance')
    expect(pageOf('reports/creditors')).toBe('creditors')
    expect(pageOf('reports/nonsense')).toBe('balance')
    expect(pageOf('entries/e1')).toBe('journal')
    expect(pageOf('accounts/a1')).toBe('trialBalance')
    expect(pageOf('trial-balance')).toBe('trialBalance')
    expect(pageOf('opening-balance')).toBe('opening')
    expect(pageOf('periods')).toBe('periods')
    expect(pageOf('partners')).toBe('partners')
    expect(pageOf('partners/p1')).toBe('partners')
    expect(pageOf('partners/p1/edit')).toBe('partners')
    expect(pageOf('profit-split/y1')).toBe('partners')
    expect(pageOf('income-tax')).toBe('incomeTax')
    expect(pageOf('unknown')).toBe('vatReturns')
  })

  it('maps every page back to itself through its path', () => {
    for (const g of BOOKS_GROUPS) {
      for (const p of g.pages) {
        expect(pageOf(booksPath(p).replace(/^\/bookkeeping\/?/, ''))).toBe(p)
        expect(groupOf(p)).toBe(g.id)
      }
    }
  })

  it('keeps the picked period from report to report, and only there', () => {
    const q = '?period=202607..202609&granularity=quarter&order=code&x=1'
    expect(booksLink('profit', 'balance', q)).toBe('/bookkeeping/reports/profit?period=202607..202609&granularity=quarter&order=code')
    expect(booksLink('stock', 'debtors', '')).toBe('/bookkeeping/reports/stock')
    expect(booksLink('journal', 'balance', q)).toBe('/bookkeeping/journal')
    expect(booksLink('balance', 'journal', q)).toBe('/bookkeeping/reports')
  })
})
