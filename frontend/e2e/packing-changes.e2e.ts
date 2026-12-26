import { test, expect, api, makeProduct } from './fixtures'

interface Warehouse { id: string }
interface Id { id: string }
interface SalesOrderDetail { sales_order: { id: string }; line_items: { id: string; sku_id: string | null }[] }

// A refunded or replaced line must not look packed (#297): the packer sees
// not to pack it, or which product goes in instead, and the review lists
// every change. The session is reset, not completed: no refund is issued.
test('packing: a refunded and a replaced line say what to do, and the review lists them', async ({ page, request, token }) => {
  const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  test.skip(!warehouse, 'tenant needs a warehouse')
  const stamp = Date.now().toString(36)
  const refundedProduct = await makeProduct(request, token, `E2E refunded ${stamp}`)
  const replacedProduct = await makeProduct(request, token, `E2E replaced ${stamp}`)
  const replacement = await makeProduct(request, token, `E2E replacement ${stamp}`)
  const number = `E2E-CHG-${stamp}`
  const order = await api<SalesOrderDetail>(request, token, '/sales-orders', {
    method: 'POST',
    body: {
      number, status: 'processing', warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
      line_items: [
        { sku_id: refundedProduct.skuId, name: 'E2E refunded line', quantity: 2, price_minor_units: 100 },
        { sku_id: replacedProduct.skuId, name: 'E2E replaced line', quantity: 1, price_minor_units: 100 },
      ],
    },
  })
  const lineFor = (skuId: string) => order.line_items.find(li => li.sku_id === skuId)!.id
  let sessionId = ''
  try {
    const session = await api<Id>(request, token, `/sales-orders/${order.sales_order.id}/packing`, { method: 'POST' })
    sessionId = session.id
    await api(request, token, `/packing-sessions/${session.id}/refund`, {
      method: 'POST', body: { line_item_id: lineFor(refundedProduct.skuId), quantity: 2, reason: 'Damaged in storage' },
    })
    await api(request, token, `/packing-sessions/${session.id}/substitute-batch`, {
      method: 'POST', body: { line_item_id: lineFor(replacedProduct.skuId), lines: [{ sku_id: replacement.skuId, substitute_quantity: 3, original_quantity_covered: 1 }] },
    })

    await page.goto('/packing')
    await page.getByRole('button', { name: new RegExp(`#${number}`) }).click()

    const refundedLine = page.getByTestId('pack-line').filter({ hasText: 'E2E refunded line' })
    await expect(refundedLine).toContainText('Refunded × 2 – do not pack')
    await expect(refundedLine).toContainText('Reason: Damaged in storage')
    await expect(refundedLine).not.toContainText('2/2')

    const replacedLine = page.getByTestId('pack-line').filter({ hasText: 'E2E replaced line' })
    await expect(replacedLine).toContainText('Replaced by')
    await expect(replacedLine.getByTestId('pack-replacement')).toContainText(`3 × E2E replacement ${stamp}`)
    await expect(replacedLine.getByTestId('pack-replacement')).toContainText(replacement.skuCode)

    await page.getByRole('button', { name: 'Complete', exact: true }).click()
    const changes = page.getByRole('region', { name: 'Changes to this order' })
    await expect(changes).toContainText('E2E refunded line')
    await expect(changes).toContainText(`3 × E2E replacement ${stamp}`)
    await expect(page.getByText('Every line is fully packed.')).toHaveCount(0)
    // Telling the customer (#297): the block is there for refunds and
    // replacements, whatever the shop's message setup says about it.
    await expect(page.getByRole('region', { name: 'Message the customer' })).toBeVisible()
  } finally {
    if (sessionId) await api(request, token, `/packing-sessions/${sessionId}/reset`, { method: 'POST' }).catch(() => undefined)
    await api(request, token, `/sales-orders/${order.sales_order.id}`, { method: 'DELETE' }).catch(() => undefined)
    for (const p of [refundedProduct, replacedProduct, replacement]) await p.remove()
  }
})
