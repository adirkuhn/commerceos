import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// The money part of the Today page. The local shop keeps no chart of
// accounts or entries, so the cards run against a stand-in; the real
// backend is then asked, without writing anything, that the overview
// answers owners and refuses staff.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const FIN = '11111111-1111-4111-8111-111111111111'
const LEDGER = '22222222-2222-4222-8222-222222222222'
const PERIOD = '33333333-3333-4333-8333-333333333333'

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const OVERVIEW = {
  today: '2026-12-05', currency: 'EUR', ledger: true, unavailable: ['payables'],
  cash: { total_minor: 130000, accounts: [
    { ledger_account_id: LEDGER, financial_account_id: FIN, name: 'Main account', kind: 'bank', balance_minor: 130000, last_import_at: '2026-12-03T10:00:00Z' },
  ] },
  receivables: { total_minor: 30000, overdue_minor: 10000, documents: 3, overdue: 1 },
  vat: { period_id: PERIOD, start: '2026-10-01', end: '2026-12-31', status: 'open', payable_minor: 16700, deadline: '2027-01-31' },
  profit: { from: '2026-01-01', to: '2026-12-05', compare_from: '2025-01-01', compare_to: '2025-12-05',
    revenue_minor: 90000, result_minor: 40000, compare_revenue_minor: 70000, compare_result_minor: 30000 },
  attention: { posting_problems: 0, open_transactions: 4, draft_documents: 2, rule_payment_failed: 0, missing_roles: [] },
}

async function standIn(page: Page) {
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/financial-overview'),
    route => json(route, 200, { data: OVERVIEW, error: null }))
}

test.describe('Today page money', () => {
  test('cash, what customers owe, VAT and the result, with what the books need', async ({ page }) => {
    await standIn(page)
    await page.goto('/')

    const cash = page.getByRole('region', { name: 'Cash and bank' })
    await expect(cash.getByText('€1,300.00').first()).toBeVisible()
    await expect(cash.getByRole('link', { name: 'Main account' })).toHaveAttribute('href', `/bank/${FIN}`)

    const owed = page.getByRole('region', { name: 'Customers owe you' })
    await expect(owed.getByText('€300.00')).toBeVisible()
    await expect(owed.getByText(/1 overdue/)).toBeVisible()

    await expect(page.getByRole('region', { name: 'You owe suppliers' }).getByText('This figure could not be worked out just now.')).toBeVisible()

    const vat = page.getByRole('region', { name: 'VAT', exact: true })
    await expect(vat.getByText('€167.00')).toBeVisible()
    await expect(vat.getByRole('link', { name: 'Open the VAT return' })).toHaveAttribute('href', `/bookkeeping/vat/${PERIOD}`)

    await expect(page.getByRole('region', { name: 'Result this year' }).getByText('€400.00')).toBeVisible()

    const attention = page.getByRole('region', { name: 'Needs attention' })
    await expect(attention.getByText('4 bank transactions to match')).toBeVisible()
    await attention.getByRole('button', { name: 'Book documents' }).click()
    await expect(page).toHaveURL(/\/incoming\?show=draft$/)
  })

  test('the real API answers owners, refuses staff and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const before = await api<{ id: string }[]>(request, token, '/journal-entries', { method: 'GET' }).catch(() => [])
      const o = await api<{ today: string; ledger: boolean; unavailable: string[]; attention?: { draft_documents: number } }>(
        request, token, '/financial-overview', { method: 'GET' })
      expect(o.today).toMatch(/^\d{4}-\d{2}-\d{2}$/)
      expect(o.unavailable).toEqual([])
      expect(o.attention).toBeDefined()
      const after = await api<{ id: string }[]>(request, token, '/journal-entries', { method: 'GET' }).catch(() => [])
      expect(after.length).toBe(before.length)

      const staff = await request.fetch(`${API_BASE_URL}/financial-overview`, { headers: { Authorization: `Bearer ${mintToken('customer_user')}` } })
      expect(staff.status()).toBe(403)
      expect(await staff.text()).toContain('FINANCIAL_OVERVIEW_ADMIN_ONLY')
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
