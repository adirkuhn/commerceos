import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Bookkeeping > Moneybird import: invoice totals (#301). The
// local shop keeps no chart and no Moneybird import, and Moneybird is never
// called: the screen runs against a stand-in holding one made-up invoice
// imported as 5.44 that Moneybird charged 5.45 and that was paid 5.45. The
// real backend is then asked, without changing anything, that it refuses
// staff, an empty apply and an invoice it did not import.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const INVOICE = '66666666-6666-4666-8666-666666666601'
const CHART = [
  { id: '11111111-1111-4111-8111-111111111101', code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: '', role: 'debtors' },
  { id: '11111111-1111-4111-8111-111111111103', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

function offByACent(applied: boolean) {
  return {
    invoice_id: INVOICE, number: 'MB-0001', currency: 'EUR', status: 'correct',
    before_gross_minor: applied ? 545 : 544, before_net_minor: applied ? 500 : 499, before_vat_minor: 45,
    right_gross_minor: 545, right_net_minor: 500, right_vat_minor: 45, difference_minor: applied ? 0 : 1,
    net_difference_minor: applied ? 0 : 1, vat_difference_minor: 0, paid_minor: 545,
    state: applied ? 'paid' : 'refund_due', state_after: 'paid', balance_after_minor: 0, vat_rates: [900], applied, error: '',
  }
}

async function standIn(page: Page) {
  const state = { corrected: false, applied: [] as string[][], checks: 0 }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && /\/(ledger-accounts|ledger-roles|periods|oss|stock-books|moneybird-import\/invoice-totals)/.test(url.pathname), async route => {
    const req = route.request()
    const p = new URL(req.url()).pathname
    if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
    if (p.endsWith('/ledger-accounts')) return json(route, 200, { data: CHART, error: null })
    if (p.endsWith('/ledger-roles')) return json(route, 200, { data: [], error: null })
    if (p.endsWith('/periods')) {
      return json(route, 200, { data: { years: [], vat_periods: [], vat_frequency: 'quarter', fiscal_year_start_month: 1, books_from: null, lock: {} }, error: null })
    }
    if (p.endsWith('/oss')) return json(route, 200, { data: { registered: false }, error: null })
    if (p.endsWith('/stock-books')) return json(route, 200, { data: { ledger: true, enabled: false, from: null, accounts: [] }, error: null })
    if (p.endsWith('/invoice-totals/apply')) {
      state.applied.push((req.postDataJSON() as { invoice_ids: string[] }).invoice_ids)
      state.corrected = true
      return json(route, 200, { data: { connected: true, checked: 1, total: 1, next_cursor: '', cases: [offByACent(true)] }, error: null })
    }
    if (p.endsWith('/invoice-totals')) {
      state.checks++
      return json(route, 200, { data: { connected: true, checked: 1, total: 1, next_cursor: '', cases: state.corrected ? [] : [offByACent(false)] }, error: null })
    }
    return json(route, 200, { data: null, error: null })
  })
  return state
}

test.describe('Moneybird import: invoice totals', () => {
  test('lists the invoice a cent off, corrects it to paid, and a second check lists nothing', async ({ page }) => {
    const state = await standIn(page)
    await page.goto('/settings/bookkeeping')
    const panel = page.getByTestId('imported-invoice-totals')
    await expect(panel.getByRole('heading', { name: 'Moneybird import: invoice totals' })).toBeVisible()

    await panel.getByRole('button', { name: 'Check imported invoices' }).click()
    await expect(panel.getByRole('status')).toHaveText('1 of 1 imported invoices differs, or may differ, from Moneybird.')
    const row = panel.getByRole('row', { name: /MB-0001/ })
    await expect(row).toContainText('Will be corrected')
    await expect(row).toContainText('paid too much')
    await expect(row.getByRole('link', { name: 'MB-0001' })).toHaveAttribute('href', `/invoices/${INVOICE}`)
    await page.screenshot({ path: 'e2e-screenshots/moneybird-invoice-totals.png', fullPage: true })

    await panel.getByRole('button', { name: 'Correct 1 invoice' }).click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('nothing is sent')
    await dialog.getByRole('button', { name: 'Correct 1 invoice' }).click()
    await expect(panel.getByRole('status')).toHaveText('1 invoice corrected.')
    await expect(row).toContainText('Corrected to')
    await expect(row).toContainText('paid')
    expect(state.applied).toEqual([[INVOICE]])

    await panel.getByRole('button', { name: 'Check imported invoices' }).click()
    await expect(panel.getByRole('status')).toHaveText('None of the 1 imported invoices differs from Moneybird.')
    await expect(panel.getByRole('row')).toHaveCount(0)
    expect(state.checks).toBe(2)
  })

  test('the real API refuses staff, an empty apply and an invoice it did not import', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const staff = await request.fetch(`${API_BASE_URL}/moneybird-import/invoice-totals`, { headers: { Authorization: `Bearer ${mintToken('customer_user')}` } })
      expect(staff.status()).toBe(403)
      const empty = await request.fetch(`${API_BASE_URL}/moneybird-import/invoice-totals/apply`, {
        method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { invoice_ids: [] } })
      // The contract (minItems: 1) refuses it before the handler.
      expect(empty.status()).toBe(400)
      expect(await empty.text()).toContain('VALIDATION_ERROR')
      const notImported = await request.fetch(`${API_BASE_URL}/moneybird-import/invoice-totals/${INVOICE}/typed-total`, {
        method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { gross_minor: 545 } })
      expect(notImported.status()).toBe(404)
      expect(await notImported.text()).toContain('MONEYBIRD_IMPORT_INVOICE_NOT_IMPORTED')
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
