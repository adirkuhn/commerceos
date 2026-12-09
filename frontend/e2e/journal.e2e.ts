import { randomUUID } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bookkeeping. Posting is for good -- entries are never
// deleted -- and the local shop has no chart of accounts, so the screens
// run against a stand-in for the chart and the journal API that keeps the
// entries in memory and works out the trial balance from them. The real
// backend is asked, without writing anything, that its journal routes are
// there and refuse a posting without a chart.
type Mod = { id: string; enabled: boolean }
type Line = { id: string; position: number; ledger_account_id: string; debit_minor: number; credit_minor: number; description: string }
type Entry = {
  id: string; kind: string; entry_date: string; description: string; source: null
  reverses_entry_id: string | null; reversed_by_entry_id: string | null; total_minor: number; created_at: string; lines: Line[]
}

const API_ORIGIN = new URL(API_BASE_URL).origin
const CHART = [
  { id: 'e2e-bank', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank' },
  { id: 'e2e-vat', code: '1600', name: 'VAT to pay', type: 'current_liabilities', taxonomy: '', role: 'vat_payable' },
  { id: 'e2e-rent', code: '4000', name: 'Rent', type: 'expenses', taxonomy: '', role: '' },
  { id: 'e2e-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
]

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

// standIn answers the chart and the journal API from memory.
async function standIn(page: Page) {
  const entries: Entry[] = []
  const post = (kind: string, date: string, description: string, lines: Omit<Line, 'id' | 'position'>[], reverses: string | null = null): Entry => {
    const e: Entry = {
      id: randomUUID(), kind, entry_date: date, description, source: null, reverses_entry_id: reverses, reversed_by_entry_id: null,
      total_minor: lines.reduce((s, l) => s + l.debit_minor, 0), created_at: new Date().toISOString(),
      lines: lines.map((l, i) => ({ ...l, id: randomUUID(), position: i })),
    }
    entries.unshift(e)
    return e
  }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: Mod) => (m.id === 'financial' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => json(route, 200, { data: CHART, error: null }))
  await page.route(url => url.origin === API_ORIGIN && /\/(journal-entries|trial-balance|opening-balance)/.test(url.pathname), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path.endsWith('/journal-entries') && req.method() === 'POST') {
      const body = req.postDataJSON() as { entry_date: string; description: string; lines: Omit<Line, 'id' | 'position'>[] }
      const debit = body.lines.reduce((s, l) => s + l.debit_minor, 0)
      const credit = body.lines.reduce((s, l) => s + l.credit_minor, 0)
      if (debit !== credit) return json(route, 422, { data: null, error: { code: 'UNBALANCED_ENTRY', message: 'unbalanced' } })
      return json(route, 201, { data: post('manual', body.entry_date, body.description, body.lines), error: null })
    }
    if (path.endsWith('/journal-entries')) return json(route, 200, { data: entries, meta: { total: entries.length, page: 1, per_page: 50 }, error: null })
    const reverse = /\/journal-entries\/([^/]+)\/reverse$/.exec(path)
    if (reverse) {
      const orig = entries.find(e => e.id === reverse[1])!
      const r = post('reversal', (req.postDataJSON() as { entry_date: string }).entry_date, '',
        orig.lines.map(l => ({ ledger_account_id: l.ledger_account_id, debit_minor: l.credit_minor, credit_minor: l.debit_minor, description: l.description })), orig.id)
      orig.reversed_by_entry_id = r.id
      return json(route, 201, { data: r, error: null })
    }
    const one = /\/journal-entries\/([^/]+)$/.exec(path)
    if (one) return json(route, 200, { data: entries.find(e => e.id === one[1]), error: null })
    if (path.endsWith('/trial-balance')) {
      const rows = CHART.map(a => {
        const ls = entries.flatMap(e => e.lines).filter(l => l.ledger_account_id === a.id)
        const debit = ls.reduce((s, l) => s + l.debit_minor, 0)
        const credit = ls.reduce((s, l) => s + l.credit_minor, 0)
        return { ledger_account_id: a.id, code: a.code, name: a.name, type: a.type, opening_minor: 0, debit_minor: debit, credit_minor: credit, closing_minor: debit - credit, n: ls.length }
      }).filter(r => r.n > 0).map(({ n: _n, ...r }) => r)
      const sum = (k: 'debit_minor' | 'credit_minor' | 'closing_minor') => rows.reduce((s, r) => s + r[k], 0)
      return json(route, 200, { data: { rows, totals: { opening_minor: 0, debit_minor: sum('debit_minor'), credit_minor: sum('credit_minor'), closing_minor: sum('closing_minor') } }, error: null })
    }
    return json(route, 200, { data: null, error: null })
  })
}

test.describe('bookkeeping', () => {
  test('post an entry by hand, reverse it, and read the trial balance', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await standIn(page)
    await page.goto('/bookkeeping/journal')
    await expect(page.getByRole('heading', { level: 1, name: 'Journal' })).toBeVisible()
    await expect(page.getByText('No entries yet.', { exact: false })).toBeVisible()

    await page.getByRole('button', { name: 'New entry' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Description', { exact: true }).fill('Rent for March (e2e)')
    await dialog.getByLabel('Account of line 1').selectOption({ label: '4000 Rent' })
    await dialog.getByLabel('Debit of line 1').fill('500')
    await dialog.getByLabel('Account of line 2').selectOption({ label: '1100 Bank' })
    await dialog.getByLabel('Credit of line 2').fill('450')
    await expect(dialog.getByRole('status')).toContainText('Off by')
    await dialog.getByLabel('Credit of line 2').fill('500')
    await expect(dialog.getByRole('status')).toHaveText('Balanced')
    await page.screenshot({ path: 'e2e-screenshots/journal-new-entry.png', fullPage: true })
    await dialog.getByRole('button', { name: 'Post entry' }).click()

    await expect(page.getByRole('heading', { name: 'Rent for March (e2e)' })).toBeVisible()
    await expect(page).toHaveURL(/\/bookkeeping\/entries\//)
    await page.getByRole('button', { name: 'Reverse' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Post reversal' }).click()
    await expect(page.getByText('This entry reverses another one.')).toBeVisible()

    const books = page.getByRole('navigation', { name: 'Bookkeeping sections' })
    await books.getByRole('button', { name: /^Journal/ }).click()
    const rows = page.getByRole('table').getByRole('row')
    await expect(rows).toHaveCount(3)
    await expect(page.getByText('Reversed', { exact: true })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/journal-list.png', fullPage: true })

    await books.getByRole('button', { name: /^Trial balance/ }).click()
    await expect(page.getByRole('button', { name: 'Rent' })).toBeVisible()
    await expect(page.getByRole('status')).toHaveText('Debits equal credits.')
    await page.screenshot({ path: 'e2e-screenshots/trial-balance.png', fullPage: true })
  })

  test('the real journal API reads, and refuses a posting it cannot book', async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = mods.find(m => m.id === 'financial')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/financial', { method: 'PUT', body: { enabled: true } })
    try {
      const list = await api<unknown[]>(request, token, '/journal-entries?per_page=5', { method: 'GET' })
      expect(Array.isArray(list)).toBe(true)
      const tb = await api<{ rows: unknown[] }>(request, token, '/trial-balance', { method: 'GET' })
      expect(Array.isArray(tb.rows)).toBe(true)

      // Accounts that are in no chart: refused before anything is stored.
      const res = await request.fetch(`${API_BASE_URL}/journal-entries`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        data: { entry_date: '2026-01-01', lines: [
          { ledger_account_id: randomUUID(), debit_minor: 100 },
          { ledger_account_id: randomUUID(), credit_minor: 100 },
        ] },
      })
      const body = await res.json()
      expect([409, 422]).toContain(res.status())
      expect(['CHART_NOT_SET_UP', 'JOURNAL_LINE_UNKNOWN_ACCOUNT']).toContain(body.error.code)

      const unbalanced = await request.fetch(`${API_BASE_URL}/journal-entries`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        data: { entry_date: '2026-01-01', lines: [{ ledger_account_id: randomUUID(), debit_minor: 100, credit_minor: 100 }] },
      })
      expect(unbalanced.status()).toBe(400)
      const after = await api<unknown[]>(request, token, '/journal-entries?per_page=5', { method: 'GET' })
      expect(after.length).toBe(list.length)
    } finally {
      if (!wasOn) await api(request, mintToken(), '/settings/modules/financial', { method: 'PUT', body: { enabled: false } })
    }
  })
})
