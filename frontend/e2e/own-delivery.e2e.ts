import { test, expect, api, keepSetting, keepModules, API_BASE_URL } from './fixtures'

// The shop's own deliveries against the real backend (migrations 902-903):
// a shipping method mapped to Own delivery in the Shipping setup gives its
// orders the own label instead of a carrier's and shows the own-delivery card instead;
// the backend refuses a label for it too; the deliveries page opens for a
// day.
interface Warehouse { id: string }
interface Product { id: string }
interface ProductDetail { variants: { skus?: { id: string; sku_code: string }[] }[] }
interface SalesOrderDetail { sales_order: { id: string } }
interface MethodMapping { id: string; shipping_method: string }

const run = Date.now().toString(36)
const method = `e2e_own_van_${run}`

test('an own-delivery order gets its own label, no carrier label, and shows the delivery card', async ({ page, request, token }) => {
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
      shipping: { first_name: 'E2E', last_name: 'Own', address_1: 'Damrak 1', postcode: '1012 LG', city: 'Amsterdam', country: 'NL' },
      line_items: [{ sku_id: sku!.id, name: 'E2E frozen box', quantity: 1, price_minor_units: 100 }],
    },
  })
  try {
    // Shipping setup: map the method to the Own delivery carrier, through
    // the link packing gives for an unmapped method.
    await page.goto(`/shipping?map=${method}`)
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText(method)
    await dialog.getByLabel('Carrier').selectOption('own')
    await expect(dialog.getByTestId('mapping-provider')).toHaveText(['1Own delivery'])
    await dialog.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByTestId('mapping-row').filter({ hasText: method })).toContainText('Own delivery')
    await expect.poll(async () => (await api<{ own_delivery_methods: string[] }>(request, token, '/deliveries/settings', { method: 'GET' })).own_delivery_methods)
      .toContain(method)
    await page.screenshot({ path: 'e2e-screenshots/own-delivery-settings.png', fullPage: true })

    // The order shows the own-delivery card; its label button makes the
    // own label right away, with no carrier step.
    await page.goto(`/sales-orders/${order.sales_order.id}`)
    await expect(page.getByTestId('local-delivery-card')).toContainText('You deliver this order yourself')
    await page.getByRole('button', { name: 'Create label' }).click()
    // Staff confirm the address (and how many packages) before it prints.
    const label = page.getByRole('dialog', { name: 'Own delivery label' })
    await label.getByRole('button', { name: 'Print label' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(page.getByRole('button', { name: /Print label|Retry print/ })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/own-delivery-order.png', fullPage: true })

    // The backend refuses a carrier label for it as well.
    const res = await request.fetch(`${API_BASE_URL}/shipping/shipments`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      data: { sales_order_id: order.sales_order.id, connection_id: '00000000-0000-0000-0000-000000000000', carrier: 1, recipient: { person: 'E2E', street: 'Damrak', city: 'Amsterdam', cc: 'NL' } },
    })
    expect(res.status()).toBe(422)
    expect((await res.json()).error.code).toBe('OWN_DELIVERY_NO_CARRIER_LABEL')

    // It gets the shop's own A6 label instead, printed like any other.
    const own = await api<{ id: string; barcode: string; carrier: number }>(request, token, `/shipping/sales-orders/${order.sales_order.id}/own-delivery-label`, { method: 'POST' })
    expect(own.carrier).toBe(9001)
    expect(own.barcode).toMatch(/^OWN/)
    const pdf = await request.fetch(`${API_BASE_URL}/shipping/shipments/${own.id}/label`, { headers: { Authorization: `Bearer ${token}` } })
    expect(pdf.status()).toBe(200)
    expect(pdf.headers()['content-type']).toContain('application/pdf')
    const again = await api<{ id: string }>(request, token, `/shipping/sales-orders/${order.sales_order.id}/own-delivery-label`, { method: 'POST' })
    expect(again.id).toBe(own.id)

    // The deliveries page opens on a day and steps through the URL.
    await page.goto('/deliveries?date=2026-12-12')
    await expect(page.getByRole('heading', { name: /Dec 12/ })).toBeVisible()
    await page.getByRole('button', { name: 'Next day' }).click()
    await expect(page).toHaveURL(/date=2026-12-13/)
    await page.screenshot({ path: 'e2e-screenshots/deliveries-day.png', fullPage: true })
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    const mappings = await api<MethodMapping[]>(request, token, '/shipping/method-mappings', { method: 'GET' }).catch(() => [])
    for (const m of mappings.filter(x => x.shipping_method === method)) {
      await api(request, token, `/shipping/method-mappings/${m.id}`, { method: 'DELETE' }).catch(() => undefined)
    }
    await restore()
    await restoreModules()
  }
})
