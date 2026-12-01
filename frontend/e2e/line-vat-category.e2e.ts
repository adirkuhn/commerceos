import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'
import type { Page } from '@playwright/test'

// Every line of a quote, order or invoice can take another VAT code than
// its product's, picked by searching, and -- with bookkeeping on -- a
// category (revenue account). Drafts made here are thrown away again.
const API_ORIGIN = new URL(API_BASE_URL).origin

type VatCode = { id: string; name: string; kind: string; rate_basis_points: number; active: boolean }
type Inv = { id: string; status: string; bill_to: { name: string } }

async function pick(page: Page, label: string, option: string) {
  await page.getByRole('combobox', { name: label }).click()
  await page.getByRole('searchbox').fill(option)
  await page.getByRole('listbox', { name: label }).getByRole('option', { name: option, exact: true }).click()
}

async function salesCodes(request: Parameters<typeof api>[0], token: string) {
  const codes = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).filter(c => c.kind === 'sales' && c.active)
  return { high: codes.find(c => c.rate_basis_points === 2100), low: codes.find(c => c.rate_basis_points === 900) }
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
})

test('a quote\'s product line is taxed at another VAT code than its product\'s', async ({ page, request, token }) => {
  const { high, low } = await salesCodes(request, token)
  test.skip(!high || !low, 'needs 21% and 9% sales VAT codes')

  const stamp = Date.now()
  const product = await api<{ id: string }>(request, token, '/pms/products', { method: 'POST', body: { name: `E2E Line VAT ${stamp}`, status: 'active' } })
  let quoteId = ''
  try {
    const variant = await api<{ id: string }>(request, token, `/pms/products/${product.id}/variants`, { method: 'POST', body: { name: 'Default' } })
    const sku = await api<{ id: string }>(request, token, `/pms/variants/${variant.id}/skus`, {
      method: 'POST', body: { sku_code: `E2E-LV-${stamp}`, price_minor_units: 1210, currency_code: 'EUR', status: 'active', vat_code_id: high!.id },
    })

    await page.goto(`/quotes/new?lines=${product.id}.${sku.id}.1`)
    const quote = page.getByRole('article', { name: 'Quote' })
    await expect(quote).toContainText('VAT 21%')
    await pick(page, `VAT of E2E-LV-${stamp}`, low!.name)
    await expect(quote).toContainText('VAT 9%')
    await expect(quote).not.toContainText('VAT 21%')
    await page.screenshot({ path: 'e2e-screenshots/quote-line-vat.png', fullPage: true })

    await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
    quoteId = new URL(page.url()).pathname.split('/').pop()!
    const saved = await api<{ lines: { vat_code_id: string | null }[] }>(request, token, `/quotes/${quoteId}`, { method: 'GET' })
    expect(saved.lines[0].vat_code_id).toBe(low!.id)
  } finally {
    if (quoteId) await api(request, token, `/quotes/${quoteId}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/pms/products/${product.id}`, { method: 'DELETE' }).catch(() => undefined)
  }
})

test.describe('invoice lines', () => {
  test.describe.configure({ mode: 'serial' })
  let invoicesWasOn = false
  const made: string[] = []

  test.beforeEach(async ({ request }) => {
    const token = mintToken()
    const list = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    invoicesWasOn = list.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    for (const id of made.splice(0)) await api(request, token, `/invoices/${id}`, { method: 'DELETE' }).catch(() => undefined)
    const left = await api<Inv[]>(request, token, '/invoices?status=draft&q=(e2e line)', { method: 'GET' })
    for (const inv of left.filter(i => i.bill_to.name.endsWith('(e2e line)'))) await api(request, token, `/invoices/${inv.id}`, { method: 'DELETE' })
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
  })

  test('changing a line\'s VAT changes the totals', async ({ page, request, token }) => {
    const { high, low } = await salesCodes(request, token)
    test.skip(!high || !low, 'needs 21% and 9% sales VAT codes')

    await page.goto('/invoices/new')
    await page.getByLabel('Name', { exact: true }).fill('Jan Voorbeeld (e2e line)')
    await page.getByLabel('Description 1').fill('Consulting')
    await page.getByLabel('Unit price 1').fill('100')
    const totals = page.locator('dl').filter({ hasText: 'Total' })
    await pick(page, 'VAT 1', high!.name)
    await expect(totals).toContainText('121.00')
    await pick(page, 'VAT 1', low!.name)
    await expect(totals).toContainText('109.00')
    await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
    made.push(page.url().split('/').pop()!)
    await expect(page.getByRole('combobox', { name: 'Category of line 1' })).toHaveCount(0)
  })

  test('with bookkeeping on, a line is booked to a category', async ({ page }) => {
    // Bookkeeping and its chart are answered by a stand-in: turning them on
    // for real sets the shop's chart up for good.
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
      if (route.request().method() !== 'GET') return route.continue()
      const response = await route.fetch()
      const body = await response.json()
      body.data = body.data.map((m: { id: string }) => (m.id === 'financial' ? { ...m, enabled: true } : m))
      await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
    })
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/ledger-accounts'), route => route.fulfill({
      status: 200, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' },
      body: JSON.stringify({ data: [
        { id: 'e2e-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales' },
        { id: 'e2e-services', code: '8200', name: 'Services', type: 'revenue', taxonomy: '', role: '' },
        { id: 'e2e-rent', code: '4000', name: 'Rent', type: 'expenses', taxonomy: '', role: '' },
      ], error: null }),
    }))
    await page.goto('/invoices/new')
    // Named so a draft saved meanwhile is found and thrown away; the line
    // stays blank, so the stand-in's account is never sent.
    await page.getByLabel('Name', { exact: true }).fill('Jan Voorbeeld (e2e line)')
    const category = page.getByRole('combobox', { name: 'Category of line 1' })
    await expect(category).toHaveText(/Sales \(standard\)/)
    await category.click()
    const list = page.getByRole('listbox', { name: 'Category of line 1' })
    await expect(list.getByRole('option')).toHaveText(['Sales (standard)', '8200 Services'])
    await list.getByRole('option', { name: '8200 Services' }).click()
    await expect(category).toHaveText(/8200 Services/)
    await page.screenshot({ path: 'e2e-screenshots/invoice-line-category.png', fullPage: true })
  })
})
