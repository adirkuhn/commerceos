import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// The financial reports under Reports, and the financial kinds in
// search. The local shop keeps no chart of accounts or entries, so the
// screens run against a stand-in; the real backend is then asked, without
// writing anything, that the report and search routes answer and add up.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const BANK = '11111111-1111-4111-8111-111111111111'
const SALES = '22222222-2222-4222-8222-222222222222'
const INVOICE = '33333333-3333-4333-8333-333333333333'
const CHART = [
  { id: BANK, code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank' },
  { id: SALES, code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

async function standIn(page: Page) {
  const seen = { exports: [] as string[], trend: [] as string[], parties: [] as string[] }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' || m.id === 'reports' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(cash-flow|revenue-and-costs|party-totals|vat-by-code|search)(\/export)?$/.test(url.pathname), async route => {
    const url = new URL(route.request().url())
    const path = url.pathname
    const q = url.searchParams
    if (path.endsWith('/export')) {
      seen.exports.push(`${path.split('/').slice(-2).join('/')}?${q}`)
      return route.fulfill({ status: 200, headers: { 'content-type': 'text/csv', 'content-disposition': 'attachment; filename="report.csv"',
        'access-control-allow-origin': '*', 'access-control-expose-headers': 'Content-Disposition' }, body: 'x' })
    }
    const range = { from: q.get('from'), to: q.get('to') }
    if (path.endsWith('/cash-flow')) {
      const bank = { account_id: BANK, code: '1100', name: 'Bank', opening: 50000, in: 12100, out: 2100, closing: 60000,
        lines: [{ category: 'customers', in: 12100, out: 0 }, { category: 'vat', in: 0, out: 2100 }] }
      return json(route, 200, { data: { range, accounts: [bank], total: { ...bank, account_id: '', code: '', name: '' } }, error: null })
    }
    if (path.endsWith('/revenue-and-costs')) {
      seen.trend.push(`${q.get('grain')}:${q.get('compare') ?? 'false'}`)
      const compare = q.get('compare') === 'true'
      const buckets = [{ from: '2026-01-01', to: '2026-03-31' }, { from: '2026-04-01', to: '2026-06-30' }]
      const amounts = compare ? [100000, 200000, 50000, 70000] : [100000, 200000]
      return json(route, 200, { data: { grain: q.get('grain'), buckets, compare: compare ? [{ from: '2025-01-01', to: '2025-03-31' }, { from: '2025-04-01', to: '2025-06-30' }] : [],
        sections: [{ type: 'revenue', totals: amounts, groups: [{ heading_code: '', heading_name: '', totals: amounts,
          rows: [{ account_id: SALES, code: '8000', name: 'Sales', amounts }] }] }], gross_margin: amounts, result: amounts }, error: null })
    }
    if (path.endsWith('/party-totals')) {
      seen.parties.push(q.get('side') ?? '')
      const customers = q.get('side') === 'customers'
      return json(route, 200, { data: { side: q.get('side'), range, total: 30000, parties: [
        { party_id: 'p1', name: customers ? 'Example Shop B.V.' : 'Beispiel GmbH', amount: 30000,
          documents: [{ type: customers ? 'invoice' : 'incoming_document', id: INVOICE, date: '2026-01-05', amount: 30000 }] },
      ] }, error: null })
    }
    if (path.endsWith('/vat-by-code')) {
      return json(route, 200, { data: { range, owed: 2100, reclaim: 840, rows: [
        { code_id: SALES, name: 'Hoog', kind: 'sales', rate_basis_points: 2100, country: '', boxes: ['1a'], base: 10000, owed: 2100, reclaim: 0 },
        { code_id: BANK, name: 'Voorbelasting', kind: 'purchase', rate_basis_points: 2100, country: '', boxes: ['5b'], base: 4000, owed: 0, reclaim: 840 },
      ] }, error: null })
    }
    if (path.endsWith('/search')) {
      return json(route, 200, { data: { products: [], suppliers: [], customers: [], sales_orders: [],
        incoming_documents: [{ id: INVOICE, kind: 'purchase_invoice', status: 'booked', reference: 'INV-77', supplier_name: 'Beispiel GmbH', document_date: '2026-03-01' }],
        bank_transactions: [{ id: 'tx-1', account_id: BANK, booking_date: '2026-03-02', amount_minor: -12100, counterparty_name: 'Beispiel GmbH', description: 'INV-77' }],
        journal_entries: [{ id: INVOICE, date: '2026-03-03', description: 'Correction INV-77', kind: 'manual' }] }, error: null })
    }
    return json(route, 200, { data: null, error: null })
  })
  return seen
}

test.describe('financial reports', () => {
  test('cash flow, revenue and costs, customers and suppliers, VAT per code', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const seen = await standIn(page)
    await page.goto('/reports/cash-flow')
    const nav = page.getByRole('navigation', { name: 'Reports' })
    await expect(nav.getByRole('heading', { name: 'Financial' })).toBeVisible()
    await expect(nav.getByRole('link', { name: /Balance sheet/ })).toHaveAttribute('href', '/bookkeeping/reports')
    await expect(page.getByText('From and to customers')).toBeVisible()
    await expect(page.getByTestId('cash-1100-vat')).toContainText('21.00')
    await page.screenshot({ path: 'e2e-screenshots/reports-cash-flow.png', fullPage: true })
    await page.getByLabel('File language').selectOption('en')
    await page.getByRole('button', { name: 'CSV' }).click()
    await expect.poll(() => seen.exports.at(-1)).toContain('cash-flow/export')
    expect(seen.exports.at(-1)).toContain('lang=en')

    await nav.getByRole('button', { name: 'Revenue and costs' }).click()
    await expect(page).toHaveURL(/\/reports\/revenue-and-costs$/)
    await page.getByLabel('Columns').selectOption('quarter')
    await page.getByLabel('Compare').check()
    await expect.poll(() => seen.trend.at(-1)).toBe('quarter:true')
    await expect(page.locator('thead th', { hasText: 'Previous year' })).toBeVisible()
    await expect(page.getByTestId('trend-net-result')).toContainText('3,000.00')
    await page.screenshot({ path: 'e2e-screenshots/reports-revenue-costs.png', fullPage: true })

    await nav.getByRole('button', { name: 'Customers and suppliers' }).click()
    await page.getByRole('button', { name: /Example Shop B.V./ }).click()
    await expect(page.getByRole('button', { name: 'Invoice', exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Costs per supplier' }).click()
    await expect(page.getByRole('button', { name: /Beispiel GmbH/ })).toBeVisible()
    expect(seen.parties).toContain('suppliers')

    await nav.getByRole('button', { name: 'VAT per code' }).click()
    await expect(page.getByRole('cell', { name: 'Hoog' })).toBeVisible()
    await expect(page.getByTestId('vat-totals')).toContainText('8.40')
    await page.screenshot({ path: 'e2e-screenshots/reports-vat-by-code.png', fullPage: true })
  })

  test('search finds purchases, bank transactions and journal entries', async ({ page }) => {
    await standIn(page)
    await page.goto('/search?q=INV-77')
    await expect(page.getByRole('region', { name: 'Purchases and receipts' })).toBeVisible()
    await expect(page.getByRole('region', { name: 'Bank transactions' }).getByRole('link')).toHaveAttribute('href', `/bank/${BANK}?tx=tx-1`)
    await expect(page.getByRole('region', { name: 'Journal entries' }).getByRole('link')).toHaveAttribute('href', `/bookkeeping/entries/${INVOICE}`)
  })

  test('the real API answers, adds up and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const reader = mintToken('customer_user')
      type Cash = { opening: number; closing: number; in: number; out: number }
      const cf = await api<{ accounts: Cash[]; total: Cash }>(request, reader, '/cash-flow?from=2026-01-01&to=2026-12-31', { method: 'GET' })
      for (const a of [...cf.accounts, cf.total]) expect(a.opening + a.in - a.out).toBe(a.closing)

      const tr = await api<{ buckets: unknown[]; compare: unknown[]; result: number[] }>(request, reader,
        '/revenue-and-costs?from=2026-01-01&to=2026-12-31&grain=quarter&compare=true', { method: 'GET' })
      expect(tr.buckets).toHaveLength(4)
      expect(tr.compare).toHaveLength(4)
      const pl = await api<{ result: number[] }>(request, reader, '/profit-and-loss?from=2026-01-01&to=2026-12-31', { method: 'GET' })
      expect(tr.result.slice(0, 4).reduce((s, v) => s + v, 0)).toBe(pl.result[0])

      for (const side of ['customers', 'suppliers']) {
        const p = await api<{ parties: { amount: number }[]; total: number }>(request, reader, `/party-totals?side=${side}&from=2026-01-01&to=2026-12-31`, { method: 'GET' })
        expect(p.parties.reduce((s, x) => s + x.amount, 0)).toBe(p.total)
      }
      const v = await api<{ rows: { owed: number; reclaim: number }[]; owed: number; reclaim: number }>(request, reader, '/vat-by-code?from=2026-01-01&to=2026-12-31', { method: 'GET' })
      expect(v.rows.reduce((s, r) => s + r.owed, 0)).toBe(v.owed)

      const csv = await request.fetch(`${API_BASE_URL}/cash-flow/export?from=2026-01-01&to=2026-12-31&format=csv&lang=en`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(csv.status()).toBe(200)
      expect(await csv.text()).toContain('Cash flow')

      const tooLong = await request.fetch(`${API_BASE_URL}/revenue-and-costs?from=2020-01-01&to=2026-12-31&grain=month`, { headers: { Authorization: `Bearer ${reader}` } })
      expect(tooLong.status()).toBe(422)
      expect((await tooLong.json()).error.code).toBe('REPORT_RANGE_TOO_LONG')

      const found = await api<Record<string, unknown[]>>(request, reader, '/search?q=e2e-nothing-matches-this', { method: 'GET' })
      for (const kind of ['journal_entries', 'incoming_documents', 'bank_transactions']) expect(found[kind]).toEqual([])
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
