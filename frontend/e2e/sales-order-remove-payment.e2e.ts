import { test, expect, API_BASE_URL } from './fixtures'
import type { Page } from '@playwright/test'

// #282: "Remove payment" on an order's Payment card, the reverse of Mark
// as paid. The order and the server's answer are served from fixtures;
// the removal itself is caught, not sent.
const API_ORIGIN = new URL(API_BASE_URL).origin
const ORDER_ID = '7d3f2a10-5b8e-4c1a-9f0e-2b6c8d4e2820'
const json = (data: unknown) => ({ status: 200, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify({ data, error: null }) })

const order = (paid: boolean) => ({
  sales_order: {
    id: ORDER_ID, tenant_id: 't', source: 'manual', external_order_id: ORDER_ID, number: 'CO-2820',
    status: paid ? 'processing' : 'awaiting_payment', payment_status: paid ? 'paid' : 'awaiting_payment',
    date_paid: paid ? '2026-12-10T10:00:00Z' : null, payment_method: 'cash', payment_method_title: 'Cash',
    currency_code: 'EUR', warehouse_id: 'wh-e2e', customer_note: '', discount_total_minor_units: 0, shipping_total_minor_units: 0,
    tax_total_minor_units: 0, total_minor_units: 1210, occurred_at: '2026-12-10T10:00:00Z', created_at: '2026-12-10T10:00:00Z', fulfilled: false,
    billing: { first_name: 'Jan', last_name: 'Voorbeeld', company: '', address_1: 'Hoofdstraat 1', postcode: '1234 AB', city: 'Utrecht', country: 'NL' },
    shipping: { first_name: 'Jan', last_name: 'Voorbeeld', company: '', address_1: 'Hoofdstraat 1', postcode: '1234 AB', city: 'Utrecht', country: 'NL' },
  },
  line_items: [], payments: [],
})

const removal = (allowed: boolean) => ({
  allowed, code: allowed ? '' : 'SALES_ORDER_PAYMENT_CHANNEL_OWNED', message: allowed ? '' : 'WooCommerce keeps it',
  invoice_id: 'inv-2820', invoice_number: '2026-0282', invoice_payment_ids: ['pay-2820'],
})

async function serve(page: Page, allowed: boolean) {
  let paid = true
  let removed = 0
  const at = (path: string) => (url: URL) => url.origin === API_ORIGIN && url.pathname.endsWith(`/sales-orders/${ORDER_ID}${path}`)
  await page.route(at(''), route => route.fulfill(json(order(paid))))
  await page.route(at('/payment'), async route => {
    if (route.request().method() !== 'DELETE') return route.fallback()
    removed++
    paid = false
    await route.fulfill(json(order(false).sales_order))
  })
  await page.route(at('/payment-removal'), route => route.fulfill(json(removal(allowed))))
  await page.route(at('/activities'), route => route.fulfill(json({ activities: [] })))
  await page.route(at('/line-changes'), route => route.fulfill(json({ changes: [] })))
  await page.route(at('/bol-shipment-confirmations'), route => route.fulfill(json([])))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes(`/shipping/sales-orders/${ORDER_ID}`), route => route.fulfill(json([])))
  return { removed: () => removed }
}

test('a paid order\'s payment is removed after confirming, its invoice payment with it', async ({ page }) => {
  const api = await serve(page, true)
  await page.goto(`/sales-orders/${ORDER_ID}`)

  await page.getByRole('button', { name: 'Remove payment' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('2026-0282')
  await page.screenshot({ path: 'e2e-screenshots/sales-order-remove-payment.png', fullPage: true })
  await dialog.getByRole('button', { name: 'Remove payment' }).click()

  await expect(page.getByRole('button', { name: 'Mark as paid' })).toBeVisible()
  expect(api.removed()).toBe(1)
  await expect(page.getByRole('button', { name: 'Remove payment' })).toHaveCount(0)
})

test('a payment that cannot go shows the reason on a disabled action', async ({ page }) => {
  await serve(page, false)
  await page.goto(`/sales-orders/${ORDER_ID}`)

  const button = page.getByRole('button', { name: 'Remove payment' })
  await expect(button).toBeDisabled()
  await expect(button).toHaveAccessibleDescription(/WooCommerce/)
})
