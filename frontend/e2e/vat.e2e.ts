import { randomUUID } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// VAT returns, the EU sales listing and the one-stop shop. Filing locks a
// period for good and the local shop keeps no chart of accounts, so the
// screens run against a stand-in: a return to file, a filed one with a
// correction, an ICP listing and an OSS quarter. The real backend is
// asked, without writing anything, that its VAT routes are there.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const CHART = [{ id: 'e2e-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' }]
const Q1 = '11111111-1111-4111-8111-111111111111'
const Q2 = '22222222-2222-4222-8222-222222222222'
const BOXES = ['1a', '1b', '1c', '1d', '1e', '2a', '3a', '3b', '3c', '4a', '4b', '5b']

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const boxes = (vat1a: number, reclaim: number) => ({
  boxes: BOXES.map(box => ({ box, turnover: box === '1a' ? vat1a * 100 / 21 : box === '3b' ? 500 : 0, vat: box === '1a' ? vat1a : box === '5b' ? reclaim : 0 })),
  owed: vat1a, reclaim, payable: vat1a - reclaim,
})

async function standIn(page: Page) {
  const state = { filed: [] as string[], corrected: false, registered: false, ossFiled: false }
  const ret = (id: string) => {
    const q1 = id === Q1
    const filed = q1 || state.filed.includes(id)
    return {
      period: q1 ? { id, start_date: '2026-01-01', end_date: '2026-03-31' } : { id, start_date: '2026-04-01', end_date: '2026-06-30' },
      status: filed ? 'filed' : 'due',
      boxes: q1 ? boxes(210, 43) : boxes(420, 0),
      ...(filed ? { filed_at: '2026-04-20T09:00:00Z' } : {}),
      // The list only flags the change; the correction is on the return's own page.
      changed_since_filed: q1 && !state.corrected,
      ...(q1 && !state.corrected ? { correction: { boxes: boxes(2100, 0), entries: 2, needs_suppletie: true } } : {}),
      now: q1 ? boxes(210, 43) : boxes(420, 0), can_file: !filed, corrections: q1 && state.corrected
        ? [{ id: 'c1', filed_at: '2026-07-02T09:00:00Z', boxes: boxes(2100, 0) }] : [],
    }
  }
  const oss = () => ({
    home: 'NL', registered: state.registered, active: state.registered, threshold_minor: 1_000_000,
    this_year: { year: 2026, sales_minor: 850_000, status: 'near' }, last_year: { year: 2025, sales_minor: 0, status: 'below' },
    rates: [{ id: 'r-de', country: 'DE', name: 'DE 19%', tier: 'standard', rate_basis_points: 1900 }],
    quarters: [{ start_date: '2026-04-01', end_date: '2026-06-30', over: true, lines: [{ country: 'DE', rate_basis_points: 1900, base_minor: 10000, vat_minor: 1900 }],
      vat_minor: 1900, ...(state.ossFiled ? { filed_at: '2026-07-10T09:00:00Z' } : {}) }],
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(vat-returns|oss|posting-)/.test(url.pathname), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path.endsWith('/vat-returns')) return json(route, 200, { data: [ret(Q2), ret(Q1)], error: null })
    if (path.endsWith('/icp')) {
      return json(route, 200, { data: { period: ret(Q1).period, lines: [{ country: 'DE', vat_number: 'DE123456789', goods: 500, services: 0 }], missing: [] }, error: null })
    }
    if (path.includes('/boxes/')) {
      return json(route, 200, { data: [{ entry_id: 'e1', entry_date: '2026-04-02', description: '2026-0001', account_code: '8000', account_name: 'Sales',
        vat_code_name: '21% VAT', side: 'base', amount_minor: -100000 }], meta: { total: 1, cancelled: 2, page: 1, per_page: 50 }, error: null })
    }
    if (path.endsWith(`${Q2}/file`)) { state.filed.push(Q2); return json(route, 200, { data: ret(Q2), error: null }) }
    if (path.endsWith(`${Q1}/correction`)) { state.corrected = true; return json(route, 200, { data: ret(Q1), error: null }) }
    if (path.endsWith(Q1)) return json(route, 200, { data: ret(Q1), error: null })
    if (path.endsWith(Q2)) return json(route, 200, { data: ret(Q2), error: null })
    if (path.endsWith('/oss/registration')) { state.registered = (req.postDataJSON() as { registered: boolean }).registered; return json(route, 200, { data: oss(), error: null }) }
    if (path.endsWith('/oss/returns/2026-04-01/file')) { state.ossFiled = true; return json(route, 200, { data: oss().quarters[0], error: null }) }
    if (path.endsWith('/oss')) return json(route, 200, { data: oss(), error: null })
    if (path.endsWith('/posting-status')) return json(route, 200, { data: { ledger: true, problems: 0 }, error: null })
    if (path.endsWith('/posting-problems')) return json(route, 200, { data: [], error: null })
    return json(route, 200, { data: null, error: null })
  })
  return state
}

test.describe('vat returns', () => {
  test('files a return, files a correction, lists ICP and runs OSS', async ({ page }) => {
    test.slow()
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const state = await standIn(page)
    await page.goto('/bookkeeping/vat')
    await expect(page.getByRole('heading', { level: 1, name: 'VAT returns' })).toBeVisible()
    await expect(page.getByText('Changed since filing')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/vat-returns.png', fullPage: true })

    await page.getByRole('table').getByRole('row').nth(1).click()
    await expect(page.getByText('Sales taxed at the standard rate')).toBeVisible()
    await page.getByRole('link', { name: /Sales taxed at the standard rate/ }).click()
    await expect(page).toHaveURL(new RegExp(`/bookkeeping/vat/${Q2}/boxes/1a$`))
    await expect(page.getByRole('button', { name: '2026-0001' })).toBeVisible()
    await page.getByRole('checkbox', { name: 'Show 2 cancelled records' }).click()
    await expect(page).toHaveURL(/cancelled=true/)
    await page.screenshot({ path: 'e2e-screenshots/vat-box-records.png', fullPage: true })
    await page.getByRole('link', { name: /VAT return$/ }).click()
    await page.getByRole('button', { name: 'Mark as filed' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Mark as filed' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(state.filed).toEqual([Q2])

    await page.goto(`/bookkeeping/vat/${Q1}`)
    await expect(page.getByText(/2 bookings dated in later, open periods/)).toBeVisible()
    await expect(page.getByText(/file a supplementary return \(suppletie\)/)).toBeVisible()
    await expect(page.getByRole('region', { name: 'EU sales listing (ICP)' }).getByText('DE123456789')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/vat-return.png', fullPage: true })
    await page.getByRole('button', { name: 'Mark correction as filed' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Mark correction as filed' }).click()
    await expect(page.getByText('Filed corrections')).toBeVisible()
    expect(state.corrected).toBe(true)

    await page.getByRole('button', { name: 'One-stop shop (OSS)' }).click()
    await expect(page.getByText(/Nearing the €10,000 threshold/)).toBeVisible()
    await expect(page.getByText('Not registered for the one-stop shop (OSS).')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Change in Bookkeeping settings.' })).toHaveAttribute('href', '/settings/bookkeeping')
    const quarters = page.getByRole('region', { name: 'Quarterly OSS returns' })
    await quarters.getByRole('button', { name: 'Mark as filed' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Mark as filed' }).click()
    await expect(quarters.getByText(/Filed on/)).toBeVisible()
    expect(state).toMatchObject({ ossFiled: true })
    await page.screenshot({ path: 'e2e-screenshots/vat-oss.png', fullPage: true })
  })

  test('the real VAT API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const list = await api<unknown[]>(request, token, '/vat-returns', { method: 'GET' })
      expect(Array.isArray(list)).toBe(true)
      for (const path of [`/vat-returns/${randomUUID()}/file`, `/vat-returns/${randomUUID()}/correction`]) {
        const res = await request.fetch(`${API_BASE_URL}${path}`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
        expect(res.status()).toBe(404)
        expect((await res.json()).error.code).toBe('VAT_PERIOD_NOT_FOUND')
      }
      const reader = await request.fetch(`${API_BASE_URL}/vat-returns/${randomUUID()}/file`, {
        method: 'POST', headers: { Authorization: `Bearer ${mintToken('customer_user')}` },
      })
      expect(reader.status()).toBe(403)
      const notQuarter = await request.fetch(`${API_BASE_URL}/oss/returns/2026-02-01/file`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
      expect(notQuarter.status()).toBe(422)
      expect((await notQuarter.json()).error.code).toBe('OSS_INVALID_QUARTER')
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
