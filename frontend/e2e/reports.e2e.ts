import { randomUUID } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Bookkeeping reports. The local shop keeps no chart of accounts or
// entries, so the screens run against a stand-in: a balance sheet with a
// debit and a credit side per quarter, a profit and loss account keeping
// the filter, the debtors' ageing and the audit file download. The real backend is then asked, without writing
// anything, that its report routes answer and tie up.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const BANK = '11111111-1111-4111-8111-111111111111'
const CAP = '22222222-2222-4222-8222-222222222222'
const YEAR = '33333333-3333-4333-8333-333333333333'
const CHART = [
  { id: BANK, code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank' },
  { id: CAP, code: '0500', name: 'Capital', type: 'equity', taxonomy: '', role: '' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const section = (type: string, id: string, code: string, name: string, amounts: number[]) => ({
  type, totals: amounts, groups: [{ heading_code: '', heading_name: '', totals: amounts, rows: [{ account_id: id, code, name, taxonomy: '', amounts }] }],
})

async function standIn(page: Page) {
  const seen = { dates: [] as string[], ranges: [] as string[], exports: [] as string[] }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(balance-sheet|profit-and-loss|ageing|periods|financial-years|posting-)/.test(url.pathname), async route => {
    const url = new URL(route.request().url())
    const path = url.pathname
    const file = (name: string, type: string) => {
      seen.exports.push(`${path.split('/').slice(-2).join('/')}?${url.searchParams}`)
      return route.fulfill({ status: 200, headers: { 'content-type': type, 'content-disposition': `attachment; filename="${name}"`,
        'access-control-allow-origin': '*', 'access-control-expose-headers': 'Content-Disposition' }, body: 'x' })
    }
    if (path.endsWith('/export')) return file('report.csv', 'text/csv')
    if (path.endsWith('/auditfile')) return file('auditfile.xaf', 'application/xml')
    if (path.endsWith('/balance-sheet')) {
      const cols = url.searchParams.getAll('date')
      seen.dates = cols
      const v = (a: number) => cols.map(() => a)
      return json(route, 200, { data: { dates: cols, assets: [section('liquid_assets', BANK, '1100', 'Bank', v(150000))],
        liabilities: [section('equity', CAP, '0500', 'Capital', v(100000))], result: v(50000),
        open_years: [{ year: '2026', from: '2026-01-01', to: '2026-12-31', amounts: v(50000) }],
        total_assets: v(150000), total_liabilities: v(150000), balanced: true }, error: null })
    }
    if (path.endsWith('/profit-and-loss')) {
      const tos = url.searchParams.getAll('to')
      const ranges = url.searchParams.getAll('from').map((from, i) => ({ from, to: tos[i] }))
      seen.ranges = ranges.map(r => `${r.from}..${r.to}`)
      const v = ranges.map(() => 80000)
      return json(route, 200, { data: { ranges, sections: [section('revenue', CAP, '8000', 'Sales', v)], gross_margin: v, result: v }, error: null })
    }
    if (path.endsWith('/ageing')) {
      return json(route, 200, { data: { side: 'debtors', date: url.searchParams.get('date'), total: 12100, totals: [0, 12100, 0, 0],
        parties: [{ party_id: 'c1', name: 'Jan Voorbeeld', buckets: [0, 12100, 0, 0], total: 12100, items: [
          { document_id: randomUUID(), document_type: 'invoice', number: '2026-0001', date: '2026-05-01', due_date: '2026-05-15', days: 45, bucket: 1, open_minor: 12100 },
        ] }] }, error: null })
    }
    if (path.endsWith('/periods')) {
      return json(route, 200, { data: { years: [{ id: YEAR, start_date: '2026-01-01', end_date: '2026-12-31', status: 'open', closable: false, reopenable: false }],
        vat_periods: [], vat_frequency: 'quarter', lock: {} }, error: null })
    }
    if (path.endsWith('/posting-status')) return json(route, 200, { data: { ledger: true, problems: 0 }, error: null })
    if (path.endsWith('/posting-problems')) return json(route, 200, { data: [], error: null })
    return json(route, 200, { data: null, error: null })
  })
  return seen
}

test.describe('reports', () => {
  test('shows the balance sheet, profit and loss and ageing, and downloads them', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const seen = await standIn(page)
    await page.goto('/bookkeeping/reports')
    await expect(page.getByRole('heading', { level: 1, name: 'Balance sheet' })).toBeVisible()
    const debit = page.getByTestId('balance-debit')
    const credit = page.getByTestId('balance-credit')
    await expect(debit.getByText('Cash and bank', { exact: true })).toBeVisible()
    await expect(credit.getByText('Current year results')).toBeVisible()
    await expect(page.getByTestId('report-filter')).toContainText(/^Balance sheet for quarter \d \d{4} per month/)

    // The first half of 2026 per quarter: its start and each quarter's end; then the half before.
    await page.goto('/bookkeeping/reports?period=202601..202603')
    await page.getByTestId('report-filter').click()
    const filter = page.getByRole('search', { name: 'Report filters' })
    await filter.getByRole('button', { name: 'January 2026' }).click()
    await filter.getByRole('button', { name: 'June 2026' }).click()
    await filter.getByText('Quarter', { exact: true }).click()
    await filter.getByRole('button', { name: 'Filter' }).click()
    await expect.poll(() => seen.dates).toEqual(['2025-12-31', '2026-03-31', '2026-06-30'])
    await expect(debit.locator('thead th')).toHaveCount(4)
    await page.getByRole('button', { name: 'Go to Jul 2025 – Dec 2025' }).click()
    await expect(page).toHaveURL(/period=202507\.\.202512&granularity=quarter/)
    await expect.poll(() => seen.dates).toEqual(['2025-06-30', '2025-09-30', '2025-12-31'])
    await page.screenshot({ path: 'e2e-screenshots/reports-balance.png', fullPage: true })
    await page.getByLabel('File language').selectOption('en')
    await page.getByRole('button', { name: 'Export' }).click()
    await page.getByRole('menuitem', { name: 'CSV' }).click()
    await expect.poll(() => seen.exports.at(-1)).toContain('format=csv')
    expect(seen.exports.at(-1)).toContain('lang=en')

    // The next report keeps the filter: a column per quarter.
    await page.getByRole('button', { name: 'Profit and loss' }).click()
    await expect(page).toHaveURL(/\/bookkeeping\/reports\/profit\?period=202507\.\.202512&granularity=quarter$/)
    await expect.poll(() => seen.ranges).toEqual(['2025-07-01..2025-09-30', '2025-10-01..2025-12-31'])
    await expect(page.getByTestId('report-net-result')).toContainText('800.00')
    await page.screenshot({ path: 'e2e-screenshots/reports-profit-by-quarter.png', fullPage: true })

    await page.getByRole('button', { name: 'Debtors' }).click()
    await page.getByRole('button', { name: /Jan Voorbeeld/ }).click()
    await expect(page.getByRole('button', { name: '2026-0001' })).toBeVisible()
    await expect(page.getByTestId('ageing-totals')).toContainText('121.00')
    await page.screenshot({ path: 'e2e-screenshots/reports-ageing.png', fullPage: true })

    await page.getByRole('button', { name: 'Audit file' }).click()
    await page.getByRole('button', { name: 'Download XAF' }).click()
    await expect.poll(() => seen.exports.at(-1)).toContain(`${YEAR}/auditfile`)
  })

  test('a report taller than the screen scrolls instead of being cut off', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 420 })
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await standIn(page)
    await page.goto('/bookkeeping/reports')
    const credit = page.getByTestId('balance-credit')
    await expect(credit.getByText('Current year results')).toBeVisible()

    // The card keeps its full height: nothing inside it is clipped away.
    const card = page.locator('section', { has: credit })
    const clipped = await card.evaluate(el => el.scrollHeight - el.clientHeight)
    expect(clipped).toBeLessThanOrEqual(1)

    // The page scrolls down to the last line of the credit side.
    const last = credit.getByText('Current year results')
    await last.scrollIntoViewIfNeeded()
    await expect(last).toBeInViewport()
  })

  test('the real report API answers, ties up and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const reader = mintToken('customer_user')
      const bs = await api<{ balanced: boolean; dates: string[] }>(request, reader, '/balance-sheet?date=2026-12-31&date=2025-12-31', { method: 'GET' })
      expect(bs.balanced).toBe(true)
      expect(bs.dates).toEqual(['2026-12-31', '2025-12-31'])
      const pl = await api<{ result: number[] }>(request, reader, '/profit-and-loss?from=2026-01-01&to=2026-12-31', { method: 'GET' })
      expect(pl.result).toHaveLength(1)
      // Months of a quarter and the quarter: the months add up to it.
      const months = await api<{ result: number[] }>(request, reader,
        '/profit-and-loss?from=2026-01-01&to=2026-01-31&from=2026-02-01&to=2026-02-28&from=2026-03-01&to=2026-03-31&from=2026-01-01&to=2026-03-31', { method: 'GET' })
      expect(months.result[0] + months.result[1] + months.result[2]).toBe(months.result[3])
      const unpaired = await request.fetch(`${API_BASE_URL}/profit-and-loss?from=2026-01-01&from=2026-02-01&to=2026-01-31`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(unpaired.status()).toBe(422)
      expect((await unpaired.json()).error.code).toBe('REPORT_RANGES_UNPAIRED')
      for (const side of ['debtors', 'creditors']) {
        const a = await api<{ totals: number[]; total: number }>(request, reader, `/ageing?side=${side}&date=2026-12-31`, { method: 'GET' })
        expect(a.totals.reduce((s, v) => s + v, 0)).toBe(a.total)
      }

      const csv = await request.fetch(`${API_BASE_URL}/balance-sheet/export?date=2026-12-31&format=csv&lang=en`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(csv.status()).toBe(200)
      expect(await csv.text()).toContain('Balance sheet')

      const bad = await request.fetch(`${API_BASE_URL}/profit-and-loss?from=2026-02-01&to=2026-01-01`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(bad.status()).toBe(422)
      expect((await bad.json()).error.code).toBe('REPORT_RANGE_INVALID')

      const missing = await request.fetch(`${API_BASE_URL}/financial-years/${randomUUID()}/auditfile`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(missing.status()).toBe(404)
      expect((await missing.json()).error.code).toBe('FINANCIAL_YEAR_NOT_FOUND')
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
