import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

type Layout = Record<string, unknown> & { id: string; kind: 'quote' | 'order' | 'invoice'; name: string; style: string; is_default: boolean }

// Document layouts (Settings) and the PDFs they make. Layouts made here are
// named "(e2e)" and deleted again; the shop's own are left as they were.
test.describe('document layouts and PDFs', () => {
  test.describe.configure({ mode: 'serial' })

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    const all = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    const ours = all.filter(l => l.name.endsWith('(e2e)'))
    // A type's default goes last.
    for (const l of [...ours.filter(l => !l.is_default), ...ours.filter(l => l.is_default)]) {
      await api(request, token, `/document-layouts/${l.id}`, { method: 'DELETE' }).catch(() => undefined)
    }
  }
  test.beforeEach(async ({ request }) => cleanUp(request))
  test.afterEach(async ({ request }) => cleanUp(request))

  test('a type has several layouts: two invoice layouts, one made the default, the other picked on an invoice', async ({ page, request, token }) => {
    test.setTimeout(90_000)
    const before = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
    test.skip(before.some(l => l.kind === 'invoice'), 'the shop has invoice layouts of its own')
    const modules = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    const invoicesWasOn = modules.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    let draftId = ''
    try {
      await page.goto('/settings/layouts')
      await expect(page.getByRole('heading', { name: 'Document layouts' })).toBeVisible()
      const invoices = page.getByTestId('layouts-invoice')
      await expect(invoices).toContainText('No layouts yet')
      await expect(page.getByTestId('layouts-quote').getByRole('heading', { name: 'Quotes' })).toBeVisible()
      await expect(page.getByTestId('layouts-order').getByRole('heading', { name: 'Sales orders' })).toBeVisible()

      // The first: from the Classic style, with a picture preview of a sample invoice.
      await invoices.getByRole('button', { name: 'Add a layout for Sales invoices' }).click()
      await page.getByRole('menuitem', { name: 'Start from Classic' }).click()
      await expect(page.getByRole('heading', { name: 'New sales invoice layout' })).toBeVisible()
      await expect(page.getByRole('img', { name: 'Preview' })).toHaveAttribute('src', /^(blob|data):/, { timeout: 15000 })
      await expect(page.getByText('A sample invoice in this layout')).toBeVisible()
      await page.getByLabel('Name').fill('Main (e2e)')
      await page.getByRole('button', { name: 'Save layout' }).click()
      const main = invoices.getByRole('listitem').filter({ hasText: 'Main (e2e)' })
      await expect(main).toContainText('Default')

      // The second: from Modern, the customer's address on the right.
      await invoices.getByRole('button', { name: 'Add a layout for Sales invoices' }).click()
      await page.getByRole('menuitem', { name: 'Start from Modern' }).click()
      await page.getByLabel('Name').fill('Second (e2e)')
      await page.locator('summary', { hasText: 'Customer address' }).click()
      const side = page.getByRole('group', { name: 'Customer address' })
      await side.getByText('Right', { exact: true }).click()
      await page.screenshot({ path: 'e2e-screenshots/layout-editor.png', fullPage: true })
      await page.getByRole('button', { name: 'Save layout' }).click()
      const second = invoices.getByRole('listitem').filter({ hasText: 'Second (e2e)' })
      await expect(second).toContainText('Modern')
      await expect(second).not.toContainText('Default')

      await second.getByRole('button', { name: 'Make Second (e2e) the default' }).click()
      await expect(second).toContainText('Default')
      await expect(main).not.toContainText('Default')
      await page.screenshot({ path: 'e2e-screenshots/layout-types.png' })
      const saved = await api<Layout[]>(request, token, '/document-layouts', { method: 'GET' })
      const mainId = saved.find(l => l.name === 'Main (e2e)')!.id
      expect(saved.find(l => l.name === 'Second (e2e)')).toMatchObject({ kind: 'invoice', style: 'modern', address_side: 'right', is_default: true })

      // An invoice picks the other one.
      const draft = await api<{ id: string }>(request, token, '/invoices', { method: 'POST', body: {
        language: 'en',
        bill_to: { name: 'Layout pick (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' },
        lines: [{ description: 'Coffee beans', quantity_milli: 1000, unit_price_minor: 1000, vat_code_id: null }],
      } })
      draftId = draft.id
      await page.goto(`/invoices/${draft.id}`)
      const picker = page.getByRole('combobox', { name: 'Layout' })
      await expect(picker.locator('option')).toHaveText(['Default (Second (e2e))', 'Main (e2e)'])
      await picker.selectOption({ label: 'Main (e2e)' })
      await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
      const picked = await api<{ layout_id: string | null }>(request, token, `/invoices/${draft.id}`, { method: 'GET' })
      expect(picked.layout_id).toBe(mainId)

      // The default goes only as the last of its type.
      await page.goto('/settings/layouts')
      await second.getByRole('button', { name: 'Delete Second (e2e)' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
      await expect(page.getByRole('alert')).toContainText('This layout is the default for its type.')
      await main.getByRole('button', { name: 'Delete Main (e2e)' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
      await expect(main).toHaveCount(0)
      const after = await api<{ layout_id: string | null }>(request, token, `/invoices/${draft.id}`, { method: 'GET' })
      expect(after.layout_id, 'its invoice prints in the default again').toBeNull()
    } finally {
      if (draftId) await api(request, token, `/invoices/${draftId}`, { method: 'DELETE' }).catch(() => undefined)
      if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
    }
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
    await expect(page.getByRole('button', { name: 'Download' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/order-actions.png' })
  })
})
