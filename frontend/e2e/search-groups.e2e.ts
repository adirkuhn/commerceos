import { test, expect, API_BASE_URL } from './fixtures'

// The search box groups what it finds by kind, each under a heading with
// a count and a way to all of that kind; an order's addresses show its
// customer's card. The API is answered by stand-ins, so nothing is made
// or changed in the shop.
const API_ORIGIN = new URL(API_BASE_URL).origin
const headers = { 'content-type': 'application/json', 'access-control-allow-origin': '*' }

const customers = ['1', '2', '3', '4'].map(n => ({
  id: `e2e-cust-${n}`, first_name: 'Jan', last_name: `Voorbeeld ${n}`, display_name: `Jan Voorbeeld ${n} (e2e)`, email: `jan${n}@example.com`,
}))

test('quick search groups results by kind, with counts and a way to all of a kind', async ({ page }) => {
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/search'), route =>
    route.fulfill({ status: 200, headers, body: JSON.stringify({ data: {
      customers, products: [{ id: 'e2e-prod-1', name: 'Carne Seca (e2e)', slug: 'carne-seca' }], suppliers: [], sales_orders: [],
    }, error: null }) }))
  await page.goto('/')

  await page.getByRole('combobox', { name: 'Search everything...' }).fill('voorbeeld')

  const group = page.getByRole('group', { name: 'Customers' })
  await expect(group).toBeVisible()
  await expect(group.getByTestId('search-group-count')).toHaveText('4')
  await expect(group.getByRole('option')).toHaveCount(4)
  await expect(page.getByRole('group', { name: 'Products' }).getByTestId('search-group-count')).toHaveText('1')
  await page.screenshot({ path: 'e2e-screenshots/search-groups.png' })

  await group.getByRole('option', { name: 'Show all customers (4)' }).click()
  await expect(page).toHaveURL(/\/search\?q=voorbeeld&type=customers$/)
  await expect(page.getByRole('region', { name: 'Customers' }).getByRole('heading', { level: 2 })).toContainText('4')
})

test('an order’s billing address shows its customer’s card', async ({ page }) => {
  const billing = { first_name: 'Jan', last_name: 'Voorbeeld', company: 'Beispiel GmbH (e2e)', address_1: 'Marktplatz 2', city: 'Berlin', postcode: '10115', country: 'DE', email: 'jan@example.com' }
  const order = {
    id: 'e2e-order-1', tenant_id: 't', source: 'manual', external_order_id: '', number: 'E2E-1', order_key: '', status: 'processing',
    customer_id: 'e2e-cust-1', billing, shipping: billing, currency_code: 'EUR', discount_total_minor_units: 0, shipping_total_minor_units: 0,
    tax_total_minor_units: 0, total_minor_units: 0, payment_status: 'paid', occurred_at: '2026-11-27T10:00:00Z', created_at: '2026-11-27T10:00:00Z',
  }
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/sales-orders/e2e-order-1'), route =>
    route.request().method() === 'GET'
      ? route.fulfill({ status: 200, headers, body: JSON.stringify({ data: { sales_order: order, line_items: [], payments: [] }, error: null }) })
      : route.continue())
  await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/customers/e2e-cust-1'), route =>
    route.fulfill({ status: 200, headers, body: JSON.stringify({ data: { ...customers[0], display_name: 'Beispiel GmbH (e2e)', billing: { city: 'Berlin' } }, error: null }) }))

  await page.goto('/sales-orders/e2e-order-1')
  await page.getByRole('region', { name: 'Bill to' }).getByText('Beispiel GmbH (e2e)').hover()

  const card = page.getByRole('dialog', { name: 'Beispiel GmbH (e2e)' })
  await expect(card).toBeVisible()
  await expect(card).toContainText('jan1@example.com')
})
