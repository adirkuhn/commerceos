import { test, expect, api, keepModules, makeProduct } from './fixtures'

// Handover against the real backend (migration 910): an own-delivery order
// is packed and gets its own label, shows up ready on a courier's desk,
// is scanned in by order number and handed over (the order is then
// assigned to the courier and marked Shipped by the scheduler); scanning
// it again is refused with the blocking scan alert. The packing Delete
// label button cancels a label after asking.
interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string; status?: string } }
interface PackingSession { id: string }

const run = Date.now().toString(36)

test('a packed own-delivery order is handed over to a courier', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })

  const method = `e2e_handover_${run}`
  const mapping = await api<Id>(request, token, '/shipping/method-mappings', {
    method: 'POST', body: { shipping_method: method, carrier: 'own', providers: ['internal'] },
  })
  const courierName = `E2E Handover ${run}`
  const courier = await api<Id>(request, token, '/deliveries/couriers', {
    method: 'POST',
    body: {
      name: courierName, kind: 'person', email: '', phone: '+31 6 0000 0000', currency_code: 'EUR', vat_rate_basis_points: 0,
      default_rate: { fixed_minor: 300, per_km_minor: 0 }, method_rates: [], active: true,
    },
  })
  const product = await makeProduct(request, token, `E2E parcel ${run}`)
  const number = `E2E-HO-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'E2E own delivery',
      shipping: { first_name: 'E2E', last_name: 'Handover', address_1: 'Teststraat 1', postcode: '1012 LG', city: 'Amsterdam', country: 'NL' },
      line_items: [{ sku_id: product.skuId, name: 'E2E parcel', quantity: 1, price_minor_units: 500 }],
    },
  })
  const orderId = order.sales_order.id
  try {
    const session = await api<PackingSession>(request, token, `/sales-orders/${orderId}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })
    await api(request, token, `/shipping/sales-orders/${orderId}/own-delivery-label`, { method: 'POST' })

    // The menu: Warehouse > Handover, the courier among the handlers.
    await page.goto('/handover')
    await page.getByTestId('handover-handler').filter({ hasText: courierName }).click()
    await expect(page).toHaveURL(new RegExp(`handler=courier%3A${courier.id}`))
    const ready = page.getByRole('region', { name: 'Ready to hand over' })
    await expect(ready).toContainText(`#${number}`)

    const scan = page.getByRole('textbox', { name: 'Scan a label' })
    await scan.fill(number)
    await scan.press('Enter')
    const basket = page.getByRole('region', { name: 'This handover' })
    await expect(basket).toContainText(`#${number}`)
    await page.screenshot({ path: 'e2e-screenshots/handover-desk.png', fullPage: true })
    await basket.getByRole('button', { name: `Hand 1 package to ${courierName}` }).click()
    await expect(page.getByText(`1 package handed to ${courierName}.`)).toBeVisible()
    await expect(page.getByRole('region', { name: 'Handed over today' })).toContainText(`#${number}`)

    // Scanning it again is refused, blocking, until acknowledged.
    await scan.fill(number)
    await scan.press('Enter')
    const alert = page.getByRole('dialog')
    await expect(alert).toContainText('already handed over')
    await alert.getByRole('button', { name: 'OK' }).click()
    await expect(scan).toBeFocused()

    // The scheduler assigns it to the courier and ships it.
    await expect.poll(async () => (await api<SalesOrderDetail>(request, token, `/sales-orders/${orderId}`, { method: 'GET' })).sales_order.status,
      { timeout: 30_000 }).toBe('shipped')
  } finally {
    await api(request, token, '/deliveries/assignments/remove', { method: 'POST', body: { sales_order_ids: [orderId] } }).catch(() => undefined)
    await api(request, token, `/sales-orders/${orderId}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/deliveries/couriers/${courier.id}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/shipping/method-mappings/${mapping.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
    await restoreModules()
  }
})

test('the Packed tab deletes a label after asking', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  const method = `e2e_dellabel_${run}`
  const mapping = await api<Id>(request, token, '/shipping/method-mappings', {
    method: 'POST', body: { shipping_method: method, carrier: 'own', providers: ['internal'] },
  })
  const product = await makeProduct(request, token, `E2E parcel ${run}`)
  const number = `E2E-DL-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'E2E own delivery',
      shipping: { first_name: 'E2E', last_name: 'Label', address_1: 'Teststraat 2', postcode: '1012 LG', city: 'Amsterdam', country: 'NL' },
      line_items: [{ sku_id: product.skuId, name: 'E2E parcel', quantity: 1, price_minor_units: 500 }],
    },
  })
  const orderId = order.sales_order.id
  try {
    const session = await api<PackingSession>(request, token, `/sales-orders/${orderId}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })
    await api(request, token, `/shipping/sales-orders/${orderId}/own-delivery-label`, { method: 'POST' })

    await page.goto('/packing?queue=packed')
    await page.getByTestId('packed-order').filter({ hasText: `#${number}` }).click()
    await page.getByRole('button', { name: 'Delete label' }).click()
    const ask = page.getByRole('alertdialog')
    await expect(ask).toContainText('Cancel this label?')
    await ask.getByRole('button', { name: 'Delete label' }).click()
    await expect(page.getByText('Label cancelled.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Create label' })).toBeVisible()
  } finally {
    await api(request, token, `/sales-orders/${orderId}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/shipping/method-mappings/${mapping.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
    await restoreModules()
  }
})
