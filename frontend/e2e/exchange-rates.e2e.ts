import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, keepSetting, API_BASE_URL } from './fixtures'

// Settings > Exchange rates. The screen runs against a stand-in, so the
// ECB switch is never turned on for real (that would download the ECB's
// rates). The real backend is then asked to keep, read and remove a
// hand-typed rate for XTS (the ISO code for testing, which no shop uses)
// and to answer and refuse what it should; the shop's settings are put back.
type Rate = { currency_code: string; base_currency: string; rate_date: string; rate_micros: number; source: 'manual' | 'ecb'; updated_at: string }
type Settings = { ecb_enabled: boolean; base_currency: string; last_ecb_date: string | null }

const API_ORIGIN = new URL(API_BASE_URL).origin

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const ecbUSD: Rate = { currency_code: 'USD', base_currency: 'EUR', rate_date: '2026-12-04', rate_micros: 1_087_600, source: 'ecb', updated_at: '2026-12-04T15:10:00Z' }

// standIn answers the exchange-rate routes from memory and records what was sent.
async function standIn(page: Page) {
  let settings: Settings = { ecb_enabled: false, base_currency: 'EUR', last_ecb_date: null }
  const rates: Rate[] = []
  const seen = { settings: [] as unknown[], fetched: 0, set: [] as { path: string; body: unknown }[], deleted: [] as string[] }
  await page.route(url => url.origin === API_ORIGIN && /\/api\/v1\/fx\//.test(url.pathname), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname.replace(/^.*\/api\/v1/, '')
    const method = req.method()
    if (path === '/fx/settings' && method === 'GET') return json(route, 200, { data: settings, error: null })
    if (path === '/fx/settings' && method === 'PUT') {
      seen.settings.push(req.postDataJSON())
      settings = { ...settings, ...(req.postDataJSON() as Partial<Settings>) }
      return json(route, 200, { data: settings, error: null })
    }
    if (path === '/fx/ecb-fetch') {
      seen.fetched++
      rates.push(ecbUSD)
      settings = { ...settings, last_ecb_date: '2026-12-04' }
      return json(route, 200, { data: { days: 62, rates: 1860, to_date: '2026-12-04' }, error: null })
    }
    if (path === '/fx/rates/current') {
      const latest = new Map<string, Rate>()
      for (const r of [...rates].sort((a, b) => a.rate_date.localeCompare(b.rate_date) || (a.source === 'manual' ? 1 : -1))) latest.set(r.currency_code, r)
      return json(route, 200, { data: { base_currency: 'EUR', date: '2026-12-05', rates: [...latest.values()] }, error: null })
    }
    if (path === '/fx/rates' && method === 'GET') {
      const code = new URL(req.url()).searchParams.get('currency_code')
      return json(route, 200, { data: rates.filter(r => r.currency_code === code).sort((a, b) => b.rate_date.localeCompare(a.rate_date)), error: null })
    }
    const m = /^\/fx\/rates\/([A-Z]{3})\/(\d{4}-\d{2}-\d{2})$/.exec(path)
    if (m && method === 'PUT') {
      seen.set.push({ path, body: req.postDataJSON() })
      const r: Rate = { currency_code: m[1], base_currency: 'EUR', rate_date: m[2], rate_micros: (req.postDataJSON() as { rate_micros: number }).rate_micros, source: 'manual', updated_at: '' }
      rates.push(r)
      return json(route, 200, { data: r, error: null })
    }
    if (m && method === 'DELETE') {
      seen.deleted.push(path)
      const i = rates.findIndex(r => r.currency_code === m[1] && r.rate_date === m[2] && r.source === 'manual')
      if (i >= 0) rates.splice(i, 1)
      return json(route, 200, { data: null, error: null })
    }
    return json(route, 404, { data: null, error: { code: 'NOT_FOUND', message: path } })
  })
  return seen
}

test.describe('exchange rates', () => {
  test('switches the ECB rates on, types in a rate and removes it', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/exchange-rates')
    await expect(page.getByRole('heading', { name: 'Exchange rates', level: 2 })).toBeVisible()
    const ecb = page.getByRole('checkbox', { name: 'Take the ECB reference rates' })
    await expect(ecb).not.toBeChecked()
    await expect(page.getByText('No exchange rates yet.')).toBeVisible()

    await ecb.check()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(page.getByRole('status')).toHaveText('62 days of ECB rates saved.')
    expect(seen.settings).toEqual([{ ecb_enabled: true }])
    expect(seen.fetched).toBe(1)
    const today = page.getByRole('table', { name: 'Rates today' })
    await expect(today.getByRole('row', { name: /USD/ })).toContainText('1.0876')
    await expect(page.getByTestId('fx-ecb-last')).toContainText('Newest ECB rates')

    await page.getByLabel('Currency').fill('gbp')
    await page.getByLabel('Date').fill('2026-12-04')
    await page.getByLabel('Rate', { exact: true }).fill('0,8539')
    await page.getByRole('button', { name: 'Save rate' }).click()
    await expect(page.getByRole('status')).toHaveText('Rate for GBP saved.')
    expect(seen.set).toEqual([{ path: '/fx/rates/GBP/2026-12-04', body: { rate_micros: 853_900 } }])
    await expect(today.getByRole('row', { name: /GBP/ })).toContainText('Typed in')
    await page.screenshot({ path: 'e2e-screenshots/exchange-rates.png', fullPage: true })

    await page.getByRole('button', { name: 'History of GBP' }).click()
    const history = page.getByRole('table', { name: 'History of GBP' })
    await history.getByRole('button', { name: /Remove the rate for GBP/ }).click()
    await page.getByRole('button', { name: 'Remove rate' }).click()
    await expect(today.getByRole('row', { name: /GBP/ })).toHaveCount(0)
    expect(seen.deleted).toEqual(['/fx/rates/GBP/2026-12-04'])
  })

  test('is found in the Financial settings', async ({ page }) => {
    await standIn(page)
    await page.goto('/settings')
    const nav = page.getByRole('navigation', { name: 'Settings' })
    await nav.getByRole('group', { name: 'Financial' }).getByRole('button', { name: 'Exchange rates' }).click()
    await expect(page).toHaveURL(/\/settings\/exchange-rates$/)
    await expect(page.getByRole('heading', { name: 'Exchange rates', level: 2 })).toBeVisible()
  })

  test('the real API keeps, reads and removes a hand-typed rate', async ({ request }) => {
    const restore = await keepSetting(request, '/fx/settings')
    const token = mintToken()
    const call = (method: string, path: string, data?: unknown, as = token) =>
      request.fetch(`${API_BASE_URL}${path}`, { method, headers: { Authorization: `Bearer ${as}`, 'content-type': 'application/json' }, data })
    try {
      const settings = await api<Settings>(request, token, '/fx/settings', { method: 'GET' })
      expect(typeof settings.ecb_enabled).toBe('boolean')
      // Only owners and admins switch the ECB rates; nobody leaves a field out.
      expect((await call('PUT', '/fx/settings', { ecb_enabled: settings.ecb_enabled }, mintToken('customer_user'))).status()).toBe(403)
      expect((await call('PUT', '/fx/settings', {})).status()).toBe(400)
      expect((await call('PUT', '/fx/rates/XTS/2026-01-02', {})).status()).toBe(400)
      expect((await call('PUT', `/fx/rates/${settings.base_currency}/2026-01-02`, { rate_micros: 1_000_000 })).status()).toBe(422)

      const saved = await api<Rate>(request, token, '/fx/rates/XTS/2026-01-02', { method: 'PUT', body: { rate_micros: 1_234_567 } })
      expect(saved).toMatchObject({ currency_code: 'XTS', rate_date: '2026-01-02', rate_micros: 1_234_567, source: 'manual', base_currency: settings.base_currency })

      // A later date takes it; an earlier one has none.
      const on = await api<Rate>(request, token, '/fx/rate-on?currency_code=XTS&date=2026-01-09', { method: 'GET' })
      expect(on.rate_micros).toBe(1_234_567)
      expect((await call('GET', '/fx/rate-on?currency_code=XTS&date=2026-01-01')).status()).toBe(404)
      const history = await api<Rate[]>(request, token, '/fx/rates?currency_code=XTS', { method: 'GET' })
      expect(history.map(r => r.rate_date)).toEqual(['2026-01-02'])
    } finally {
      await call('DELETE', '/fx/rates/XTS/2026-01-02')
      await restore()
    }
    expect((await call('DELETE', '/fx/rates/XTS/2026-01-02')).status()).toBe(404)
    expect(await api<Rate[]>(request, token, '/fx/rates?currency_code=XTS', { method: 'GET' })).toEqual([])
  })
})
