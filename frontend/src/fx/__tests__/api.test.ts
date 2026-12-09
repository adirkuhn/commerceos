import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as api from '../api'
import type { ExchangeRate, APIResponse } from '../types'

const TOKEN = 'test-token'

function mockFetch<T>(data: T, status = 200) {
  const body: APIResponse<T> = { data, error: null }
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  }))
}

function mockFetchError(code: string, message: string, status = 422) {
  const body: APIResponse<null> = { data: null, error: { code, message } }
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status, json: () => Promise.resolve(body) }))
}

const sample: ExchangeRate = {
  currency_code: 'USD', base_currency: 'EUR', rate_date: '2026-12-04', rate_micros: 1_087_600, source: 'manual', updated_at: '2026-12-04T10:00:00Z',
}

function call() {
  const [url, options] = vi.mocked(fetch).mock.calls[0]
  return { url: String(url), method: options?.method, body: options?.body ? JSON.parse(options.body as string) : undefined }
}

beforeEach(() => { vi.restoreAllMocks() })

describe('exchange rates api', () => {
  it('lists the current rates', async () => {
    mockFetch({ base_currency: 'EUR', date: '2026-12-04', rates: [sample] })
    const got = await api.listCurrentExchangeRates(TOKEN)
    expect(got.rates).toEqual([sample])
    expect(call()).toMatchObject({ method: 'GET' })
    expect(call().url).toMatch(/\/fx\/rates\/current$/)
  })

  it('lists one currency’s history', async () => {
    mockFetch([sample])
    await api.listExchangeRateHistory(TOKEN, 'USD')
    expect(call().url).toMatch(/\/fx\/rates\?currency_code=USD$/)
  })

  it('PUTs a hand-typed rate for a day with every field', async () => {
    mockFetch(sample)
    await api.setExchangeRate(TOKEN, 'USD', '2026-12-04', 1_087_600)
    expect(call()).toEqual({ url: expect.stringMatching(/\/fx\/rates\/USD\/2026-12-04$/), method: 'PUT', body: { rate_micros: 1_087_600 } })
  })

  it('DELETEs a day’s hand-typed rate', async () => {
    mockFetch(null)
    await api.deleteExchangeRate(TOKEN, 'USD', '2026-12-04')
    expect(call()).toMatchObject({ method: 'DELETE' })
    expect(call().url).toMatch(/\/fx\/rates\/USD\/2026-12-04$/)
  })

  it('saves the settings and fetches the ECB rates', async () => {
    mockFetch({ ecb_enabled: true, base_currency: 'EUR', last_ecb_date: null })
    await api.saveExchangeRateSettings(TOKEN, { ecb_enabled: true })
    expect(call()).toEqual({ url: expect.stringMatching(/\/fx\/settings$/), method: 'PUT', body: { ecb_enabled: true } })

    vi.restoreAllMocks()
    mockFetch({ days: 1, rates: 30, to_date: '2026-12-04' })
    expect(await api.fetchEcbRates(TOKEN)).toEqual({ days: 1, rates: 30, to_date: '2026-12-04' })
    expect(call()).toMatchObject({ method: 'POST' })
  })

  it('throws the server error', async () => {
    mockFetchError('EXCHANGE_RATE_BASE_CURRENCY', 'the shop own currency needs no exchange rate')
    await expect(api.setExchangeRate(TOKEN, 'EUR', '2026-12-04', 1_000_000)).rejects.toThrow()
  })
})
