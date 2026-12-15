import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../promotions/api', () => ({ getPromotion: vi.fn() }))
vi.mock('../../collections/api', () => ({ getCollection: vi.fn() }))
vi.mock('../../invoices/recurring/api', () => ({ getRecurring: vi.fn() }))

import * as promotions from '../../promotions/api'
import * as collections from '../../collections/api'
import * as recurring from '../../invoices/recurring/api'
import { forgetSummaries, loadSummary } from '../summaries'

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
