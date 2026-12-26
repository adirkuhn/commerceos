import { test, expect, api, makeProduct, API_BASE_URL } from './fixtures'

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
      line_items: [{ sku_id: product.skuId, name: 'E2E refunded item', quantity: 1, price_minor_units: 545, total_minor_units: 545 }],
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

interface RefundToPayList { refunds: { refund: { id: string; sales_order_id: string; route: string; send_modes: string[]; dispatch_state: string } }[] }

// Staff send a WooCommerce refund waiting by hand to the shop. The local
// stack has no WooCommerce shop to refund in, so the refund is a real one
// of a manual order (no route: the API refuses to send it, and the list
// offers no send buttons), shown in the list as a WooCommerce refund that
// may be sent; the send itself is answered here, as the API answers it.
// The line carries its total: an order made through the API is not priced
// from price_minor_units (the refund would be €0.00).
test('refunds to pay: send a WooCommerce refund waiting by hand through the gateway', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const stamp = Date.now().toString(36)
  const product = await makeProduct(request, token, `E2E refund send ${stamp}`)
  const number = `E2E-RTS-${stamp}`
  const item = 'E2E item to send'
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      billing: { first_name: 'Ada', last_name: 'Example' },
      line_items: [{ sku_id: product.skuId, name: item, quantity: 1, price_minor_units: 545, total_minor_units: 545 }],
    },
  })
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/refund`, {
      method: 'POST', body: { line_item_id: order.line_items[0].id, quantity: 1, reason: 'Out of stock' },
    })
    await api(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })
    const list = await api<RefundToPayList>(request, token, '/sales-order-refunds?state=by_hand&per_page=100', { method: 'GET' })
    const refund = list.refunds.map(r => r.refund).find(r => r.sales_order_id === order.sales_order.id)
    expect(refund, 'the refund waits by hand').toBeDefined()
    if (!refund) return
    expect(refund.send_modes, 'a manual order has no channel to send to').toEqual([])
    await expect(api(request, token, `/sales-orders/${order.sales_order.id}/refunds/${refund.id}/send`, { method: 'POST', body: { mode: 'gateway' } }))
      .rejects.toThrow(/422.*SALES_ORDER_REFUND_SEND_UNSUPPORTED/)

    const headers = { 'content-type': 'application/json', 'access-control-allow-origin': '*' }
    const asWoo = { route: 'woocommerce', send_modes: ['gateway', 'record'] }
    const sent: unknown[] = []
    await page.route(url => url.origin === new URL(API_BASE_URL).origin && url.pathname.endsWith('/sales-order-refunds'), async route => {
      const res = await route.fetch()
      const body = await res.json() as { data: RefundToPayList }
      for (const r of body.data.refunds) if (r.refund.id === refund.id && sent.length === 0) Object.assign(r.refund, asWoo)
      await route.fulfill({ response: res, body: JSON.stringify(body) })
    })
    await page.route(url => url.origin === new URL(API_BASE_URL).origin && url.pathname.endsWith(`/refunds/${refund.id}/send`), async route => {
      if (route.request().method() !== 'POST') return route.fallback()
      sent.push(route.request().postDataJSON())
      await route.fulfill({ status: 200, headers, body: JSON.stringify({ data: { ...refund, ...asWoo, dispatch_state: 'pending', send_mode: 'gateway', send_modes: [] }, error: null }) })
    })

    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await page.goto('/refunds-to-pay?state=by_hand')
    const row = page.locator('tr', { hasText: `#${number}` })
    await expect(row.getByRole('button', { name: `Record the refund for ${item} in WooCommerce, paying the customer yourself` })).toBeVisible()
    await row.getByRole('button', { name: `Send the refund for ${item} to WooCommerce to pay back through the payment gateway` }).click()
    const confirm = page.getByRole('alertdialog')
    await expect(confirm).toContainText('Pay €5.45 back to Ada Example through WooCommerce?')
    await expect(confirm).toContainText('payment gateway')
    await confirm.getByRole('button', { name: 'Send through gateway' }).click()

    await expect.poll(() => sent).toEqual([{ mode: 'gateway' }])
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
  }
})

// #295 part 3: a refund paid automatically through WooCommerce that the
// shop no longer has when it is read again (the Revolut plugin deletes a
// refund Revolut refused) waits on Refunds to pay to be checked by hand,
// saying so, and staff may send it again. The local stack has no shop, so
// the list's answer for a real by-hand refund is shaped as the API answers
// for one that disappeared.
test('refunds to pay: a WooCommerce refund gone when read again says so and may be sent again', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const stamp = Date.now().toString(36)
  const product = await makeProduct(request, token, `E2E refund gone ${stamp}`)
  const number = `E2E-RTG-${stamp}`
  const item = 'E2E item gone'
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      billing: { first_name: 'Ada', last_name: 'Example' },
      line_items: [{ sku_id: product.skuId, name: item, quantity: 1, price_minor_units: 545, total_minor_units: 545 }],
    },
  })
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/refund`, {
      method: 'POST', body: { line_item_id: order.line_items[0].id, quantity: 1, reason: 'Out of stock' },
    })
    await api(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })
    const list = await api<RefundToPayList>(request, token, '/sales-order-refunds?state=by_hand&per_page=100', { method: 'GET' })
    const refund = list.refunds.map(r => r.refund).find(r => r.sales_order_id === order.sales_order.id)
    expect(refund, 'the refund waits by hand').toBeDefined()
    if (!refund) return

    const gone = {
      route: 'woocommerce', dispatch_state: 'check_by_hand', check_outcome: 'disappeared', send_modes: ['gateway', 'record'],
      can_try_again: true, recheck_due_at: '2026-12-28T09:00:00Z', rechecked_at: '2026-12-28T09:01:00Z',
      last_error: 'the refund 1:901 is gone from the channel when it was read again', channel_refund_reference: '',
    }
    await page.route(url => url.origin === new URL(API_BASE_URL).origin && url.pathname.endsWith('/sales-order-refunds'), async route => {
      const res = await route.fetch()
      const body = await res.json() as { data: RefundToPayList }
      for (const r of body.data.refunds) if (r.refund.id === refund.id) Object.assign(r.refund, gone)
      await route.fulfill({ response: res, body: JSON.stringify(body) })
    })

    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await page.goto('/refunds-to-pay?state=by_hand')
    const row = page.locator('tr', { hasText: `#${number}` })
    await expect(row).toContainText('Check by hand')
    await expect(row).toContainText('the refund is gone in WooCommerce: the payment provider may have refused it')
    await expect(row).not.toContainText('Last answer')
    await expect(row.getByRole('button', { name: `Send the refund for ${item} to WooCommerce to pay back through the payment gateway` })).toBeVisible()
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
  }
})
