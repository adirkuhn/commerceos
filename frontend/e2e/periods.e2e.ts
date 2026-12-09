import { randomUUID } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial years and VAT periods. Closing a year posts for good and the
// local shop keeps no chart of accounts, so the screen runs against a
// stand-in: a closed year to reopen, an open one to close, and a change
// of the VAT return frequency. The real backend is asked, without
// writing anything, that its period routes are there.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const CHART = [
  { id: 'e2e-result', code: '0500', name: 'Result', type: 'equity', taxonomy: '', role: 'result' },
  { id: 'e2e-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

async function standIn(page: Page) {
  const state = { closed: [] as string[], frequency: 'quarter' }
  const year = (id: string, start: string, end: string, closable: boolean) => ({
    id, start_date: start, end_date: end,
    status: state.closed.includes(id) ? 'closed' : 'open',
    ...(state.closed.includes(id) ? { closed_at: '2026-02-01T09:00:00Z' } : {}),
    closable: closable && !state.closed.includes(id),
    reopenable: state.closed.includes(id) && state.closed[state.closed.length - 1] === id,
  })
  const periods = () => ({
    years: [year('y25', '2025-03-01', '2025-12-31', true), year('y26', '2026-01-01', '2026-12-31', false)],
    vat_periods: state.frequency === 'quarter'
      ? [{ id: 'q1', start_date: '2026-01-01', end_date: '2026-03-31', frequency: 'quarter', status: 'filed', filed_at: '2026-04-20T09:00:00Z' },
        { id: 'q2', start_date: '2026-04-01', end_date: '2026-06-30', frequency: 'quarter', status: 'open' }]
      : [{ id: 'q1', start_date: '2026-01-01', end_date: '2026-03-31', frequency: 'quarter', status: 'filed', filed_at: '2026-04-20T09:00:00Z' },
        { id: 'm4', start_date: '2026-04-01', end_date: '2026-04-30', frequency: 'month', status: 'open' },
        { id: 'm5', start_date: '2026-05-01', end_date: '2026-05-31', frequency: 'month', status: 'open' }],
    vat_frequency: state.frequency,
    fiscal_year_start_month: 1,
    lock: { locked_until: '2026-03-31', vat_locked_until: '2026-03-31', first_open_date: '2026-04-01',
      ...(state.closed.length ? { years_locked_until: '2025-12-31' } : {}) },
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(periods|period-lock|vat-frequency|financial-years|posting-)/.test(url.pathname), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path.endsWith('/periods')) return json(route, 200, { data: periods(), error: null })
    if (path.endsWith('/vat-frequency')) {
      state.frequency = (req.postDataJSON() as { frequency: string }).frequency
      return json(route, 200, { data: periods(), error: null })
    }
    if (path.endsWith('/closing-preview')) {
      return json(route, 200, { data: {
        year: year('y25', '2025-03-01', '2025-12-31', true),
        lines: [{ ledger_account_id: 'e2e-sales', code: '8000', name: 'Sales', balance_minor: -125000 }],
        result_minor: 125000, result_account: { id: 'e2e-result', code: '0500', name: 'Result' },
      }, error: null })
    }
    if (path.endsWith('/y25/close')) {
      state.closed.push('y25')
      return json(route, 200, { data: year('y25', '2025-03-01', '2025-12-31', true), error: null })
    }
    if (path.endsWith('/y25/reopen')) {
      state.closed = []
      return json(route, 200, { data: year('y25', '2025-03-01', '2025-12-31', true), error: null })
    }
    if (path.endsWith('/posting-status')) return json(route, 200, { data: { ledger: true, problems: 0 }, error: null })
    if (path.endsWith('/posting-problems')) return json(route, 200, { data: [], error: null })
    return json(route, 200, { data: null, error: null })
  })
  return state
}

test.describe('periods', () => {
  test('closes and reopens a year, and shows the VAT return frequency', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const state = await standIn(page)
    await page.goto('/bookkeeping/periods')
    await expect(page.getByRole('heading', { level: 1, name: 'Years & periods' })).toBeVisible()
    await expect(page.getByRole('status').filter({ hasText: 'Locked up to and including' })).toBeVisible()

    const years = page.getByRole('region', { name: 'Financial years' })
    await years.getByRole('button', { name: 'Close year' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('0500 Result')
    await expect(dialog).toContainText('Profit')
    await page.screenshot({ path: 'e2e-screenshots/periods-close.png', fullPage: true })
    await dialog.getByRole('button', { name: 'Close year' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(state.closed).toEqual(['y25'])
    await expect(years.getByText('Closed', { exact: true })).toBeVisible()

    await years.getByRole('button', { name: 'Reopen' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Reopen year' }).click()
    await expect(years.getByRole('button', { name: 'Close year' })).toBeVisible()
    expect(state.closed).toEqual([])

    const vat = page.getByRole('region', { name: 'VAT periods' })
    await expect(vat.getByTestId('vat-frequency')).toHaveText('VAT return filed: Quarterly')
    await expect(vat.getByRole('link', { name: /Bookkeeping settings/ })).toHaveAttribute('href', '/settings/bookkeeping')
    await expect(vat.getByRole('row')).toHaveCount(3)
    await page.screenshot({ path: 'e2e-screenshots/periods.png', fullPage: true })
  })

  test('the real period API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const lock = await api<{ locked_until?: string; first_open_date?: string }>(request, token, '/period-lock', { method: 'GET' })
      if (lock.locked_until) expect(lock.first_open_date).toBeTruthy()

      for (const path of [`/financial-years/${randomUUID()}/close`, `/financial-years/${randomUUID()}/reopen`]) {
        const res = await request.fetch(`${API_BASE_URL}${path}`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
        expect(res.status()).toBe(404)
        expect((await res.json()).error.code).toBe('FINANCIAL_YEAR_NOT_FOUND')
      }
      const reader = await request.fetch(`${API_BASE_URL}/financial-years/${randomUUID()}/close`, {
        method: 'POST', headers: { Authorization: `Bearer ${mintToken('customer_user')}` },
      })
      expect(reader.status()).toBe(403)

      const bad = await request.fetch(`${API_BASE_URL}/vat-frequency`, {
        method: 'PUT', headers: { Authorization: `Bearer ${token}`, 'content-type': 'application/json' }, data: { frequency: 'weekly' },
      })
      expect(bad.status()).toBeGreaterThanOrEqual(400)
      expect(bad.status()).toBeLessThan(500)
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
