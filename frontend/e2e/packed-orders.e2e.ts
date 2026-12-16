import { test, expect, api } from './fixtures'

// The packing page's Packed tab against the real backend: an order whose
// packing is finished shows on today's list with who packed it and that it
// has no label yet; picking it opens its items.
interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string } }
interface CompletePackingResult { completed: boolean }

const run = Date.now().toString(36)

test("a packed order shows on today's Packed tab", async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')

  const product = await api<Id>(request, token, '/pms/products', { method: 'POST', body: { name: `E2E packed ${run}`, status: 'active' } })
  const variant = await api<Id>(request, token, `/pms/products/${product.id}/variants`, { method: 'POST', body: { name: 'Default' } })
  const sku = await api<Id>(request, token, `/pms/variants/${variant.id}/skus`, {
    method: 'POST', body: { sku_code: `E2E-PKD-${run}`, price_minor_units: 500, currency_code: 'EUR', status: 'active' },
  })
  const number = `E2E-PKD-${run}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      line_items: [{ sku_id: sku.id, name: 'E2E packed item', quantity: 1, price_minor_units: 500 }],
    },
  })
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    await api(request, token, `/packing-sessions/${session.id}/scan`, { method: 'POST', body: { sku_id: sku.id, quantity: 1 } })
    const done = await api<CompletePackingResult>(request, token, `/packing-sessions/${session.id}/complete`, { method: 'POST', body: {} })
    expect(done.completed).toBe(true)

    await page.goto('/packing')
    await page.getByRole('tablist', { name: 'Queue' }).getByRole('tab', { name: 'Packed' }).click()
    await expect(page).toHaveURL(/queue=packed/)
    const row = page.getByTestId('packed-order').filter({ hasText: `#${number}` })
    await expect(row).toBeVisible()
    await expect(row.getByText('No label yet')).toBeVisible()

    await row.click()
    await expect(page).toHaveURL(/packed=/)
    const scanned = page.getByRole('region', { name: 'Scanned items' }).getByTestId('packed-line')
    await expect(scanned.filter({ hasText: 'E2E packed item' })).toContainText('1 of 1 scanned')
    await page.screenshot({ path: 'e2e-screenshots/packed-orders.png', fullPage: true })

    // Refresh keeps the tab and the order; the day before doesn't list it.
    await page.reload()
    await expect(page.getByRole('region', { name: 'Scanned items' })).toBeVisible()

    // A regular order: gone under Frozen, back under Regular; the search finds it by number.
    await page.getByRole('button', { name: 'Frozen' }).click()
    await expect(page).toHaveURL(/kind=frozen/)
    await expect(page.getByTestId('packed-order').filter({ hasText: `#${number}` })).toHaveCount(0)
    await page.getByRole('button', { name: 'Regular' }).click()
    await expect(page.getByTestId('packed-order').filter({ hasText: `#${number}` })).toBeVisible()
    await page.getByLabel('Order or customer').fill(number)
    await expect(page).toHaveURL(new RegExp(`q=${number}`))
    await expect(page.getByTestId('packed-order')).toHaveCount(1)
    await page.getByLabel('Order or customer').fill('')
    await page.getByRole('button', { name: 'All' }).click()

    await page.getByRole('button', { name: 'Previous day' }).click()
    await expect(page.getByTestId('packed-order').filter({ hasText: `#${number}` })).toHaveCount(0)
  } finally {
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, `/pms/products/${product.id}`, { method: 'DELETE' }).catch(() => undefined)
  }
})
