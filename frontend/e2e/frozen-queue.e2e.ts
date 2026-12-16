import { test, expect, api, keepModules, makeProduct } from './fixtures'

// The picking/packing queues' Regular / Frozen split against the real
// backend: an order going by an own-delivery shipping method (mapped to the
// internal provider, like cb_frozen_delivery) leaves the Regular tab and
// shows on the Frozen tab, under "No delivery appointment" until booked
// (an order made through the API has no appointment).
interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string } }

const run = Date.now().toString(36)

test('an own-delivery order moves from the regular queue to the frozen one', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')

  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })

  const method = `e2e_frozen_${run}`
  const mapping = await api<Id>(request, token, '/shipping/method-mappings', {
    method: 'POST', body: { shipping_method: method, carrier: 'own', providers: ['internal'] },
  })
  const product = await makeProduct(request, token, `E2E ice cream ${run}`)
  const number = `E2E-FRZ-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'E2E frozen delivery',
      line_items: [{ sku_id: product.skuId, name: 'E2E ice cream', quantity: 1, price_minor_units: 500 }],
    },
  })
  try {
    await page.goto('/packing')
    const queue = page.getByRole('tablist', { name: 'Queue' })
    await expect(queue.getByRole('tab', { name: 'Regular' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByText(`#${number}`)).toHaveCount(0)

    await queue.getByRole('tab', { name: 'Frozen' }).click()
    await expect(page).toHaveURL(/queue=frozen/)
    await expect(page.getByText(`#${number}`)).toBeVisible()
    await expect(page.getByTestId('appointment-group').filter({ hasText: 'No delivery appointment' })).toBeVisible()

    // The day chips narrow the list; Not scheduled keeps this order.
    const days = page.getByRole('group', { name: 'Delivery day' })
    await days.getByRole('button', { name: /^No delivery appointment/ }).click()
    await expect(page).toHaveURL(/date=none/)
    await expect(page.getByText(`#${number}`)).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/frozen-packing-queue.png', fullPage: true })

    // Refresh keeps the tab and the day; the picking queue splits the same way.
    await page.reload()
    await expect(page.getByText(`#${number}`)).toBeVisible()
    await page.goto('/picking?queue=frozen')
    await expect(page.getByText(`#${number}`)).toBeVisible()

    // Opening the order to pack it stays on the Frozen tab and its day.
    await page.goto('/packing?queue=frozen&date=none')
    await page.getByText(`#${number}`).click()
    await expect(page).toHaveURL(/\/packing\/[^?]+\?queue=frozen&date=none$/)
    await expect(queue.getByRole('tab', { name: 'Frozen' })).toHaveAttribute('aria-selected', 'true')

    // Packed closes the order and shows its own list.
    await queue.getByRole('tab', { name: 'Packed' }).click()
    await expect(page).toHaveURL(/\/packing\?queue=packed$/)
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/shipping/method-mappings/${mapping.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
    await restoreModules()
  }
})
