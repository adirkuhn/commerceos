// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import type { ExchangeRate, ExchangeRateSettings } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  listCurrentExchangeRates: vi.fn(), listExchangeRateHistory: vi.fn(), setExchangeRate: vi.fn(), deleteExchangeRate: vi.fn(),
  getExchangeRateSettings: vi.fn(), saveExchangeRateSettings: vi.fn(), fetchEcbRates: vi.fn(),
}))
import * as api from '../api'
import { ExchangeRatesSection } from '../ExchangeRatesSection'

function rate(over: Partial<ExchangeRate> = {}): ExchangeRate {
  return { currency_code: 'USD', base_currency: 'EUR', rate_date: '2026-12-04', rate_micros: 1_087_600, source: 'ecb', updated_at: '2026-12-04T16:10:00Z', ...over }
}

function settings(over: Partial<ExchangeRateSettings> = {}): ExchangeRateSettings {
  return { ecb_enabled: false, base_currency: 'EUR', last_ecb_date: null, ...over }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listCurrentExchangeRates).mockResolvedValue({ base_currency: 'EUR', date: '2026-12-05', rates: [rate()] })
  vi.mocked(api.getExchangeRateSettings).mockResolvedValue(settings())
  vi.mocked(api.listExchangeRateHistory).mockResolvedValue([rate(), rate({ rate_date: '2026-12-03', rate_micros: 1_085_100, source: 'manual' })])
})

describe('ExchangeRatesSection', () => {
  it('shows today’s rate per currency against the shop’s currency', async () => {
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')
    const table = await screen.findByRole('table', { name: 'Rates today' })
    const row = within(table).getByRole('row', { name: /USD/ })
    expect(row).toHaveTextContent('1.0876')
    expect(row).toHaveTextContent('ECB')
    expect(screen.getByText(/1 EUR is worth in each currency today/)).toBeInTheDocument()
  })

  it('has the ECB rates off by default and switches them on, then fetches them', async () => {
    vi.mocked(api.saveExchangeRateSettings).mockResolvedValue(settings({ ecb_enabled: true }))
    vi.mocked(api.fetchEcbRates).mockResolvedValue({ days: 62, rates: 1860, to_date: '2026-12-04' })
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')

    const ecb = await screen.findByRole('checkbox', { name: 'Take the ECB reference rates' })
    expect(ecb).not.toBeChecked()
    await userEvent.click(ecb)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.saveExchangeRateSettings).toHaveBeenCalledWith('tok', { ecb_enabled: true }))
    await waitFor(() => expect(api.fetchEcbRates).toHaveBeenCalledWith('tok'))
    expect(await screen.findByRole('status')).toHaveTextContent('62 days of ECB rates saved.')
    expect(api.listCurrentExchangeRates).toHaveBeenCalledTimes(2)
  })

  it('saves a hand-typed rate for a day', async () => {
    vi.mocked(api.setExchangeRate).mockResolvedValue(rate({ currency_code: 'GBP', rate_micros: 853_900, source: 'manual' }))
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')

    await userEvent.type(await screen.findByLabelText('Currency'), 'gbp')
    await userEvent.clear(screen.getByLabelText('Date'))
    await userEvent.type(screen.getByLabelText('Date'), '2026-12-04')
    await userEvent.type(screen.getByLabelText('Rate'), '0,8539')
    await userEvent.click(screen.getByRole('button', { name: 'Save rate' }))

    await waitFor(() => expect(api.setExchangeRate).toHaveBeenCalledWith('tok', 'GBP', '2026-12-04', 853_900))
  })

  it('refuses a rate that is not a number before sending it', async () => {
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')
    await userEvent.type(await screen.findByLabelText('Currency'), 'GBP')
    await userEvent.type(screen.getByLabelText('Rate'), '-1')
    await userEvent.click(screen.getByRole('button', { name: 'Save rate' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Type a positive rate with at most 6 decimals')
    expect(api.setExchangeRate).not.toHaveBeenCalled()
  })

  it('shows a currency’s history and removes a hand-typed day', async () => {
    vi.mocked(api.deleteExchangeRate).mockResolvedValue(null)
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')

    await userEvent.click(await screen.findByRole('button', { name: 'History of USD' }))
    const history = await screen.findByRole('table', { name: 'History of USD' })
    expect(within(history).getAllByRole('row')).toHaveLength(3)
    expect(within(history).queryAllByRole('button', { name: /Remove/ })).toHaveLength(1)

    await userEvent.click(within(history).getByRole('button', { name: /Remove/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Remove rate' }))
    await waitFor(() => expect(api.deleteExchangeRate).toHaveBeenCalledWith('tok', 'USD', '2026-12-03'))
  })

  it('shows why the ECB rates could not be fetched', async () => {
    vi.mocked(api.getExchangeRateSettings).mockResolvedValue(settings({ ecb_enabled: true, last_ecb_date: '2026-12-03' }))
    vi.mocked(api.fetchEcbRates).mockRejectedValue(new CodedApiError('ECB_UNAVAILABLE', 'down'))
    renderAt(<ExchangeRatesSection />, '/settings/exchange-rates')

    await userEvent.click(await screen.findByRole('button', { name: 'Fetch now' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The ECB rates could not be fetched. Try again later.')
  })
})
