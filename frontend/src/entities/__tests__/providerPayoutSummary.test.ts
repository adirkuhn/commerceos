import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../bank/api', () => ({ getAccount: vi.fn(), getProviderPayout: vi.fn() }))

import * as bank from '../../bank/api'
import { bankAccount } from '../../bank/__tests__/fixtures'
import { providerPayoutDetail } from '../../bank/__tests__/fixtures.payouts'
import { ENTITY_MODULE, entityPath } from '../entityTypes'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

describe('provider payout', () => {
  it('opens on its own page, while financial is on', () => {
    expect(entityPath('provider-payout', 'po 1')).toBe('/bank/payouts/po%201')
    expect(ENTITY_MODULE['provider-payout']).toBe('financial')
  })

  it('names the payout with when it was paid, from which account and its net', async () => {
    vi.mocked(bank.getProviderPayout).mockResolvedValue(providerPayoutDetail([]))
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount({ id: 'acc-s', name: 'Stripe', kind: 'payment_provider' }))

    const s = await loadSummary('t', 'provider-payout', 'po-1')

    expect(bank.getProviderPayout).toHaveBeenCalledWith('t', 'po-1')
    expect(s).toEqual({ title: 'po_TEST1', facts: [
      { label: 'paidOn', kind: 'date', value: '2026-11-04' },
      { label: 'account', kind: 'text', value: 'Stripe' },
      { label: 'amount', kind: 'money', minor: 3335, currency: 'EUR' },
    ] })
  })
})
