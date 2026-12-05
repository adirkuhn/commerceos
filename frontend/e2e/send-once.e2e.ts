import { test, expect, api, mintToken } from './fixtures'

// A document is emailed once: the send form keeps one key per action, so
// a retry after a dropped connection is the same send; the sends list says
// when an email failed or may not have gone. Nothing is emailed: sending
// is answered by a stand-in, and the order itself is only read.
type Listed = { id: string; number: string; external_order_id: string }
type Send = { id: string; state: string; failed_at: string | null }

test.describe('send once', () => {
  let order: Listed | undefined

  test.beforeEach(async ({ request }) => {
    const listed = await api<Listed[] | { sales_orders: Listed[] }>(request, mintToken(), '/sales-orders?per_page=5', { method: 'GET' })
    order = (Array.isArray(listed) ? listed : listed.sales_orders)[0]
    test.skip(!order, 'no sales order in this shop')
  })

  test('a retry after a dropped connection sends with the same key; the list shows failed and unsure sends', async ({ page }) => {
    const keys: string[] = []
    const now = new Date().toISOString()
    await page.route(`**/sales-orders/${order!.id}/send`, async route => {
      keys.push((route.request().postDataJSON() as { idempotency_key: string }).idempotency_key)
      if (keys.length === 1) return route.abort('connectionreset')
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: {
        id: 's-1', method: 'email', scheduled_for: null, sent_at: now, failed_at: null, cancelled_at: null, waiting: false, state: 'sent', created_at: now,
      } }) })
    })
    await page.route(`**/sales-orders/${order!.id}/sends`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [
      { id: 's-f', method: 'email', scheduled_for: null, sent_at: null, failed_at: now, cancelled_at: null, waiting: false, state: 'failed', created_at: now },
      { id: 's-u', method: 'email', scheduled_for: null, sent_at: null, failed_at: null, cancelled_at: null, waiting: false, state: 'unknown', created_at: now },
    ] }) }))
    await page.goto(`/sales-orders/${order!.id}`)

    const sends = page.getByTestId('order-sends')
    await expect(sends.locator('li[data-state="failed"]')).toContainText('Send it again.')
    await expect(sends.locator('li[data-state="unknown"]')).toContainText('Check with the customer before sending again.')

    await page.getByRole('button', { name: 'Send', exact: true }).click()
    await page.getByRole('menuitem', { name: /Email the confirmation/ }).click()
    const form = page.getByRole('dialog', { name: /^Send order confirmation/ })
    await expect(form.getByLabel('Subject')).not.toHaveValue('')
    await form.getByRole('textbox', { name: 'Email address 1' }).fill('jan@example.com')
    await form.getByRole('button', { name: 'Send now' }).click()
    await expect(form.getByRole('alert')).toBeVisible()
    await form.getByRole('button', { name: 'Send now' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Sent' })).toBeVisible()
    expect(keys).toHaveLength(2)
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
  })

  test('the real API answers each send with its state', async ({ request }) => {
    const sends = await api<Send[] | null>(request, mintToken(), `/sales-orders/${order!.id}/sends`, { method: 'GET' })
    for (const s of sends ?? []) {
      expect(['planned', 'sending', 'unknown', 'sent', 'failed', 'cancelled']).toContain(s.state)
      expect(s).toHaveProperty('failed_at')
    }
  })
})
