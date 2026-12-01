import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

type Layout = Record<string, unknown> & { id: string; kind: 'quote' | 'order' | 'invoice'; style: string }

// Document layouts (Settings) and the PDFs they make. The quotes' layout
// changed here is put back as it was: the shop's own, or the standard one.
test.describe('document layouts and PDFs', () => {
  test.describe.configure({ mode: 'serial' })

  let quotesBefore: Layout | undefined
  test.beforeEach(async ({ request }) => {
    const all = await api<Layout[]>(request, mintToken(), '/document-layouts', { method: 'GET' })
    quotesBefore = all.find(l => l.kind === 'quote')
  })
  test.afterEach(async ({ request }) => {
    const token = mintToken()
    if (quotesBefore) {
      // eslint-disable-next-line @typescript-eslint/no-unused-vars
      const { id, kind, created_at, updated_at, ...input } = quotesBefore
      await api(request, token, '/document-layouts/quote', { method: 'PUT', body: input })
    } else {
      await api(request, token, '/document-layouts/quote', { method: 'DELETE' }).catch(() => undefined)
    }
  })

  test('each type has its own layout: quotes customised with a picture preview, then reset', async ({ page, request, token }) => {
    if (quotesBefore) await api(request, token, '/document-layouts/quote', { method: 'DELETE' })
    await page.goto('/settings/layouts')
    await expect(page.getByRole('heading', { name: 'Document layouts' })).toBeVisible()
    const quotes = page.getByTestId('layout-quote')
    await expect(quotes).toContainText('Quote layout')
    await expect(quotes).toContainText('Standard layout')
    await expect(page.getByTestId('layout-order')).toContainText('Sales order layout')
    await expect(page.getByTestId('layout-invoice')).toContainText('Sales invoice layout')
    await page.screenshot({ path: 'e2e-screenshots/layout-types.png' })

    await quotes.getByRole('button', { name: 'Edit Quote layout' }).click()
    await expect(page.getByRole('heading', { name: 'Quote layout' })).toBeVisible()
    await expect(page.getByRole('img', { name: 'Preview' })).toHaveAttribute('src', /^(blob|data):/, { timeout: 15000 })
    await expect(page.getByText('A sample quote in this layout')).toBeVisible()
    await page.getByText('Modern', { exact: true }).click()
    await page.locator('summary', { hasText: 'Customer address' }).click()
    const side = page.getByRole('group', { name: 'Customer address' })
    await side.getByText('Right', { exact: true }).click()
    await expect(side.getByRole('radio', { name: 'Right' })).toBeChecked()
    await page.screenshot({ path: 'e2e-screenshots/layout-editor.png', fullPage: true })
    await page.getByRole('button', { name: 'Save layout' }).click()

    await expect(quotes).toContainText('Your own layout · Modern')
    const saved = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    expect(saved.find(l => l.kind === 'quote')).toMatchObject({ style: 'modern', address_side: 'right' })

    // Resetting asks first; quotes print in the standard layout again.
    await quotes.getByRole('button', { name: 'Reset Quote layout to standard' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Reset to standard' }).click()
    await expect(quotes).toContainText('Standard layout')
    const after = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    expect(after.find(l => l.kind === 'quote')).toBeUndefined()
  })

  test('an invoice prints as a PDF in its document language', async ({ request }) => {
    const token = mintToken()
    const modules = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    const wasOn = modules.find(m => m.id === 'invoices')?.enabled ?? false
    if (!wasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    const draft = await api<{ id: string }>(request, token, '/invoices', { method: 'POST', body: {
      language: 'nl',
      bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' },
      lines: [{ description: 'Coffee beans', quantity_milli: 1000, unit_price_minor: 1000, vat_code_id: null }],
    } })
    try {
      const res = await request.get(`${API_BASE_URL}/invoices/${draft.id}/pdf`, { headers: { Authorization: `Bearer ${token}` } })
      expect(res.status()).toBe(200)
      expect(res.headers()['content-type']).toBe('application/pdf')
      expect(res.headers()['content-disposition']).toContain('factuur-concept.pdf')
      expect((await res.body()).subarray(0, 5).toString()).toBe('%PDF-')
    } finally {
      await api(request, token, `/invoices/${draft.id}`, { method: 'DELETE' })
      if (!wasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
    }
  })

  test('a sales order prints as an order confirmation PDF', async ({ page, request, token }) => {
    const { data } = await (await request.get(`${API_BASE_URL}/sales-orders?per_page=1`, { headers: { Authorization: `Bearer ${token}` } })).json()
    test.skip(!data?.sales_orders?.length, 'the shop has no orders')
    const order = data.sales_orders[0]
    const res = await request.get(`${API_BASE_URL}/sales-orders/${order.id}/pdf`, { headers: { Authorization: `Bearer ${token}` } })
    expect(res.status()).toBe(200)
    expect(res.headers()['content-type']).toBe('application/pdf')
    expect((await res.body()).subarray(0, 5).toString()).toBe('%PDF-')

    await page.goto(`/sales-orders/${order.id}`)
    await expect(page.getByRole('button', { name: 'PDF' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Send by email' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/order-actions.png' })
  })
})
