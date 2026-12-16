import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Stock in the books. The local shop keeps no chart of accounts, and
// switching on posts for real, so the screens run against a stand-in:
// switching on from a date with a picked account, posting the opening
// stock, and the stock valuation report. The real backend is then asked,
// without writing anything, that its routes answer.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const CAP = '22222222-2222-4222-8222-222222222222'
const COGS = '44444444-4444-4444-8444-444444444444'
const ROLES = ['stock', 'goods_received', 'cost_of_sales', 'stock_differences', 'price_differences']
const CHART = [
  { id: CAP, code: '0500', name: 'Capital', type: 'equity', taxonomy: '', role: '' },
  { id: COGS, code: '7000', name: 'Cost of goods', type: 'cost_of_sales', taxonomy: '', role: '' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

async function standIn(page: Page) {
  const seen = { put: null as unknown, opening: null as unknown, exports: [] as string[] }
  let books: Record<string, unknown> = { ledger: true, enabled: false, from: null, accounts: ROLES.map(role => ({ role })) }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/chart'), route => json(route, 200, {
    data: { setup: { scheme: '', set_up_at: '2026-01-01T00:00:00Z' }, schemes: [] }, error: null,
  }))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  // The rest of Settings > Bookkeeping.
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-roles'), route => json(route, 200, { data: [], error: null }))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/periods'), route => json(route, 200, {
    data: { years: [], vat_periods: [], vat_frequency: 'quarter', fiscal_year_start_month: 1, lock: {} }, error: null }))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/oss'), route => json(route, 200, { data: { registered: false }, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/stock-(books|valuation)/.test(url.pathname), async route => {
    const req = route.request()
    const url = new URL(req.url())
    if (url.pathname.endsWith('/stock-books') && req.method() === 'PUT') {
      seen.put = req.postDataJSON()
      books = { ledger: true, enabled: true, from: '2026-07-01',
        accounts: ROLES.map((role, i) => ({ role, account_id: role === 'cost_of_sales' ? COGS : `5555555${i}-5555-4555-8555-555555555555`, code: `${3000 + i}`, name: role })) }
      return json(route, 200, { data: books, error: null })
    }
    if (url.pathname.endsWith('/stock-books')) return json(route, 200, { data: books, error: null })
    if (url.pathname.endsWith('/stock-books/opening') && req.method() === 'POST') {
      seen.opening = req.postDataJSON()
      return json(route, 201, { data: { entry_id: '66666666-6666-4666-8666-666666666666' } })
    }
    if (url.pathname.endsWith('/stock-books/opening')) return json(route, 200, { data: { date: '2026-06-30', total: 120000, skus: 3, unvalued: 0 }, error: null })
    if (url.pathname.endsWith('/stock-valuation/export')) {
      seen.exports.push(url.search)
      return route.fulfill({ status: 200, headers: { 'content-type': 'text/csv', 'content-disposition': 'attachment; filename="stock-valuation.csv"', 'access-control-allow-origin': '*' }, body: 'x' })
    }
    return json(route, 200, { data: {
      date: url.searchParams.get('date'), total: 1000, unvalued: 0, booked: 900, difference: 100,
      rows: [{ sku_id: '77777777-7777-4777-8777-777777777777', sku_code: 'CS-1', name: 'Carne Seca', quantity: 4, unit_cost: 250, value: 1000 }],
    }, error: null })
  })
  return seen
}

test.describe('stock in the books', () => {
  test('switch on from a date, post the opening stock and read the valuation', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const seen = await standIn(page)
    await page.goto('/settings/bookkeeping')
    const section = page.getByTestId('stock-books')
    await expect(section.getByText(/Off: purchases of goods are costs/)).toBeVisible()
    await section.getByLabel('Start date').fill('2026-07-01')
    await section.getByRole('combobox', { name: 'Cost of goods sold' }).selectOption(COGS)
    await section.getByRole('button', { name: 'Start keeping stock in the books' }).click()
    await expect(section.getByText(/On since/)).toBeVisible()
    expect(seen.put).toEqual({ enabled: true, from: '2026-07-01', accounts: { stock: null, goods_received: null, cost_of_sales: COGS, stock_differences: null, price_differences: null } })

    const opening = page.getByTestId('stock-opening')
    await expect(opening).toContainText('1,200.00')
    await opening.getByRole('combobox', { name: 'Against account' }).selectOption(CAP)
    await opening.getByRole('button', { name: 'Post opening stock' }).click()
    await expect(opening.getByText('Opening stock posted.')).toBeVisible()
    expect(seen.opening).toEqual({ counter_account_id: CAP })
    await page.screenshot({ path: 'e2e-screenshots/stock-books-settings.png', fullPage: true })

    await page.goto('/bookkeeping/reports/stock')
    await expect(page.getByRole('cell', { name: 'Carne Seca' })).toBeVisible()
    await expect(page.getByTestId('stock-difference')).toContainText('1.00')
    await page.getByRole('button', { name: 'Export' }).click()
    await page.getByRole('menuitem', { name: 'CSV' }).click()
    await expect.poll(() => seen.exports.at(-1)).toContain('format=csv')
    await page.screenshot({ path: 'e2e-screenshots/stock-valuation.png', fullPage: true })
  })

  test('the real stock API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const reader = mintToken('customer_user')
      const books = await api<{ enabled: boolean; accounts: { role: string }[] }>(request, reader, '/stock-books', { method: 'GET' })
      expect(books.accounts.map(a => a.role)).toEqual(ROLES)
      const v = await api<{ rows: { value: number }[]; total: number }>(request, reader, '/stock-valuation?date=2026-12-31', { method: 'GET' })
      expect(v.rows.reduce((s, r) => s + r.value, 0)).toBe(v.total)
      const csv = await request.fetch(`${API_BASE_URL}/stock-valuation/export?date=2026-12-31&format=csv&lang=en`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(csv.status()).toBe(200)
      expect(await csv.text()).toContain('Stock valuation')
      const denied = await request.fetch(`${API_BASE_URL}/stock-books`, { method: 'PUT', data: { enabled: false, from: null, accounts: null }, headers: { Authorization: `Bearer ${reader}` } })
      expect(denied.status()).toBe(403)
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
