import { test, expect, api, keepSetting, keepModules, API_BASE_URL } from './fixtures'

// The shop's own deliveries against the real backend (migrations 902-903):
// a shipping method set as own delivery in Settings -> Shipping takes the
// carrier label off its orders and shows the own-delivery card instead;
// the backend refuses a label for it too; the deliveries page opens for a
// day.
interface Warehouse { id: string }
interface Product { id: string }
interface ProductDetail { variants: { skus?: { id: string; sku_code: string }[] }[] }
interface SalesOrderDetail { sales_order: { id: string } }

const run = Date.now().toString(36)
const method = `e2e_own_van_${run}`

test('an own-delivery order gets no carrier label and shows the delivery card', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  const [product] = await api<Product[]>(request, token, '/pms/products?per_page=5', { method: 'GET' })
  const sku = product && (await api<ProductDetail>(request, token, `/pms/products/${product.id}`, { method: 'GET' }))
    .variants.flatMap(v => v.skus ?? []).find(s => s.sku_code)
  test.skip(!warehouse || !sku, 'tenant needs a warehouse and a product with a SKU')

  // Own delivery is its own module on top of Shipping, both off until a shop turns them on.
  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })
  const restore = await keepSetting(request, '/deliveries/settings')
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number: `E2E-OWN-${run}`, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'Own van',
      line_items: [{ sku_id: sku!.id, name: 'E2E frozen box', quantity: 1, price_minor_units: 100 }],
    },
  })
  try {
    // Settings -> Shipping: add the method as own delivery.
    await page.goto('/settings/shipping')
    const section = page.getByRole('heading', { name: 'Own delivery' }).locator('..').locator('..')
    // Picked by name: the order above came in with this method.
    await section.getByRole('combobox', { name: 'Add a shipping method' }).click()
    await section.getByRole('option', { name: `Own van · ${method}` }).click()
    await section.getByRole('button', { name: 'Save' }).click()
    await expect(section.getByRole('status')).toHaveText('Delivery settings saved.')
    await expect.poll(async () => (await api<{ own_delivery_methods: string[] }>(request, token, '/deliveries/settings', { method: 'GET' })).own_delivery_methods)
      .toContain(method)
    await page.screenshot({ path: 'e2e-screenshots/own-delivery-settings.png', fullPage: true })

    // The order shows the own-delivery card and offers no carrier label.
    await page.goto(`/sales-orders/${order.sales_order.id}`)
    await expect(page.getByTestId('local-delivery-card')).toContainText('You deliver this order yourself')
    await expect(page.getByRole('button', { name: 'Create label' })).toHaveCount(0)
    await page.screenshot({ path: 'e2e-screenshots/own-delivery-order.png', fullPage: true })

    // The backend refuses a carrier label for it as well.
    const res = await request.fetch(`${API_BASE_URL}/shipping/shipments`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      data: { sales_order_id: order.sales_order.id, connection_id: '00000000-0000-0000-0000-000000000000', carrier: 1, recipient: { person: 'E2E', city: 'Amsterdam', cc: 'NL' } },
    })
    expect(res.status()).toBe(422)
    expect((await res.json()).error.code).toBe('OWN_DELIVERY_NO_CARRIER_LABEL')

    // The deliveries page opens on a day and steps through the URL.
    await page.goto('/deliveries?date=2026-12-12')
    await expect(page.getByRole('heading', { name: /Dec 12/ })).toBeVisible()
    await page.getByRole('button', { name: 'Next day' }).click()
    await expect(page).toHaveURL(/date=2026-12-13/)
    await page.screenshot({ path: 'e2e-screenshots/deliveries-day.png', fullPage: true })
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await restore()
    await restoreModules()
  }
})
