import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../promotions/api', () => ({ getPromotion: vi.fn() }))
vi.mock('../../collections/api', () => ({ getCollection: vi.fn() }))
vi.mock('../../invoices/recurring/api', () => ({ getRecurring: vi.fn() }))
vi.mock('../../fixedassets/api', () => ({ getAsset: vi.fn() }))
vi.mock('../../journal/api', () => ({ getEntry: vi.fn() }))
vi.mock('../../bank/api', () => ({ getTransaction: vi.fn(), getAccount: vi.fn() }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn() }))

import * as promotions from '../../promotions/api'
import * as collections from '../../collections/api'
import * as recurring from '../../invoices/recurring/api'
import * as assets from '../../fixedassets/api'
import * as settings from '../../settings/api'
import * as journal from '../../journal/api'
import * as bank from '../../bank/api'
import { bankAccount, bankTransaction } from '../../bank/__tests__/fixtures'
import { forgetSummaries, loadSummary } from '../summaries'
import { FALLBACK_CURRENCY } from '../../journal/useBooks'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

describe('promotion summary', () => {
  it('names the promotion with its status, kind, dates and number of SKUs', async () => {
    vi.mocked(promotions.getPromotion).mockResolvedValue({
      id: 'pr-1', name: 'Summer sale', type: 'percentage', status: 'active', starts_at: '2026-06-01T00:00:00Z', ends_at: '2026-06-30T00:00:00Z',
      created_at: '', updated_at: '', lines: [{ id: 'l-1' }, { id: 'l-2' }],
    } as never)

    const s = await loadSummary('t', 'promotion', 'pr-1')

    expect(promotions.getPromotion).toHaveBeenCalledWith('t', 'pr-1')
    expect(s).toEqual({
      title: 'Summer sale', status: 'active',
      facts: [
        { label: 'kind', kind: 'term', value: 'percentage' },
        { label: 'starts', kind: 'date', value: '2026-06-01T00:00:00Z' },
        { label: 'ends', kind: 'date', value: '2026-06-30T00:00:00Z' },
        { label: 'skus', kind: 'text', value: '2' },
      ],
    })
  })

  it('leaves out the end of a promotion that runs on and SKUs it has none of', async () => {
    vi.mocked(promotions.getPromotion).mockResolvedValue({
      id: 'pr-1', name: 'Always', type: 'fixed_price', status: 'draft', starts_at: '2026-06-01', ends_at: null, created_at: '', updated_at: '',
    } as never)

    const s = await loadSummary('t', 'promotion', 'pr-1')

    expect(s.facts.map(f => f.label)).toEqual(['kind', 'starts'])
  })
})

describe('collection summary', () => {
  it('names a hand-picked collection with whether stores show it and how many products it holds', async () => {
    vi.mocked(collections.getCollection).mockResolvedValue({
      id: 'c-1', name: 'Snacks', slug: 'snacks', type: 'manual', published: true, rules: [], product_ids: ['p-1', 'p-2', 'p-3'],
    } as never)

    const s = await loadSummary('t', 'collection', 'c-1')

    expect(collections.getCollection).toHaveBeenCalledWith('t', 'c-1')
    expect(s).toEqual({
      title: 'Snacks', status: 'visible',
      facts: [
        { label: 'kind', kind: 'term', value: 'manual' },
        { label: 'slug', kind: 'text', value: 'snacks' },
        { label: 'products', kind: 'text', value: '3' },
      ],
    })
  })

  it('counts the conditions of a smart collection', async () => {
    vi.mocked(collections.getCollection).mockResolvedValue({
      id: 'c-1', name: 'Sale', slug: 'sale', type: 'smart', published: false, rules: [{ field: 'on_sale' }, { field: 'tag', value: 'x' }],
    } as never)

    const s = await loadSummary('t', 'collection', 'c-1')

    expect(s.status).toBe('hidden')
    expect(s.facts).toContainEqual({ label: 'conditions', kind: 'text', value: '2' })
    expect(s.facts.map(f => f.label)).not.toContain('products')
  })
})

describe('recurring invoice summary', () => {
  const rec = {
    id: 'r-1', reference: 'Coffee subscription', customer_name: 'Example Café', every: 2, unit: 'month', start_date: '2026-01-01',
    end_date: '2027-01-01', next_date: '2026-12-01', active: true, ended: false,
  }

  it('names its customer, how often it runs, the next invoice and its end', async () => {
    vi.mocked(recurring.getRecurring).mockResolvedValue(rec as never)

    const s = await loadSummary('t', 'recurring-invoice', 'r-1')

    expect(recurring.getRecurring).toHaveBeenCalledWith('t', 'r-1')
    expect(s).toEqual({
      title: 'Coffee subscription', status: 'active',
      facts: [
        { label: 'customer', kind: 'text', value: 'Example Café' },
        { label: 'every', kind: 'every', count: 2, unit: 'month' },
        { label: 'next', kind: 'date', value: '2026-12-01' },
        { label: 'ends', kind: 'date', value: '2027-01-01' },
      ],
    })
  })

  it('says it is paused, or ended without a next invoice', async () => {
    vi.mocked(recurring.getRecurring).mockResolvedValueOnce({ ...rec, active: false } as never)
      .mockResolvedValueOnce({ ...rec, ended: true } as never)

    expect((await loadSummary('t', 'recurring-invoice', 'r-1')).status).toBe('paused')
    const ended = await loadSummary('t', 'recurring-invoice', 'r-2')
    expect(ended.status).toBe('ended')
    expect(ended.facts.map(f => f.label)).not.toContain('next')
  })
})

describe('fixed asset summary', () => {
  const asset = { id: 'a-1', name: 'Delivery van', purchase_date: '2026-03-15', cost_minor: 1000000, book_value_minor: 775000, disposed_on: null }

  it('names the asset with its purchase date, cost and book value in the shop’s currency', async () => {
    vi.mocked(assets.getAsset).mockResolvedValue(asset as never)
    vi.mocked(settings.getTenantSettings).mockResolvedValue({ default_currency: 'EUR' } as never)

    const s = await loadSummary('t', 'fixed-asset', 'a-1')

    expect(assets.getAsset).toHaveBeenCalledWith('t', 'a-1')
    expect(s).toEqual({
      title: 'Delivery van', status: 'active',
      facts: [
        { label: 'purchased', kind: 'date', value: '2026-03-15' },
        { label: 'cost', kind: 'money', minor: 1000000, currency: 'EUR' },
        { label: 'bookValue', kind: 'money', minor: 775000, currency: 'EUR' },
      ],
    })
  })

  it('says when it was disposed of, and still shows amounts when the currency cannot be read', async () => {
    vi.mocked(assets.getAsset).mockResolvedValue({ ...asset, disposed_on: '2026-11-01' } as never)
    vi.mocked(settings.getTenantSettings).mockRejectedValue(new Error('down'))

    const s = await loadSummary('t', 'fixed-asset', 'a-1')

    expect(s.status).toBe('disposed')
    expect(s.facts).toContainEqual({ label: 'disposedOn', kind: 'date', value: '2026-11-01' })
    expect(s.facts).toContainEqual({ label: 'cost', kind: 'money', minor: 1000000, currency: FALLBACK_CURRENCY })
  })
})

describe('journal entry summary', () => {
  const entry = { id: 'e-1', kind: 'auto', entry_date: '2026-03-31', description: 'Invoice 2026-0001', total_minor: 12100, reversed_by_entry_id: null }

  it('names the entry with its kind, date and total in the shop’s currency', async () => {
    vi.mocked(journal.getEntry).mockResolvedValue(entry as never)
    vi.mocked(settings.getTenantSettings).mockResolvedValue({ default_currency: 'EUR' } as never)

    const s = await loadSummary('t', 'journal-entry', 'e-1')

    expect(journal.getEntry).toHaveBeenCalledWith('t', 'e-1')
    expect(s).toEqual({
      title: 'Invoice 2026-0001', status: undefined,
      facts: [
        { label: 'kind', kind: 'term', value: 'auto' },
        { label: 'date', kind: 'date', value: '2026-03-31' },
        { label: 'total', kind: 'money', minor: 12100, currency: 'EUR' },
      ],
    })
  })

  it('says it is reversed', async () => {
    vi.mocked(journal.getEntry).mockResolvedValue({ ...entry, reversed_by_entry_id: 'e-2' } as never)
    vi.mocked(settings.getTenantSettings).mockResolvedValue({ default_currency: 'EUR' } as never)

    expect((await loadSummary('t', 'journal-entry', 'e-1')).status).toBe('reversed')
  })
})

describe('bank transaction summary', () => {
  it('names the counterparty with how far it is matched, the date, amount, account and description', async () => {
    vi.mocked(bank.getTransaction).mockResolvedValue(bankTransaction({ state: 'partly' }))
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount())

    const s = await loadSummary('t', 'bank-transaction', 'tx-1')

    expect(bank.getTransaction).toHaveBeenCalledWith('t', 'tx-1')
    expect(bank.getAccount).toHaveBeenCalledWith('t', 'acc-1')
    expect(s).toEqual({
      title: 'Example Client B.V.', status: 'partly',
      facts: [
        { label: 'date', kind: 'date', value: '2026-11-03' },
        { label: 'amount', kind: 'money', minor: 2500, currency: 'EUR' },
        { label: 'account', kind: 'text', value: 'Main account' },
        { label: 'subject', kind: 'text', value: 'Invoice 2026-0001' },
      ],
    })
  })

  it('still shows the transaction when its account cannot be read', async () => {
    vi.mocked(bank.getTransaction).mockResolvedValue(bankTransaction())
    vi.mocked(bank.getAccount).mockRejectedValue(new Error('gone'))

    const s = await loadSummary('t', 'bank-transaction', 'tx-1')

    expect(s.status).toBe('unmatched')
    expect(s.facts.map(f => f.label)).toEqual(['date', 'amount', 'subject'])
  })
})
