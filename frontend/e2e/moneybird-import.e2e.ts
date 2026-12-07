import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Import from Moneybird. Moneybird is never called: the import
// API runs against a stand-in that answers like a token reading one
// administration; the real backend is then asked, without starting an
// import, that it refuses a missing token and staff.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const KINDS = ['ledger_accounts', 'tax_rates', 'sales_invoices', 'purchase_invoices', 'receipts', 'contacts',
  'financial_accounts', 'financial_mutations', 'assets', 'originals']

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

function job(state: string, step: number) {
  return {
    id: '44444444-4444-4444-8444-444444444444', administration_id: '100', administration_name: 'Example Shop B.V.', state, step,
    steps: KINDS.map((kind, i) => ({ kind, total: i <= step ? 3 : 0, done: i < step ? 3 : i === step ? 1 : 0, failed: i === 1 ? 1 : 0 })),
    failures: 0, last_error: '', next_run_at: '2026-12-05T10:00:00Z', created_at: '2026-12-05T09:00:00Z', finished_at: null,
    problems: [{ step: 'tax_rates', source_id: '23', message: 'the shop has no VAT code with this rate; add one and resume', at: '2026-12-05T09:01:00Z' }],
    problem_count: 1,
    summary: { merged: 2, created: 4, to_review: 1 },
    reviews: [{
      kind: 'customer', source_id: '30', candidate_id: '55555555-5555-4555-8555-555555555555', decision: null, created_at: '2026-12-05T09:01:00Z',
      contact: { name: 'Example Bakery B.V.', email: '', phone: '', vat_number: '', kvk_number: '', street: 'Voorbeeldstraat 1', postal_code: '1000 AA', city: 'Amsterdam', country: 'NL' },
      candidate: { name: 'Example Bakery BV', email: 'info@example.com', phone: '', vat_number: '', kvk_number: '', street: '', postal_code: '', city: 'Amsterdam', country: '' },
    }],
    review_count: 1,
  }
}

async function standIn(page: Page) {
  const state = { started: false, cancelled: false, saved: false, tokens: [] as string[], decisions: [] as string[] }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes('/moneybird-import'), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
    if (path.endsWith('/setup')) {
      return json(route, 200, { data: { token_saved: state.saved, token_set_at: state.saved ? '2026-12-07T09:00:00Z' : null, chart_from_moneybird: true }, error: null })
    }
    if (path.endsWith('/administrations')) {
      state.tokens.push(req.postDataJSON().token)
      state.saved = state.saved || req.postDataJSON().token.trim() !== ''
      return json(route, 200, { data: [{ id: '100', name: 'Example Shop B.V.', country: 'NL', currency: 'EUR' }], error: null })
    }
    if (path.endsWith('/decision')) {
      state.decisions.push(`${path.split('/reviews/')[1]}:${req.postDataJSON().decision}`)
      return json(route, 200, { data: { ...job('running', 2).reviews[0], decision: req.postDataJSON().decision }, error: null })
    }
    if (path.endsWith('/cancel')) {
      state.cancelled = true
      return json(route, 200, { data: job('cancelled', 2), error: null })
    }
    if (req.method() === 'POST') {
      state.started = true
      state.tokens.push(req.postDataJSON().token)
      return json(route, 201, { data: job('queued', 0), error: null })
    }
    if (state.cancelled) return json(route, 200, { data: job('cancelled', 2), error: null })
    if (state.started) return json(route, 200, { data: job('running', 2), error: null })
    return json(route, 404, { data: null, error: { code: 'MONEYBIRD_IMPORT_NOT_FOUND', message: 'none' } })
  })
  return state
}

test.describe('Import from Moneybird', () => {
  test('the owner picks an administration, watches the steps and stops the import', async ({ page }) => {
    const state = await standIn(page)
    await page.goto('/settings/moneybird-import')

    await expect(page.getByRole('heading', { name: 'Import from Moneybird' })).toBeVisible()
    await expect(page.getByText(/not affiliated with Moneybird/)).toBeVisible()
    await expect(page.getByTestId('mb-chart')).toContainText('set up from Moneybird')
    await page.getByLabel('Moneybird API token').fill('placeholder-token')
    await page.getByRole('button', { name: 'Find administrations' }).click()
    await expect(page.getByLabel('Administration')).toHaveValue('100')
    await expect(page.getByTestId('mb-token-saved')).toBeVisible()
    await page.getByRole('button', { name: 'Start import' }).click()

    const steps = page.getByRole('list', { name: 'Steps' })
    await expect(steps.getByText('1 of 3')).toBeVisible()
    await expect(page.getByRole('progressbar', { name: 'Import progress' })).toBeVisible()
    await expect(page.getByText('1 record needs a look')).toBeVisible()
    await expect(page.getByLabel('Moneybird API token')).toHaveCount(0)
    expect(state.tokens).toEqual(['placeholder-token', ''], 'the start uses the token saved by then')
    await expect(page.getByText('Contacts: 2 merged into records here, 4 added, 1 to review')).toBeVisible()
    const held = page.getByRole('listitem', { name: 'Example Bakery B.V.' })
    await expect(held.getByText('Customer here')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/moneybird-import.png', fullPage: true })
    await held.getByRole('button', { name: 'Merge into Example Bakery BV' }).click()
    await expect.poll(() => state.decisions).toEqual(['customer/30/decision:merge'])

    await page.getByRole('button', { name: 'Stop import' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Stop import' }).click()
    await expect(page.getByRole('form', { name: 'Go on with the import' })).toBeVisible()
    expect(state.cancelled).toBe(true)
  })

  test('the real API refuses a missing token and staff, and starts nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const before = await request.fetch(`${API_BASE_URL}/moneybird-import`, { headers: { Authorization: `Bearer ${token}` } })
      // A blank token falls back to the saved one: only asked when none is
      // saved, so Moneybird itself is never called.
      const setup = await api<{ token_saved: boolean }>(request, token, '/moneybird-import/setup', { method: 'GET' })
      if (!setup.token_saved) {
        const empty = await request.fetch(`${API_BASE_URL}/moneybird-import/administrations`, {
          method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { token: '  ' } })
        expect(empty.status()).toBe(422)
        expect(await empty.text()).toContain('MONEYBIRD_IMPORT_TOKEN_REQUIRED')
      }
      const blank = await request.fetch(`${API_BASE_URL}/moneybird-import/token`, {
        method: 'PUT', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { token: '  ' } })
      expect(blank.status()).toBe(422)
      expect(await blank.text()).toContain('MONEYBIRD_IMPORT_TOKEN_REQUIRED')
      const staffSave = await request.fetch(`${API_BASE_URL}/moneybird-import/token`, {
        method: 'PUT', headers: { Authorization: `Bearer ${mintToken('customer_admin')}`, 'Content-Type': 'application/json' }, data: { token: 'x' } })
      expect(staffSave.status()).toBe(403)

      const staff = await request.fetch(`${API_BASE_URL}/moneybird-import`, { headers: { Authorization: `Bearer ${mintToken('customer_user')}` } })
      expect(staff.status()).toBe(403)

      const after = await request.fetch(`${API_BASE_URL}/moneybird-import`, { headers: { Authorization: `Bearer ${token}` } })
      expect(after.status()).toBe(before.status())
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
