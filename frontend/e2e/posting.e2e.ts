import { randomUUID } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Documents post to the journal by themselves. The local shop keeps no
// chart of accounts and posting is for good, so the screens run against a
// stand-in: an automatic entry from a sales invoice, a document that could
// not be posted, and the catch-up. The real backend is asked, without
// writing anything, that its posting routes are there and say no books
// are kept.
type Mod = { id: string; enabled: boolean }

const API_ORIGIN = new URL(API_BASE_URL).origin
const CHART = [
  { id: 'e2e-debtors', code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: '', role: 'debtors' },
  { id: 'e2e-vat', code: '1700', name: 'VAT to pay', type: 'current_liabilities', taxonomy: '', role: 'vat_payable' },
  { id: 'e2e-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]
const INVOICE_ID = randomUUID()
const ENTRY = {
  id: randomUUID(), kind: 'auto', entry_date: '2026-05-04', description: '2026-0001 (e2e)',
  source: { type: 'sales_invoice', id: INVOICE_ID, version: 1, parent_id: null },
  reverses_entry_id: null, reversed_by_entry_id: null, total_minor: 12100, created_at: '2026-05-04T09:00:00Z',
  lines: [
    { id: 'l1', position: 0, ledger_account_id: 'e2e-debtors', debit_minor: 12100, credit_minor: 0, description: '', vat_code_id: null, customer_id: null, supplier_id: null },
    { id: 'l2', position: 1, ledger_account_id: 'e2e-sales', debit_minor: 0, credit_minor: 10000, description: '', vat_code_id: 'v', customer_id: null, supplier_id: null },
    { id: 'l3', position: 2, ledger_account_id: 'e2e-vat', debit_minor: 0, credit_minor: 2100, description: '', vat_code_id: 'v', customer_id: null, supplier_id: null },
  ],
}

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

async function standIn(page: Page) {
  const state = { problems: 1, catchUps: 0, fullCatchUps: 0, retries: 0 }
  const problem = () => ({
    id: 'p-e2e', source_type: 'bank_transaction', source_id: randomUUID(), parent_id: randomUUID(), label: 'Jan Voorbeeld',
    code: 'POSTING_ACCOUNT_WITHOUT_LEDGER', attempts: 2 + state.retries, first_seen_at: '2026-05-04T09:00:00Z', last_seen_at: '2026-05-06T09:00:00Z',
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(journal-entries|posting-|trial-balance|opening-balance)/.test(url.pathname), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path.endsWith('/posting-status')) {
      return json(route, 200, { data: { ledger: true, problems: state.problems }, error: null })
    }
    if (path.endsWith('/posting-problems')) return json(route, 200, { data: state.problems ? [problem()] : [], error: null })
    if (path.endsWith('/retry')) {
      state.retries++
      if (state.retries >= 2) state.problems = 0
      return json(route, 200, { data: state.problems ? problem() : null, error: null })
    }
    if (path.endsWith('/posting-catch-up')) {
      state.catchUps++
      if (new URL(route.request().url()).searchParams.get('full') === 'true') state.fullCatchUps++
      return route.fulfill({ status: 202, headers: { 'access-control-allow-origin': '*' }, body: '' })
    }
    if (path.endsWith('/journal-entries')) return json(route, 200, { data: [ENTRY], meta: { total: 1, page: 1, per_page: 50 }, error: null })
    if (path.endsWith(`/journal-entries/${ENTRY.id}`)) return json(route, 200, { data: ENTRY, error: null })
    return json(route, 200, { data: null, error: null })
  })
  return state
}

test.describe('posting', () => {
  test('documents post by themselves; what could not is listed to fix and try again', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const state = await standIn(page)
    await page.goto('/bookkeeping/journal')
    await expect(page.getByRole('heading', { level: 1, name: 'Journal' })).toBeVisible()

    const attention = page.getByRole('region', { name: 'Needs attention' })
    await expect(attention).toContainText('Needs attention (1 document)')
    await expect(attention).toContainText('has no ledger account')
    await expect(attention.getByRole('link', { name: 'Jan Voorbeeld' })).toHaveAttribute('href', /\/bank\/.+\?tx=/)
    await page.screenshot({ path: 'e2e-screenshots/posting-attention.png', fullPage: true })

    await attention.getByRole('button', { name: 'Try Jan Voorbeeld again' }).click()
    await expect(page.getByRole('alert')).toContainText('still cannot be posted')
    await attention.getByRole('button', { name: 'Try Jan Voorbeeld again' }).click()
    await expect(page.getByRole('region', { name: 'Needs attention' })).toHaveCount(0)

    await page.getByRole('button', { name: 'Post missing documents' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Posting in the background' })).toBeVisible()
    expect(state.catchUps).toBe(1)
    expect(state.fullCatchUps).toBe(0)

    await page.getByRole('button', { name: '2026-0001 (e2e)' }).click()
    await expect(page.getByText('Posted from a Sales invoice (version 1)', { exact: false })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Open the document' })).toHaveAttribute('href', `/invoices/${INVOICE_ID}`)
    await expect(page.getByRole('button', { name: 'Reverse' })).toHaveCount(0)
    await page.screenshot({ path: 'e2e-screenshots/posting-entry.png', fullPage: true })
  })

  test('the real posting API answers without books, and changes nothing', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const status = await api<{ ledger: boolean; problems: number }>(request, token, '/posting-status', { method: 'GET' })
      const problems = await api<unknown[]>(request, token, '/posting-problems', { method: 'GET' })
      expect(problems.length).toBe(status.problems)
      const entries = await api<unknown[]>(request, token, `/journal-entries?source_type=sales_invoice&source_id=${randomUUID()}`, { method: 'GET' })
      expect(entries).toEqual([])

      const missing = await request.fetch(`${API_BASE_URL}/posting-problems/${randomUUID()}/retry`, {
        method: 'POST', headers: { Authorization: `Bearer ${token}` },
      })
      expect(missing.status()).toBe(404)
      expect((await missing.json()).error.code).toBe('POSTING_PROBLEM_NOT_FOUND')

      if (!status.ledger) {
        for (const query of ['', '?full=true']) {
          const res = await request.fetch(`${API_BASE_URL}/posting-catch-up${query}`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
          expect(res.status()).toBe(409)
          expect((await res.json()).error.code).toBe('CHART_NOT_SET_UP')
        }
      }
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
