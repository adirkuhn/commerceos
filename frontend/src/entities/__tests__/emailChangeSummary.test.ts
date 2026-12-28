import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../customers/api', () => ({ getCustomer: vi.fn(), getEmailChange: vi.fn() }))

import * as customers from '../../customers/api'
import type { Customer, EmailChange } from '../../customers/types'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

const change = { id: 'ec-1', customer_id: 'c-1', old_email: 'ana@old.example', new_email: 'ana@new.example', status: 'confirmed',
  created_at: '2026-12-28T10:00:00Z' } as EmailChange

// #344: an email change's card.
describe('email change summary', () => {
  it('names the new address, where it stands, the old one and whose it is', async () => {
    vi.mocked(customers.getEmailChange).mockResolvedValue(change)
    vi.mocked(customers.getCustomer).mockResolvedValue({ first_name: 'Ana', last_name: 'Lima' } as Customer)
    expect(await loadSummary('t', 'email-change', 'ec-1')).toEqual({
      title: 'ana@new.example', status: 'confirmed',
      facts: [
        { label: 'oldEmail', kind: 'text', value: 'ana@old.example' },
        { label: 'customer', kind: 'text', value: 'Ana Lima' },
        { label: 'date', kind: 'date', value: '2026-12-28T10:00:00Z' },
      ],
    })
  })

  it('goes without the customer’s name', async () => {
    vi.mocked(customers.getEmailChange).mockResolvedValue(change)
    vi.mocked(customers.getCustomer).mockRejectedValue(new Error('gone'))
    const s = await loadSummary('t', 'email-change', 'ec-1')
    expect(s?.facts.map(f => f.label)).toEqual(['oldEmail', 'date'])
  })
})
