import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Fixed assets. The local shop keeps no chart of accounts, and assets post
// for real, so the screens run against a stand-in: setting up the
// accounts, adding an asset, its schedule, recording its sale, and the
// asset register. The real backend is then asked, without writing
// anything, that its routes answer.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const COST = '22222222-2222-4222-8222-222222222201'
const DEP = '22222222-2222-4222-8222-222222222202'
const EXP = '22222222-2222-4222-8222-222222222203'
const RES = '22222222-2222-4222-8222-222222222204'
const BANK = '22222222-2222-4222-8222-222222222205'
const ASSET = '33333333-3333-4333-8333-333333333301'
const ENTRY = '44444444-4444-4444-8444-444444444401'
const ROLES = ['fixed_assets', 'accumulated_depreciation', 'depreciation', 'disposal_result']
const CHART = [
  { id: BANK, code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank' },
  { id: EXP, code: '4800', name: 'Depreciation', type: 'expenses', taxonomy: '', role: '' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

function van(extra: Record<string, unknown> = {}) {
  return {
    id: ASSET, name: 'Delivery van', description: '', asset_account_id: COST, depreciation_account_id: DEP, expense_account_id: EXP,
    purchase_date: '2026-03-15', cost_minor: 1000000, residual_minor: 100000, life_months: 36, start_month: '2026-04-01', monthly_minor: 25000,
    accumulated_minor: 25000, book_value_minor: 975000, created_at: '2026-03-16T08:00:00Z',
    schedule: [
      { month: '2026-04-01', amount_minor: 25000, written: true, accumulated_minor: 25000, entry_id: ENTRY },
      { month: '2026-05-01', amount_minor: 25000, written: false, accumulated_minor: 50000, entry_id: null },
    ],
    ...extra,
  }
}

async function standIn(page: Page, { complete = true } = {}) {
  const seen = { setup: null as unknown, created: null as unknown, disposed: null as unknown, exports: [] as string[] }
  let accounts = complete
    ? { ledger: true, complete: true, accounts: ROLES.map((role, i) => ({ role, account_id: [COST, DEP, EXP, RES][i], code: `0${200 + i}`, name: role })) }
    : { ledger: true, complete: false, accounts: ROLES.map(role => ({ role })) }
  let asset: Record<string, unknown> | null = null
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/fixed-asset/.test(url.pathname), async route => {
    const req = route.request()
    const url = new URL(req.url())
    const p = url.pathname
    if (p.endsWith('/fixed-asset-accounts') && req.method() === 'PUT') {
      seen.setup = req.postDataJSON()
      accounts = { ledger: true, complete: true, accounts: ROLES.map((role, i) => ({ role, account_id: [COST, DEP, EXP, RES][i], code: `0${200 + i}`, name: role })) }
      return json(route, 200, { data: accounts, error: null })
    }
    if (p.endsWith('/fixed-asset-accounts')) return json(route, 200, { data: accounts, error: null })
    if (p.endsWith('/fixed-asset-register/export')) {
      seen.exports.push(url.search)
      return route.fulfill({ status: 200, headers: { 'content-type': 'text/csv', 'content-disposition': 'attachment; filename="register.csv"', 'access-control-allow-origin': '*' }, body: 'x' })
    }
    if (p.endsWith('/fixed-asset-register')) {
      const a = { cost_start: 0, additions: 1000000, accumulated_start: 0, depreciation: 225000, disposed_cost: 0, disposed_accumulated: 0,
        cost_end: 1000000, accumulated_end: 225000, book_value_end: 775000 }
      return json(route, 200, { data: { from: '2026-01-01', to: '2026-12-31', totals: a, rows: [{ asset_id: ASSET, name: 'Delivery van', purchase_date: '2026-03-15', ...a }] }, error: null })
    }
    if (p.endsWith('/fixed-assets') && req.method() === 'POST') {
      seen.created = req.postDataJSON()
      asset = van()
      return json(route, 201, { data: asset, error: null })
    }
    if (p.endsWith('/fixed-assets')) return json(route, 200, { data: asset ? [asset] : [], error: null })
    if (p.endsWith('/dispose')) {
      seen.disposed = req.postDataJSON()
      asset = van({ disposed_on: '2026-10-15', proceeds_minor: 900000, proceeds_account_id: BANK, result_minor: 50000 })
      return json(route, 200, { data: asset, error: null })
    }
    return json(route, 200, { data: asset, error: null })
  })
  return seen
}

test.describe('fixed assets', () => {
  test('without its accounts, the page points to the bookkeeping settings', async ({ page }) => {
    await standIn(page, { complete: false })
    await page.goto('/assets')
    await expect(page.getByTestId('asset-accounts-missing').getByRole('link', { name: 'Set them up in Bookkeeping settings.' }))
      .toHaveAttribute('href', '/settings/bookkeeping')
    await expect(page.getByRole('button', { name: 'New asset' })).toHaveCount(0)
  })

  test('add an asset, read its schedule, sell it, and read the register', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const seen = await standIn(page)
    await page.goto('/assets')

    await page.getByRole('button', { name: 'New asset' }).click()
    await page.getByLabel('Name').fill('Delivery van')
    await page.getByLabel('Bought on').fill('2026-03-15')
    await page.getByLabel('Cost (excl. VAT)').fill('10000')
    await page.getByLabel('Residual value').fill('1000')
    await page.getByLabel('Useful life (months)').fill('36')
    const start = page.getByRole('group', { name: 'First month written off' })
    await start.getByRole('combobox', { name: 'Year' }).selectOption('2026')
    await start.getByRole('combobox', { name: 'Month' }).selectOption('04')
    await expect(page.getByTestId('asset-monthly')).toContainText('250.00 a month')
    await page.screenshot({ path: 'e2e-screenshots/fixed-asset-new.png', fullPage: true })
    await page.getByRole('button', { name: 'Add asset' }).click()
    expect(seen.created).toMatchObject({ name: 'Delivery van', purchase_date: '2026-03-15', cost_minor: 1000000, residual_minor: 100000,
      life_months: 36, start_month: '2026-04-01' })

    const schedule = page.getByTestId('asset-schedule')
    await expect(schedule.getByRole('link', { name: 'Posted' })).toHaveAttribute('href', `/bookkeeping/entries/${ENTRY}`)
    await page.screenshot({ path: 'e2e-screenshots/fixed-asset-page.png', fullPage: true })

    await page.getByRole('button', { name: 'Sold or scrapped' }).click()
    const dialog = page.getByRole('form', { name: 'Asset sold or scrapped' })
    await dialog.getByLabel('Gone on').fill('2026-10-15')
    await dialog.getByLabel('Sold for (0 when scrapped)').fill('9000')
    await dialog.getByRole('combobox', { name: 'Proceeds booked on' }).selectOption(BANK)
    await dialog.getByRole('button', { name: 'Sold or scrapped' }).click()
    await expect(page.getByTestId('asset-result')).toContainText('Gain')
    expect(seen.disposed).toEqual({ disposed_on: '2026-10-15', proceeds_minor: 900000, proceeds_account_id: BANK })

    await page.goto('/reports/asset-register')
    await expect(page.getByTestId('register-total')).toContainText('7,750.00')
    await page.getByRole('button', { name: 'CSV' }).click()
    await expect.poll(() => seen.exports.at(-1)).toContain('format=csv')
    await page.screenshot({ path: 'e2e-screenshots/fixed-asset-register.png', fullPage: true })
  })

  test('the real fixed assets API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const reader = mintToken('customer_user')
      const acc = await api<{ accounts: { role: string }[] }>(request, reader, '/fixed-asset-accounts', { method: 'GET' })
      expect(acc.accounts.map(a => a.role)).toEqual(ROLES)
      const list = await api<unknown[]>(request, reader, '/fixed-assets?status=all', { method: 'GET' })
      expect(Array.isArray(list)).toBe(true)
      const reg = await api<{ rows: unknown[] }>(request, reader, '/fixed-asset-register?from=2026-01-01&to=2026-12-31', { method: 'GET' })
      expect(Array.isArray(reg.rows)).toBe(true)
      const csv = await request.fetch(`${API_BASE_URL}/fixed-asset-register/export?from=2026-01-01&to=2026-12-31&format=csv&lang=en`,
        { headers: { Authorization: `Bearer ${reader}` } })
      expect(csv.status()).toBe(200)
      expect(await csv.text()).toContain('Fixed asset register')
      const denied = await request.fetch(`${API_BASE_URL}/fixed-asset-accounts`, { method: 'PUT', data: { fixed_assets: null, accumulated_depreciation: null, depreciation: null, disposal_result: null }, headers: { Authorization: `Bearer ${reader}` } })
      expect(denied.status()).toBe(403)
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
