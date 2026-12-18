import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Bookkeeping: the account each use goes to, the month the
// financial year starts in, the VAT return frequency, OSS registration and
// the fixed asset accounts. The local shop keeps no chart of accounts, and
// changing these lays the books out again, so the screen runs against a
// stand-in. The real backend is then asked, without changing anything,
// that its routes answer and refuse what they should.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const DEB = '11111111-1111-4111-8111-111111111101'
const DEB2 = '11111111-1111-4111-8111-111111111102'
const SALES = '11111111-1111-4111-8111-111111111103'
const CHART = [
  { id: DEB, code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: '', role: 'debtors' },
  { id: DEB2, code: '1310', name: 'Other receivables', type: 'current_assets', taxonomy: '', role: '' },
  { id: SALES, code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

async function standIn(page: Page) {
  const seen = { role: null as unknown, month: 0, frequency: '', registered: false, assets: null as unknown, books: null as unknown }
  const state = { debtors: DEB, month: 1, frequency: 'quarter', assetsDone: false, books: undefined as string | undefined }
  const roles = () => [
    { role: 'debtors', group: 'core', profit_and_loss: false, account: CHART.find(a => a.id === state.debtors), in_use: false },
    { role: 'sales', group: 'core', profit_and_loss: true, account: { id: SALES, code: '8000', name: 'Sales' }, in_use: true },
    { role: 'suspense', group: 'core', profit_and_loss: false, account: null, in_use: false },
    { role: 'depreciation', group: 'assets', profit_and_loss: true,
      account: state.assetsDone ? { id: '11111111-1111-4111-8111-111111111109', code: '4800', name: 'Depreciation' } : null, in_use: false },
  ].map(r => ({ ...r, account: r.account ? { id: r.account.id, code: r.account.code, name: r.account.name } : null }))
  const periods = () => ({ years: [], vat_periods: [], vat_frequency: state.frequency, fiscal_year_start_month: state.month, books_from: state.books, lock: {} })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && /\/(ledger-accounts|ledger-roles|periods|fiscal-year-start|books-start|vat-frequency|oss|stock-books|fixed-asset-accounts)/.test(url.pathname), async route => {
    const req = route.request()
    const p = new URL(req.url()).pathname
    if (p.endsWith('/ledger-accounts')) return json(route, 200, { data: CHART, error: null })
    if (p.endsWith('/ledger-roles')) return json(route, 200, { data: roles(), error: null })
    if (p.endsWith('/ledger-roles/debtors')) {
      seen.role = req.postDataJSON()
      state.debtors = (seen.role as { account_id: string }).account_id
      return json(route, 200, { data: roles()[0], error: null })
    }
    if (p.endsWith('/fiscal-year-start')) {
      state.month = seen.month = (req.postDataJSON() as { month: number }).month
      return json(route, 200, { data: periods(), error: null })
    }
    if (p.endsWith('/books-start/preview')) {
      const early = (new URL(req.url()).searchParams.get('from') ?? '') < '2026-01-01'
      return json(route, 200, { data: { entries: 12, vat_periods_filed_elsewhere: 0, own_entries: early ? 2 : 0, blockers: early ? ['own_entries'] : [] }, error: null })
    }
    if (p.endsWith('/books-start')) {
      seen.books = req.postDataJSON()
      state.books = (seen.books as { from: string }).from
      return json(route, 200, { data: periods(), error: null })
    }
    if (p.endsWith('/vat-frequency')) {
      state.frequency = seen.frequency = (req.postDataJSON() as { frequency: string }).frequency
      return json(route, 200, { data: periods(), error: null })
    }
    if (p.endsWith('/periods')) return json(route, 200, { data: periods(), error: null })
    if (p.endsWith('/oss/registration')) {
      seen.registered = (req.postDataJSON() as { registered: boolean }).registered
      return json(route, 200, { data: { registered: seen.registered }, error: null })
    }
    if (p.endsWith('/oss')) return json(route, 200, { data: { registered: false }, error: null })
    if (p.endsWith('/stock-books')) return json(route, 200, { data: { ledger: true, enabled: false, from: null, accounts: [] }, error: null })
    if (p.endsWith('/fixed-asset-accounts') && req.method() === 'PUT') {
      seen.assets = req.postDataJSON()
      state.assetsDone = true
      return json(route, 200, { data: { ledger: true, complete: true, accounts: [] }, error: null })
    }
    return json(route, 200, { data: null, error: null })
  })
  return seen
}

test.describe('bookkeeping settings', () => {
  test('moves a use, sets the year start, VAT frequency and OSS, and adds the asset accounts', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/bookkeeping')
    await expect(page.getByRole('heading', { name: 'Bookkeeping', level: 2 })).toBeVisible()
    await expect(page.getByText('2 uses have no account yet.')).toBeVisible()
    await expect(page.getByTestId('ledger-role-suspense')).toContainText('No account')
    await expect(page.getByTestId('ledger-role-sales')).toContainText('Has entries made by hand or brought in, so it stays on this account.')

    const debtors = page.getByTestId('ledger-role-debtors')
    await debtors.getByRole('combobox').selectOption(DEB2)
    await debtors.getByRole('button', { name: 'Use this account' }).click()
    await expect(debtors).toContainText('1310 Other receivables')
    expect(seen.role).toEqual({ account_id: DEB2 })

    await page.getByLabel('Financial year starts in').selectOption('7')
    await expect(page.getByRole('status')).toContainText('saved')
    expect(seen.month).toBe(7)
    await page.getByLabel('VAT return').selectOption('month')
    await expect.poll(() => seen.frequency).toBe('month')
    // Saved first, then shown ticked.
    await page.getByLabel('Registered for the one-stop shop (OSS)').click()
    await expect(page.getByLabel('Registered for the one-stop shop (OSS)')).toBeChecked()
    expect(seen.registered).toBe(true)

    await page.getByRole('button', { name: 'Add the fixed asset accounts' }).click()
    await expect(page.getByText('1 use has no account yet.')).toBeVisible()
    expect(seen.assets).toEqual({ fixed_assets: null, accumulated_depreciation: null, depreciation: null, disposal_result: null })
    await page.screenshot({ path: 'e2e-screenshots/bookkeeping-settings.png', fullPage: true })
  })

  test('sets the day the books start after showing what goes', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/bookkeeping')
    const panel = page.getByTestId('books-start')
    await panel.getByRole('combobox', { name: 'Month' }).selectOption('01')
    await panel.getByRole('combobox', { name: 'Year' }).selectOption('2025')
    await panel.getByRole('button', { name: 'Set start date' }).click()
    await expect(panel.getByRole('alert')).toContainText('There are 2 entries made by hand')
    expect(seen.books).toBeNull()

    await panel.getByRole('combobox', { name: 'Month' }).selectOption('01')
    await panel.getByRole('combobox', { name: 'Year' }).selectOption('2026')
    await panel.getByRole('button', { name: 'Set start date' }).click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('12 bookings of older documents will be removed for good')
    await page.screenshot({ path: 'e2e-screenshots/books-start.png' })
    await dialog.getByRole('button', { name: 'Set start date' }).click()
    await expect(panel.getByRole('status')).toContainText('Saved')
    expect(seen.books).toEqual({ from: '2026-01-01' })
    await expect(panel.getByRole('button', { name: 'Remove start date' })).toBeVisible()
  })

  test('the real API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const before = await api<{ fiscal_year_start_month: number }>(request, token, '/periods', { method: 'GET' })
      const roles = await api<unknown[]>(request, token, '/ledger-roles', { method: 'GET' })
      expect(Array.isArray(roles)).toBe(true)

      const put = (path: string, data: unknown, as = token) =>
        request.fetch(`${API_BASE_URL}${path}`, { method: 'PUT', headers: { Authorization: `Bearer ${as}`, 'content-type': 'application/json' }, data })
      const month = await put('/fiscal-year-start', { month: 13 })
      expect(month.status()).toBe(422)
      expect((await month.json()).error.code).toBe('FISCAL_YEAR_START_INVALID')
      const role = await put('/ledger-roles/nonsense', { account_id: DEB })
      expect([404, 409]).toContain(role.status())
      expect(['LEDGER_ROLE_UNKNOWN', 'CHART_NOT_SET_UP']).toContain((await role.json()).error.code)
      expect((await put('/fiscal-year-start', { month: 7 }, mintToken('customer_user'))).status()).toBe(403)

      const after = await api<{ fiscal_year_start_month: number }>(request, token, '/periods', { method: 'GET' })
      expect(after.fiscal_year_start_month).toBe(before.fiscal_year_start_month)
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
