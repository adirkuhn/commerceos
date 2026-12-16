import { test, expect, API_BASE_URL } from './fixtures'
import type { Page } from '@playwright/test'

// Resting the pointer on a record's name shows a card about it, with a link
// to the record. The records are answered by stand-ins, so nothing is made
// or changed in the shop.
const API_ORIGIN = new URL(API_BASE_URL).origin
const headers = { 'content-type': 'application/json', 'access-control-allow-origin': '*' }

const invoice = {
  id: 'e2e-inv-1', number: '2026-9001', status: 'issued', external: false, file_name: null, overdue: false, reminders_sent: 0,
  credits_invoice_id: null, credits_invoice_number: '', credit_notes: [], customer_id: 'e2e-cust-1', sales_order_id: 'e2e-order-1',
  recurring_invoice_id: null, currency: 'EUR', prices_include_tax: false, language: 'en', reference: 'PO-7', notes: '',
  bill_to: { name: 'Beispiel GmbH (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: 'DE', email: '', vat_number: '' },
  issue_date: '2026-11-01', due_date: '2026-11-15', payment_term_days: 14, lines: [], payments: [],
  totals: { net_minor: 2500, vat_minor: 525, gross_minor: 3025, by_rate: [] },
  settlement: { state: 'open', credited_minor: 0, paid_minor: 0, balance_minor: 3025 }, workflow_id: null, layout_id: null,
  created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-01T10:00:00Z',
}
const customer = {
  id: 'e2e-cust-1', tenant_id: 't', display_name: 'Beispiel GmbH (e2e)', email: 'kontakt@example.com', first_name: '', last_name: '',
  client_number: '42', billing: { city: 'Berlin', phone: '' }, is_paying_customer: true,
}

async function stand_ins(page: Page) {
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/modules'), async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const response = await route.fetch()
    const body = await response.json()
    body.data = body.data.map((m: { id: string }) => (m.id === 'invoices' ? { ...m, enabled: true } : m))
    await route.fulfill({ response, json: body, headers: { ...response.headers(), 'access-control-allow-origin': '*' } })
  })
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/invoices') && !url.pathname.includes('workflows'), route =>
    route.request().method() === 'GET' ? route.fulfill({ status: 200, headers, body: JSON.stringify({ data: [invoice], error: null }) }) : route.continue())
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/invoices/e2e-inv-1'), route =>
    route.fulfill({ status: 200, headers, body: JSON.stringify({ data: invoice, error: null }) }))
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/customers/e2e-cust-1'), route =>
    route.fulfill({ status: 200, headers, body: JSON.stringify({ data: customer, error: null }) }))
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  await stand_ins(page)
})

test('a customer’s card in the invoice list, and its link', async ({ page }) => {
  await page.goto('/invoices')
  const row = page.getByRole('row').filter({ hasText: '2026-9001' })
  await row.getByText('Beispiel GmbH (e2e)').hover()

  const card = page.getByRole('dialog', { name: 'Beispiel GmbH (e2e)' })
  await expect(card).toBeVisible()
  await expect(card).toContainText('kontakt@example.com')
  await expect(card).toContainText('Berlin')
  await page.screenshot({ path: 'e2e-screenshots/hover-card-customer.png' })

  await card.getByRole('link', { name: 'Open customer' }).click()
  await expect(page).toHaveURL(/\/customers\/e2e-cust-1$/)
})

test('the invoice list gives its own invoices no card', async ({ page }) => {
  // A list never cards its own records: the row opens the invoice.
  await page.goto('/invoices')
  const row = page.getByRole('row').filter({ hasText: '2026-9001' })
  await row.getByText('2026-9001').hover()
  await page.waitForTimeout(800)
  await expect(page.getByRole('dialog', { name: '2026-9001' })).toHaveCount(0)

  await row.getByText('2026-9001').click()
  await expect(page).toHaveURL(/\/invoices\/e2e-inv-1$/)
})
