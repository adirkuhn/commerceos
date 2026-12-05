import { test, expect, api, mintToken } from './fixtures'

// A sales order's Send, Download and More menus, and its confirmation sent
// or downloaded for several orders at once. Nothing is emailed: sending is
// answered by a stand-in, and the order itself is only read.
type Listed = { id: string; number: string; external_order_id: string }

test.describe('sales order documents', () => {
  let order: Listed | undefined

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const listed = await api<Listed[] | { sales_orders: Listed[] }>(request, mintToken(), '/sales-orders?per_page=5', { method: 'GET' })
    order = (Array.isArray(listed) ? listed : listed.sales_orders)[0]
    test.skip(!order, 'no sales order in this shop')
  })

  test('Send, Download and More on an order; the send form takes several addresses', async ({ page }) => {
    let sent: unknown = null
    await page.route(`**/sales-orders/${order!.id}/send`, async route => {
      sent = route.request().postDataJSON()
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: {
        id: 's-1', method: 'email', scheduled_for: null, sent_at: new Date().toISOString(), cancelled_at: null, waiting: false, created_at: new Date().toISOString(),
      } }) })
    })
    await page.goto(`/sales-orders/${order!.id}`)

    await page.getByRole('button', { name: 'More' }).click()
    await expect(page.getByRole('menuitem', { name: 'Print picking list' })).toBeVisible()
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'Download' }).click()
    await expect(page.getByRole('menuitem', { name: 'Order confirmation (PDF)' })).toBeEnabled()
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Send', exact: true }).click()
    await page.getByRole('menuitem', { name: /Email the confirmation/ }).click()
    const form = page.getByRole('dialog', { name: /^Send order confirmation/ })
    await expect(form.getByLabel('Subject')).not.toHaveValue('')
    await form.getByRole('textbox', { name: 'Email address 1' }).fill('jan@example.com')
    await form.getByRole('button', { name: 'Add an address' }).click()
    await form.getByRole('textbox', { name: 'Email address 2' }).fill('piet@example.com')
    await page.screenshot({ path: 'e2e-screenshots/order-send-form.png' })
    await form.getByRole('button', { name: 'Send now' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Sent' })).toBeVisible()
    expect(sent).toMatchObject({ method: 'email', recipients: ['jan@example.com', 'piet@example.com'] })
  })

  test('the checked orders: confirmations emailed (stand-in) and downloaded in one zip', async ({ page }) => {
    let body: unknown = null
    await page.route('**/sales-orders/bulk/send', async route => {
      body = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [{ id: order!.id, ok: true }] }) })
    })
    await page.goto('/sales-orders')
    await page.getByRole('checkbox', { name: `Select order #${order!.number || order!.external_order_id}` }).check()

    const download = page.waitForEvent('download')
    await page.getByRole('button', { name: 'Download PDFs' }).click()
    expect((await download).suggestedFilename()).toMatch(/^orders-\d{4}-\d{2}-\d{2}\.zip$/)

    await page.getByRole('button', { name: 'Email confirmations' }).click()
    await page.getByRole('alertdialog', { name: 'Email 1 order confirmation?' }).getByRole('button', { name: 'Send' }).click()
    await expect(page.getByRole('dialog', { name: '1 confirmation sent' })).toBeVisible()
    expect(body).toEqual({ ids: [order!.id], idempotency_key: expect.any(String) })
  })
})
