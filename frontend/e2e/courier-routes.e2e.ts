import { test, expect, api, keepModules, makeProduct, API_BASE_URL } from './fixtures'

// Couriers on the packing Frozen tab and the delivery day against the real
// backend (migration 909): a frozen order shows "No courier", "Assign
// all" on its appointment group ticks it, the courier bar gives it to a
// courier and the row names them; the delivery day filters on a courier in
// the URL and says whether the route planner is connected, linking to its
// connect form on the Integrations page; without a planner connected a
// route can't be planned (DELIVERY_ROUTING_NOT_CONNECTED).
interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string } }

const run = Date.now().toString(36)

test('a frozen order is given to a courier from the packing queue', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')

  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })
  // Read once the module is on: its routes answer MODULE_OFF while it is off.
  const routing = await api<{ connected: boolean }>(request, token, '/deliveries/routing', { method: 'GET' })

  const method = `e2e_route_${run}`
  const mapping = await api<Id>(request, token, '/shipping/method-mappings', {
    method: 'POST', body: { shipping_method: method, carrier: 'own', providers: ['internal'] },
  })
  const courierName = `E2E Route ${run}`
  const courier = await api<Id>(request, token, '/deliveries/couriers', {
    method: 'POST',
    body: {
      name: courierName, kind: 'person', email: '', phone: '+31 6 0000 0000', currency_code: 'EUR', vat_rate_basis_points: 0,
      default_rate: { fixed_minor: 300, per_km_minor: 0 }, method_rates: [], active: true,
    },
  })
  const product = await makeProduct(request, token, `E2E ice cream ${run}`)
  const number = `E2E-RTE-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'E2E route delivery',
      line_items: [{ sku_id: product.skuId, name: 'E2E ice cream', quantity: 1, price_minor_units: 500 }],
    },
  })
  const orderId = order.sales_order.id
  try {
    await page.goto('/packing?queue=frozen&date=none')
    const row = page.locator('li').filter({ hasText: `#${number}` })
    await expect(row).toContainText('Courier: No courier')

    // "Assign all" ticks the whole appointment group; the bar gives them to the courier.
    const group = page.getByTestId('appointment-group').filter({ hasText: 'No delivery appointment' })
    await group.getByRole('button', { name: 'Assign all' }).click()
    const bar = page.getByTestId('queue-courier-bar')
    await bar.getByLabel('Courier').selectOption({ label: courierName })
    await page.screenshot({ path: 'e2e-screenshots/frozen-courier-bar.png', fullPage: true })
    // Only this test's order: untick the others the group may hold.
    for (const box of await page.getByRole('checkbox', { name: /^Add #.* to pick list$/ }).all()) {
      const label = (await box.getAttribute('aria-label')) ?? ''
      if (!label.includes(number) && await box.isChecked()) await box.uncheck()
    }
    await bar.getByRole('button', { name: 'Assign' }).click()
    await expect(bar.getByRole('status')).toContainText('1 order assigned.')
    await expect(row).toContainText(`Courier: ${courierName}`)

    // The delivery day filters on the courier in the URL and offers the route planner.
    // Only a booking from the shop puts an order on a day (no API sets one), so
    // the day answers with this order as its one stop.
    const day = '2026-12-12'
    const headers = { 'content-type': 'application/json', 'access-control-allow-origin': '*' }
    const stop = {
      sales_order_id: orderId, number, status: 'processing', slot_start: '', slot_end: '', presence_confirmed_at: null,
      recipient: { name: 'E2E Route', company: '', address_1: 'Teststraat 1', address_2: '', postcode: '1012 LG', city: 'Amsterdam', country: 'NL', phone: '', email: '' },
      customer_note: '', has_cold_chain: true,
      lines: [{ name: 'E2E ice cream', sku_id: product.skuId, sku_code: '', quantity: 1, cold_chain: true }],
    }
    await page.route(url => url.origin === new URL(API_BASE_URL).origin && url.pathname.endsWith(`/deliveries/days/${day}`), route =>
      route.fulfill({ status: 200, headers, body: JSON.stringify({ data: { date: day, stops: [stop] }, error: null }) }))
    await page.goto(`/deliveries?date=${day}`)
    await page.getByLabel('Courier').selectOption({ label: courierName })
    await expect(page).toHaveURL(new RegExp(`courier=${courier.id}`))
    await page.reload()
    await expect(page.getByLabel('Courier')).toHaveValue(courier.id)
    const planner = page.getByTestId('route-planner-status')
    await expect(planner).toContainText(routing.connected ? 'Connected' : 'Not connected')
    // Connecting happens on the Integrations page.
    await planner.getByRole('link', { name: 'Set up on the Integrations page' }).click()
    await expect(page).toHaveURL(/\/integrations/)
    await page.getByRole('button', { name: 'Browse integrations' }).click()
    await page.getByRole('button', { name: 'OpenRouteService' }).click()
    await expect(page.getByLabel('API key')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/integrations-openrouteservice.png', fullPage: true })
    await page.screenshot({ path: 'e2e-screenshots/deliveries-route-planner.png', fullPage: true })

    // Without a planner key a route can't be planned.
    if (!routing.connected) {
      const res = await request.fetch(`${API_BASE_URL}/deliveries/routes/2026-12-12/plan`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, data: { courier_id: courier.id },
      })
      expect(res.status()).toBe(409)
      expect((await res.json()).error.code).toBe('DELIVERY_ROUTING_NOT_CONNECTED')
    }
  } finally {
    await api(request, token, '/deliveries/assignments/remove', { method: 'POST', body: { sales_order_ids: [orderId] } }).catch(() => undefined)
    await api(request, token, `/sales-orders/${orderId}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/deliveries/couriers/${courier.id}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/shipping/method-mappings/${mapping.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
    await restoreModules()
  }
})
