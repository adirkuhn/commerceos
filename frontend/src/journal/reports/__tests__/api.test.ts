import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../../settings/codedRequest', () => ({ codedRequest: vi.fn() }))
vi.mock('../../../config/appEnv', () => ({ appEnv: () => ({ VITE_API_BASE_URL: 'https://api.test/api/v1' }) }))
import { codedRequest } from '../../../settings/codedRequest'
import { getBalanceSheet, getProfitAndLoss } from '../api'

beforeEach(() => vi.mocked(codedRequest).mockResolvedValue({}))

describe('statement columns in the query', () => {
  it('asks the balance sheet for a date per column, in order', async () => {
    await getBalanceSheet('t', ['2026-01-31', '2025-01-31'])
    expect(codedRequest).toHaveBeenCalledWith('GET', 'https://api.test/api/v1/balance-sheet?date=2026-01-31&date=2025-01-31', 't')
  })

  it('asks the profit and loss for a from and to per column, in pairs', async () => {
    await getProfitAndLoss('t', [{ from: '2026-01-01', to: '2026-01-31' }, { from: '2026-01-01', to: '2026-03-31' }])
    expect(codedRequest).toHaveBeenCalledWith('GET',
      'https://api.test/api/v1/profit-and-loss?from=2026-01-01&to=2026-01-31&from=2026-01-01&to=2026-03-31', 't')
  })
})
