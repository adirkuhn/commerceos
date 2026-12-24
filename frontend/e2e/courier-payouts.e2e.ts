import { test, expect, api, keepModules, makeProduct } from './fixtures'

// Courier pay against the real backend (migrations 904, 911): a courier is
// added with a per-km rate for one shipping method, an order is given to it,
// its km is typed on the courier's statement, a payment is created for it
// (to pay), the order moves to Completed, the payment gets its own page, is
// marked paid with the courier's invoice number and a proof, and is voided.
interface Warehouse { id: string }
interface SalesOrderDetail { sales_order: { id: string; status: string } }
interface Courier { id: string; name: string }

const run = Date.now().toString(36)
const method = `e2e_courier_van_${run}`
const name = `E2E Courier ${run}`

test('a courier is paid for its deliveries in a period', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const product = await makeProduct(request, token, `E2E parcel ${run}`)

  const restoreModules = await keepModules(request)
  await api(request, token, '/settings/modules/shipping', { method: 'PUT', body: { enabled: true } })
  await api(request, token, '/settings/modules/deliveries', { method: 'PUT', body: { enabled: true } })
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number: `E2E-COURIER-${run}`, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      shipping_method: method, shipping_method_title: 'Courier van',
      line_items: [{ sku_id: product.skuId, name: 'E2E parcel', quantity: 1, price_minor_units: 100 }],
    },
  })
  const orderId = order.sales_order.id
  let courierId = ''
  // The statement's amounts are checked below, so show them.
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  try {
    // Add the courier: €3.00 + €0.50/km for the method, 21% VAT.
    await page.goto('/couriers/new')
    await page.getByRole('radio', { name: 'Company' }).click()
    await page.getByLabel('Company name').fill(name)
    await page.getByLabel('Currency').selectOption('EUR')
    await page.getByLabel('VAT on their pay (%)').fill('21')
    // Picked by name: the order above came in with this method.
    await page.getByRole('combobox', { name: 'Add a shipping method' }).click()
    await page.getByRole('option', { name: `Courier van · ${method}` }).click()
    await page.getByLabel('Per delivery for Courier van').fill('3.00')
    await page.getByLabel('Per km for Courier van').fill('0.50')
    await page.screenshot({ path: 'e2e-screenshots/courier-form.png', fullPage: true })
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page).toHaveURL(/\/couriers\/[0-9a-f-]{36}/)
    courierId = page.url().split('/couriers/')[1].split(/[?/]/)[0]

    // Give the order to the courier for 12 December.
    await api(request, token, '/deliveries/assignments', { method: 'POST', body: { sales_order_ids: [orderId], courier_id: courierId, delivery_date: '2026-12-12' } })

    // The statement asks for the km before it can be paid.
    await page.goto(`/couriers/${courierId}?from=2026-12-01&to=2026-12-31`)
    const row = page.getByTestId('statement-line').filter({ hasText: `E2E-COURIER-${run}` })
    await expect(row).toContainText('Km missing')
    await row.getByLabel(/Km for order/).fill('10')
    await row.getByLabel(/Km for order/).press('Enter')
    await expect(row).toContainText('€8.00')
    await expect(row).toContainText('Unpaid')

    // Create a payment for it: no invoice yet, it is to pay.
    await row.getByRole('checkbox').check()
    await expect(page.getByLabel('Selected')).toContainText('€9.68')
    await page.getByRole('button', { name: 'Create payment for 1 shipment' }).click()
    let dialog = page.getByRole('dialog')
    await dialog.getByLabel('Note (optional)').fill(`e2e ${run}`)
    await dialog.getByRole('button', { name: 'Create payment' }).click()
    await expect(page.getByRole('status')).toContainText('Payment created.')
    await expect(row).toContainText('On a payment')
    const payout = page.getByTestId('payout').first()
    await expect(payout).toContainText('To pay')
    await expect(payout).toContainText('€9.68')
    await page.screenshot({ path: 'e2e-screenshots/courier-statement.png', fullPage: true })

    // The scheduler marks the order Completed once the payment exists.
    await expect.poll(async () => (await api<SalesOrderDetail>(request, token, `/sales-orders/${orderId}`, { method: 'GET' })).sales_order.status,
      { timeout: 30_000 }).toBe('completed')

    // Its own page: shipments with the order linked; a refresh stays there.
    await payout.getByRole('link').first().click()
    await expect(page).toHaveURL(/\/couriers\/[0-9a-f-]{36}\/payouts\/[0-9a-f-]{36}$/)
    await page.reload()
    await expect(page.getByTestId('payout-line')).toContainText(`#E2E-COURIER-${run}`)
    await expect(page.getByTestId('payout-status')).toHaveText('To pay')

    // Mark it paid with the courier's invoice number and a proof.
    await page.getByRole('button', { name: 'Mark as paid' }).click()
    dialog = page.getByRole('dialog')
    await dialog.getByLabel('Their invoice number').fill(`INV-${run}`)
    await dialog.getByLabel('Proof of payment (PDF or picture, optional)').setInputFiles({
      name: 'proof.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4\n%%EOF\n'),
    })
    await dialog.getByRole('button', { name: 'Mark as paid' }).click()
    await expect(page.getByRole('status')).toHaveText('Marked paid.')
    await expect(page.getByTestId('payout-status')).toHaveText('Paid')
    await expect(page.getByText(`INV-${run}`)).toBeVisible()
    // The proof is private: it opens in a new tab by a short-lived file link.
    const proof = page.getByRole('button', { name: 'proof.pdf', exact: true })
    await expect(proof).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/courier-payout.png', fullPage: true })
    // A browser shows a PDF tab or downloads it, so wait for the link's
    // request, not for the tab to load, then open that link as the tab did.
    const [link] = await Promise.all([
      page.context().waitForEvent('request', r => /\/file-links\/[^/]+\/proof\.pdf$/.test(r.url())),
      proof.click(),
    ])
    const file = await request.get(link.url())
    expect(file.status()).toBe(200)
    expect(file.headers()['content-type']).toContain('application/pdf')
    await Promise.all(page.context().pages().filter(p => p !== page).map(p => p.close()))

    // Void it: the delivery can be paid again, the order stays Completed.
    await page.getByRole('button', { name: 'Void' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Void' }).click()
    await expect(page.getByTestId('payout-status')).toHaveText('Voided')
    await page.goBack()
    await expect(row).toContainText('Unpaid')
    expect((await api<SalesOrderDetail>(request, token, `/sales-orders/${orderId}`, { method: 'GET' })).sales_order.status).toBe('completed')
  } finally {
    if (courierId) {
      await api(request, token, '/deliveries/assignments/remove', { method: 'POST', body: { sales_order_ids: [orderId] } }).catch(() => undefined)
    }
    await api(request, token, `/sales-orders/${orderId}`, { method: 'DELETE' }).catch(() => undefined)
    if (courierId) await api<Courier>(request, token, `/deliveries/couriers/${courierId}`, { method: 'DELETE' }).catch(() => undefined)
    await product.remove()
    await restoreModules()
  }
})
