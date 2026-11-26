import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Sales invoices (Invoices module). Drafts are made and deleted for real;
// issuing is answered by a stand-in, as an issued invoice can never be
// deleted and would take a real number in the shop's series.
const API_ORIGIN = new URL(API_BASE_URL).origin

type Inv = { id: string; status: string; number: string; lines: unknown[]; totals: { gross_minor: number }; sales_order_id: string | null }

test.describe('sales invoices', () => {
  test.describe.configure({ mode: 'serial' })
  let invoicesWasOn = false
  const made: string[] = []

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const token = mintToken()
    const list = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    invoicesWasOn = list.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    // Drafts a failed earlier run left behind.
    const leftovers = await api<(Inv & { bill_to: { name: string } })[]>(request, token, '/invoices?status=draft&q=(e2e)', { method: 'GET' })
    for (const inv of leftovers.filter(i => i.bill_to.name.endsWith('(e2e)'))) {
      await api(request, token, `/invoices/${inv.id}`, { method: 'DELETE' })
    }
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    for (const id of made.splice(0)) {
      const inv = await api<Inv>(request, token, `/invoices/${id}`, { method: 'GET' }).catch(() => null)
      if (inv?.status === 'draft') await api(request, token, `/invoices/${id}`, { method: 'DELETE' })
    }
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
  })

  test('a draft for someone without a customer, typed line by line', async ({ page, request }) => {
    await page.goto('/invoices')
    await page.getByRole('button', { name: 'New invoice' }).click()
    await page.getByLabel('Name', { exact: true }).fill('Jan Voorbeeld (e2e)')
    await page.getByLabel('Description 1').fill('Coffee beans')
    await page.getByLabel('Quantity 1').fill('1,5')
    await page.getByLabel('Unit price 1').fill('10')
    await page.getByLabel('VAT 1').selectOption({ label: '21% VAT' })
    const totals = page.locator('dl').filter({ hasText: 'Total' })
    await expect(totals).toContainText('18.15')

    await page.getByRole('button', { name: 'Save draft' }).click()
    await expect(page.getByRole('status')).toHaveText('Draft saved')
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    const id = page.url().split('/').pop()!
    made.push(id)
    await page.screenshot({ path: 'e2e-screenshots/invoice-draft.png', fullPage: true })

    const saved = await api<Inv>(request, mintToken(), `/invoices/${id}`, { method: 'GET' })
    expect(saved.status).toBe('draft')
    expect(saved.totals.gross_minor).toBe(1815)

    await page.goto('/invoices?show=draft')
    await expect(page.getByRole('row').filter({ hasText: 'Jan Voorbeeld (e2e)' })).toContainText('Draft')
    await page.screenshot({ path: 'e2e-screenshots/invoice-list.png' })
  })

  test('issuing asks first, then shows the invoice fixed', async ({ page, request }) => {
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith(`/invoices/${draft.id}/issue`), async route => {
      const issued = { ...draft, status: 'issued', number: '2099-0001', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false }
      await route.fulfill({ status: 200, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data: issued }) })
    })

    await page.goto(`/invoices/${draft.id}`)
    await page.getByLabel('Description 1').fill('Coffee beans')
    await page.getByLabel('Unit price 1').fill('12,50')
    await page.getByLabel('VAT 1').selectOption({ label: '9% VAT' })
    await page.getByRole('button', { name: 'Issue invoice' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Issue invoice' }).click()

    await expect(page.getByRole('heading', { name: /Invoice 2099-0001/ })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Save draft' })).toHaveCount(0)
  })

  test('a sales order becomes a draft invoice, once', async ({ page, request }) => {
    const token = mintToken()
    type Listed = { id: string; number: string }
    const listed = await api<Listed[] | { sales_orders: Listed[] }>(request, token, '/sales-orders?per_page=25', { method: 'GET' })
    const orders = Array.isArray(listed) ? listed : listed.sales_orders
    let order: { id: string; number: string } | undefined
    for (const o of orders) {
      const has = await api<Inv[]>(request, token, `/invoices?sales_order_id=${o.id}`, { method: 'GET' })
      if (has.length === 0) { order = o; break }
    }
    test.skip(!order, 'no sales order without an invoice in this shop')

    await page.goto(`/sales-orders/${order!.id}`)
    await page.getByRole('button', { name: 'Create invoice' }).click()
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    const id = page.url().split('/').pop()!
    made.push(id)
    await expect(page.getByLabel('Description 1')).not.toHaveValue('')
    await expect(page.getByLabel('Customer reference')).toHaveValue(order!.number)
    await page.screenshot({ path: 'e2e-screenshots/invoice-from-order.png', fullPage: true })

    await page.goto(`/sales-orders/${order!.id}`)
    await expect(page.getByRole('link', { name: 'Draft invoice' })).toBeVisible()
    const again = await request.fetch(`${API_BASE_URL}/invoices/from-order`, {
      method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { sales_order_id: order!.id },
    })
    expect(again.status()).toBe(409)
  })
})
