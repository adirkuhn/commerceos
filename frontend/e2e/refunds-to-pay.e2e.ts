import { test, expect, api, makeProduct } from './fixtures'

interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string }; line_items: { id: string }[] }

// #295 part 2: an item refunded in packing on an order with no automatic
// route waits on Refunds to pay "by hand". Staff filter the list, mark it
// as paid with a reference, and it leaves the list.
test('refunds to pay: filter, mark a refund as paid, and it leaves the list', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const stamp = Date.now().toString(36)
  const product = await makeProduct(request, token, `E2E refund ${stamp}`)
  const number = `E2E-RTP-${stamp}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      billing: { first_name: 'Ada', last_name: 'Example' },
      line_items: [{ sku_id: product.skuId, name: 'E2E refunded item', quantity: 1, price_minor_units: 545 }],
    },
  })
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/refund`, {
      method: 'POST', body: { line_item_id: order.line_items[0].id, quantity: 1, reason: 'Out of stock' },
    })
    await api(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })

    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await page.goto('/refunds-to-pay')
    await page.getByRole('button', { name: /^Pay back by hand/ }).click()
    await expect(page).toHaveURL(/state=by_hand/)
    const row = page.locator('tr', { hasText: `#${number}` })
    await expect(row).toContainText('E2E refunded item')
    await expect(row).toContainText('Ada Example')
    await expect(row).toContainText('Pay back by hand')
    await expect(row.getByRole('link', { name: `#${number}` })).toHaveAttribute('href', `/sales-orders/${order.sales_order.id}`)

    await row.getByRole('button', { name: 'Mark the refund for E2E refunded item as paid' }).click()
    const dialog = page.getByRole('dialog', { name: 'Refund paid back' })
    await dialog.getByLabel('Reference (optional)').fill(`bank-${stamp}`)
    await dialog.getByRole('button', { name: 'Mark as paid' }).click()

    await expect(page.locator('tr', { hasText: `#${number}` })).toHaveCount(0)
    await page.reload()
    await expect(page).toHaveURL(/state=by_hand/)
    await expect(page.locator('tr', { hasText: `#${number}` })).toHaveCount(0)
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
  }
})
