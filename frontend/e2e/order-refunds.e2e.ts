import { test, expect, API_BASE_URL } from './fixtures'
import type { Page } from '@playwright/test'

// #295 (Part 1): an item refunded in packing leaves a refund on the order,
// "To pay back" until the shop marks it paid. The order (as packing left
// it: one line refunded, its refund open) and the server's answers are
// served from fixtures; the mark-paid call is caught, not sent.
const API_ORIGIN = new URL(API_BASE_URL).origin
const ORDER_ID = '3b0c9e44-1f6a-4d2b-8e5c-7a9d2f1e2950'
const REFUND_ID = 'c2e8a6d4-9b1f-4e3a-8d7c-5f4b3a2e2950'
const json = (data: unknown) => ({ status: 200, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify({ data, error: null }) })

const salesOrder = (openRefund: number) => ({
  id: ORDER_ID, tenant_id: 't', source: 'manual', external_order_id: ORDER_ID, number: 'CO-2950',
  status: 'processing', payment_status: 'paid', date_paid: '2026-12-20T10:00:00Z', payment_method: 'cash', payment_method_title: 'Cash',
  currency_code: 'EUR', warehouse_id: 'wh-e2e', customer_note: '', discount_total_minor_units: 0, shipping_total_minor_units: 0,
  tax_total_minor_units: 0, total_minor_units: 1635, occurred_at: '2026-12-20T10:00:00Z', created_at: '2026-12-20T10:00:00Z', fulfilled: false,
  needs_manual_refund_review: openRefund > 0, open_refund_minor_units: openRefund,
  billing: { first_name: 'Jan', last_name: 'Voorbeeld', company: '', address_1: 'Hoofdstraat 1', postcode: '1234 AB', city: 'Utrecht', country: 'NL' },
  shipping: { first_name: 'Jan', last_name: 'Voorbeeld', company: '', address_1: 'Hoofdstraat 1', postcode: '1234 AB', city: 'Utrecht', country: 'NL' },
})

const refund = (paidOn: string | null) => ({
  id: REFUND_ID, sales_order_id: ORDER_ID, line_item_id: 'li-b', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
  currency_code: 'EUR', state: paidOn ? 'paid' : 'open', reason: 'out of stock', created_at: '2026-12-21T09:00:00Z',
  ...(paidOn ? { paid_on: paidOn, reference: 'BANK-2950' } : {}),
})

async function serve(page: Page) {
  let paidOn: string | null = null
  let marked: unknown = null
  const at = (path: string) => (url: URL) => url.origin === API_ORIGIN && url.pathname.endsWith(`/sales-orders/${ORDER_ID}${path}`)
  await page.route(at(''), route => route.fulfill(json({
    sales_order: salesOrder(paidOn ? 0 : 545), payments: [], refunds: [refund(paidOn)],
    line_items: [{ id: 'li-b', sku_id: 'sku-b', name: 'Product B', sku_code: 'B-1', barcode: '', quantity: 1, price_minor_units: 545,
      subtotal_minor_units: 545, subtotal_tax_minor_units: 0, total_minor_units: 545, total_tax_minor_units: 0, refunded_quantity: 1, refunded_amount_minor_units: 545 }],
  })))
  await page.route(at(`/refunds/${REFUND_ID}/mark-paid`), async route => {
    marked = route.request().postDataJSON()
    paidOn = (marked as { paid_on: string }).paid_on
    await route.fulfill(json(refund(paidOn)))
  })
  await page.route(at('/activities'), route => route.fulfill(json({ activities: [] })))
  await page.route(at('/line-changes'), route => route.fulfill(json({ changes: [] })))
  await page.route(at('/bol-shipment-confirmations'), route => route.fulfill(json([])))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes(`/shipping/sales-orders/${ORDER_ID}`), route => route.fulfill(json([])))
  return { marked: () => marked }
}

test('a refund from packing shows on the order as to pay back until it is marked paid', async ({ page }) => {
  const api = await serve(page)
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  await page.goto(`/sales-orders/${ORDER_ID}`)

  const card = page.getByRole('region', { name: 'Refunds' })
  await expect(card).toContainText('Product B')
  await expect(card).toContainText(/-€\s?5[.,]45/)
  await expect(card).toContainText('To pay back')
  await expect(card).toContainText(/Refund to pay\s*€\s?5[.,]45/)
  await page.screenshot({ path: 'e2e-screenshots/order-refunds-open.png', fullPage: true })

  await card.getByRole('button', { name: 'Mark the refund for Product B as paid' }).click()
  const dialog = page.getByRole('dialog', { name: 'Refund paid back' })
  await dialog.getByLabel('Paid back on').fill('2026-12-22')
  await dialog.getByLabel('Reference (optional)').fill('BANK-2950')
  await dialog.getByRole('button', { name: 'Mark as paid' }).click()

  await expect(dialog).toHaveCount(0)
  expect(api.marked()).toEqual({ paid_on: '2026-12-22', reference: 'BANK-2950' })
  await expect(card).toContainText('Paid back')
  await expect(card).not.toContainText('Refund to pay')
  await expect(card.getByRole('button', { name: /Mark the refund/ })).toHaveCount(0)
  await expect(card).toContainText(/Net paid\s*€\s?10[.,]90/)
})

test('the order list narrows to orders with a refund to pay', async ({ page }) => {
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/sales-orders'), route => {
    const refundOnly = new URL(route.request().url()).searchParams.get('refund') === 'open'
    return route.fulfill(json({ sales_orders: refundOnly ? [salesOrder(545)] : [], total: refundOnly ? 1 : 0 }))
  })
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  await page.goto('/sales-orders')

  await page.getByRole('button', { name: 'Refund to pay' }).click()
  await expect(page).toHaveURL(/refund=open/)
  await expect(page.locator('tr', { hasText: '#CO-2950' })).toContainText(/Refund to pay:\s*€\s?5[.,]45/)
})
