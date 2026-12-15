import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../promotions/api', () => ({ getPromotion: vi.fn() }))

import * as promotions from '../../promotions/api'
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
