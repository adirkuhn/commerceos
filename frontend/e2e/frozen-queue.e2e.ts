import { test, expect, api, keepSetting, keepModules } from './fixtures'

// The picking/packing queues' Regular / Frozen split against the real
// backend: an order with a product in a cold-chain category leaves the
// Regular tab and shows on the Frozen tab, under "No delivery appointment"
// (an order made through the API has no booked delivery).
interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string } }

const run = Date.now().toString(36)

test('a frozen order moves from the regular queue to the frozen one', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')

  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })
  const restoreSettings = await keepSetting(request, '/deliveries/settings')

  const category = await api<Id>(request, token, '/pms/categories', { method: 'POST', body: { name: `E2E Frozen ${run}` } })
  const product = await api<Id>(request, token, '/pms/products', { method: 'POST', body: { name: `E2E ice ${run}`, status: 'active', category_id: category.id } })
  const variant = await api<Id>(request, token, `/pms/products/${product.id}/variants`, { method: 'POST', body: { name: 'Default' } })
  const sku = await api<Id>(request, token, `/pms/variants/${variant.id}/skus`, {
    method: 'POST', body: { sku_code: `E2E-ICE-${run}`, price_minor_units: 500, currency_code: 'EUR', status: 'active' },
  })
  const number = `E2E-FRZ-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      line_items: [{ sku_id: sku.id, name: 'E2E ice cream', quantity: 1, price_minor_units: 500 }],
    },
  })
  try {
    const settings = await api<{ own_delivery_methods: string[]; cold_chain_category_ids: string[] }>(request, token, '/deliveries/settings', { method: 'GET' })
    await api(request, token, '/deliveries/settings', {
      method: 'PUT', body: { ...settings, cold_chain_category_ids: [...settings.cold_chain_category_ids, category.id] },
    })

    await page.goto('/packing')
    const queue = page.getByRole('tablist', { name: 'Queue' })
    await expect(queue.getByRole('tab', { name: 'Regular' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByText(`#${number}`)).toHaveCount(0)

    await queue.getByRole('tab', { name: 'Frozen' }).click()
    await expect(page).toHaveURL(/queue=frozen/)
    await expect(page.getByText(`#${number}`)).toBeVisible()
    await expect(page.getByTestId('appointment-group').filter({ hasText: 'No delivery appointment' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/frozen-packing-queue.png', fullPage: true })

    // Refresh keeps the tab; the picking queue splits the same way.
    await page.reload()
    await expect(page.getByText(`#${number}`)).toBeVisible()
    await page.goto('/picking?queue=frozen')
    await expect(page.getByText(`#${number}`)).toBeVisible()
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await restoreSettings()
    await api(request, token, `/pms/products/${product.id}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/pms/categories/${category.id}`, { method: 'DELETE' }).catch(() => undefined)
    await restoreModules()
  }
})
