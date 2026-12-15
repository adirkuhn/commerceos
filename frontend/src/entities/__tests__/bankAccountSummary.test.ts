import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../bank/api', () => ({ getAccount: vi.fn(), listTransactions: vi.fn() }))

import * as bank from '../../bank/api'
import { bankAccount } from '../../bank/__tests__/fixtures'
import { ENTITY_MODULE, entityPath } from '../entityTypes'
import { bankAccountPath } from '../../bank/bankPaths'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

describe('bank account', () => {
  it('opens on the account’s own page, while financial is on', () => {
    expect(entityPath('bank-account', 'a 1')).toBe(bankAccountPath('a 1'))
    expect(ENTITY_MODULE['bank-account']).toBe('financial')
  })
})

describe('bank account summary', () => {
  it('names the account with whether it is in use, its kind, IBAN, currency and how many transactions are still to match', async () => {
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount())
    vi.mocked(bank.listTransactions).mockResolvedValue({ data: [], meta: { total: 4, page: 1, per_page: 1 } })

    const s = await loadSummary('t', 'bank-account', 'acc-1')

    expect(bank.getAccount).toHaveBeenCalledWith('t', 'acc-1')
    // Only the count: one row, the transactions not fully matched.
    expect(bank.listTransactions).toHaveBeenCalledWith('t', { account_id: 'acc-1', state: 'open', per_page: 1 })
    expect(s).toEqual({
      title: 'Main account', status: 'active',
      facts: [
        { label: 'kind', kind: 'term', value: 'bank' },
        { label: 'iban', kind: 'text', value: 'NL91ABNA0417164300' },
        { label: 'currency', kind: 'text', value: 'EUR' },
        { label: 'balance', kind: 'money', minor: 125000, currency: 'EUR' },
        { label: 'toMatch', kind: 'text', value: '4' },
      ],
    })
  })

  it('adds the balance per the bank statement only when it differs from the books', async () => {
    vi.mocked(bank.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 1 } })
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount({ statement_balance_minor: 120000 }))
    const differs = await loadSummary('t', 'bank-account', 'acc-1')
    expect(differs.facts).toContainEqual({ label: 'statementBalance', kind: 'money', minor: 120000, currency: 'EUR' })

    forgetSummaries()
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount({ statement_balance_minor: 125000 }))
    const same = await loadSummary('t', 'bank-account', 'acc-1')
    expect(same.facts.map(f => f.label)).not.toContain('statementBalance')
  })

  it('names a payment provider account’s provider and goes without the count when it cannot be read', async () => {
    vi.mocked(bank.getAccount).mockResolvedValue(bankAccount({ kind: 'payment_provider', provider: 'stripe', iban: '', active: false }))
    vi.mocked(bank.listTransactions).mockRejectedValue(new Error('down'))

    const s = await loadSummary('t', 'bank-account', 'acc-1')

    expect(s).toEqual({
      title: 'Main account', status: 'inactive',
      facts: [
        { label: 'kind', kind: 'term', value: 'payment_provider' },
        { label: 'provider', kind: 'term', value: 'stripe' },
        { label: 'currency', kind: 'text', value: 'EUR' },
        { label: 'balance', kind: 'money', minor: 125000, currency: 'EUR' },
      ],
    })
  })
})
