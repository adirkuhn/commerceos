import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

type Layout = { id: string; name: string; default_for: string[] }

// Document layouts (Settings) and the PDFs they make. A layout made here
// is deleted again; so is the draft invoice.
test.describe('document layouts and PDFs', () => {
  test.describe.configure({ mode: 'serial' })

  // Layouts this test (or a failed earlier run) made: a default last, as a
  // default goes only once it is the shop's only layout.
  test.afterEach(async ({ request }) => {
    const token = mintToken()
    const mine = (await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })).filter(l => l.name.startsWith('E2E layout '))
    // A default cannot go while other layouts are left: clear theirs first.
    for (const l of mine) await api(request, token, `/document-layouts/${l.id}/defaults`, { method: 'PUT', body: { kinds: [] } }).catch(() => undefined)
    for (const l of mine) await api(request, token, `/document-layouts/${l.id}`, { method: 'DELETE' }).catch(() => undefined)
  })

  test('a layout started from a preset, previewed as a picture, saved and deleted', async ({ page, request, token }) => {
    const stamp = Date.now()
    const name = `E2E layout ${stamp}`
    await page.goto('/settings/layouts')
    await expect(page.getByRole('heading', { name: 'Document layouts' })).toBeVisible()

    await page.getByRole('button', { name: /^Modern/ }).click()
    await expect(page.getByRole('img', { name: 'Preview' })).toHaveAttribute('src', /^(blob|data):/, { timeout: 15000 })
    await page.getByLabel('Name', { exact: true }).fill(name)
    await page.locator('summary', { hasText: 'Customer address' }).click()
    const side = page.getByRole('group', { name: 'Customer address' })
    await side.getByText('Right', { exact: true }).click()
    await expect(side.getByRole('radio', { name: 'Right' })).toBeChecked()
    await page.screenshot({ path: 'e2e-screenshots/layout-editor.png', fullPage: true })
    await page.getByRole('button', { name: 'Save layout' }).click()

    const row = page.locator('li', { hasText: name })
    await expect(row).toBeVisible()
    const before = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    expect(before.find(l => l.name === name)).toBeTruthy()

    // A second layout, made the default for quotes only; the shop's own
    // defaults are put back afterwards.
    const [preset] = await api<Record<string, unknown>[]>(request, token, '/document-layouts/presets', { method: 'GET' })
    const other = `${name} quotes`
    await api(request, token, '/document-layouts', { method: 'POST', body: { ...preset, name: other } })
    await page.reload()
    const otherRow = page.locator('li', { hasText: other })
    const quotes = otherRow.getByRole('group', { name: 'Default for' }).getByRole('button', { name: 'Quotes' })
    await quotes.click()
    await expect(quotes).toHaveAttribute('aria-pressed', 'true')
    const after = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    expect(after.find(l => l.name === other)!.default_for).toEqual(['quote'])
    expect(after.filter(l => l.default_for.includes('quote'))).toHaveLength(1)
    await page.screenshot({ path: 'e2e-screenshots/layout-defaults.png' })
    for (const l of before.filter(l => !l.name.startsWith('E2E layout '))) {
      await api(request, token, `/document-layouts/${l.id}/defaults`, { method: 'PUT', body: { kinds: l.default_for } })
    }

    // Deleting asks first; a layout that is no type's default goes.
    const otherId = after.find(l => l.name === other)!.id
    await api(request, token, `/document-layouts/${otherId}/defaults`, { method: 'PUT', body: { kinds: [] } })
    await page.reload()
    await otherRow.getByRole('button', { name: `Delete ${other}` }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete layout' }).click()
    await expect(otherRow).toHaveCount(0)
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
