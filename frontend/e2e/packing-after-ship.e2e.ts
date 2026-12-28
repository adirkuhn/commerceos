import { test, expect, api, makeProduct } from './fixtures'

interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string }; line_items: { id: string; sku_id: string | null }[] }

// #337: the carrier scan marks an order shipped while its packing is open
// with a refund waiting. The order stays in the packing queue, marked, the
// order page links to the open packing, and that packing opens again.
test('packing: an order shipped mid-packing stays in the queue to be finished', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const stamp = Date.now().toString(36)
  const product = await makeProduct(request, token, `E2E shipped ${stamp}`)
  const number = `E2E-SHIP-${stamp}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      line_items: [{ sku_id: product.skuId, name: 'E2E shipped line', quantity: 2, price_minor_units: 100 }],
    },
  })
  let sessionId = ''
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    sessionId = session.id
    await api(request, token, `/packing-sessions/${session.id}/refund`, {
      method: 'POST', body: { line_item_id: order.line_items[0].id, quantity: 1, reason: 'Damaged in storage' },
    })
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'PATCH', body: { status: 'shipped' } })

    await page.goto(`/sales-orders/${order.sales_order.id}`)
    const notice = page.getByRole('status').filter({ hasText: 'Shipped while still being packed' })
    await expect(notice).toBeVisible()
    await expect(notice.getByRole('link', { name: 'Finish packing' })).toHaveAttribute('href', `/packing/${session.id}`)

    await page.goto('/packing')
    const row = page.getByRole('button', { name: new RegExp(`#${number}`) })
    await expect(row).toContainText('Shipped – finish packing')
    await row.click()
    await expect(page.getByTestId('pack-line').filter({ hasText: 'E2E shipped line' })).toContainText('Refunded × 1')
  } finally {
    if (sessionId) await api(request, token, `/packing-sessions/${sessionId}/reset`, { method: 'POST' }).catch(() => undefined)
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
  }
})
