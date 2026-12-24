import { test, expect, API_BASE_URL } from './fixtures'

// #295 (Part 1, PR 2): the issue's example. The order came to 32.70 and
// was paid in full; Product B (5.45) was refunded in packing. The invoice
// leaves Product B out -- 27.25, of it 25.00 net and 2.25 VAT -- and has
// the 32.70 received; once the refund is paid back it has a -5.45 payment
// naming the refund, and nothing is left to settle. The invoice is served
// from a stand-in: an issued invoice is permanent and takes a real number.
const API_ORIGIN = new URL(API_BASE_URL).origin
const INVOICE_ID = 'e2e-net-of-refunds'
const ORDER_ID = '3b0c9e44-1f6a-4d2b-8e5c-7a9d2f1e2951'
const REFUND_ID = 'c2e8a6d4-9b1f-4e3a-8d7c-5f4b3a2e2951'
const reply = (data: unknown) => ({ status: 200, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data, error: null }) })

const line = (id: string, description: string, gross: number, net: number, vat: number) => ({
  id, description, quantity_milli: 1000, unit_price_minor: gross, vat_code_id: 'v9', vat_rate_basis_points: 900,
  product_id: null, sku_id: null, ledger_account_id: null, amount_minor: gross, net_minor: net, vat_minor: vat,
})

const invoice = (paidBack: boolean) => ({
  id: INVOICE_ID, number: '2099-0295', status: 'issued', external: false, file_name: null, overdue: false,
  credits_invoice_id: null, credits_invoice_number: '', credit_notes: [], customer_id: null, sales_order_id: ORDER_ID,
  bill_to: { name: 'Jan Voorbeeld', attention: '', address_1: 'Hoofdstraat 1', address_2: '', postcode: '1234 AB', city: 'Utrecht', country: 'NL', email: '', vat_number: '' },
  reference: 'CO-2951', currency: 'EUR', prices_include_tax: true, language: 'en', issue_date: '2099-01-05', due_date: '2099-01-05', payment_term_days: 0,
  notes: '', layout_id: null, lines_edited: false, refund_review: false,
  lines: [line('l-a', 'Product A', 1090, 1000, 90), line('l-c', 'Product C', 1635, 1500, 135)],
  totals: { net_minor: 2500, vat_minor: 225, gross_minor: 2725, by_rate: [{ rate_basis_points: 900, net_minor: 2500, vat_minor: 225 }] },
  payments: [
    { id: 'pay-order', paid_on: '2099-01-05', amount_minor: 3270, note: 'Webshop card, order CO-2951', bank_transaction_id: null, bank_link: '', refund: null, created_at: '2099-01-05T10:00:00Z' },
    ...(paidBack ? [{ id: 'pay-back', paid_on: '2099-01-06', amount_minor: -545, note: 'Refund Product B, order CO-2951', bank_transaction_id: null, bank_link: '',
      refund: { id: REFUND_ID, sales_order_id: ORDER_ID, order_number: 'CO-2951', item_name: 'Product B', quantity: 1 }, created_at: '2099-01-06T10:00:00Z' }] : []),
  ],
  settlement: paidBack
    ? { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' }
    : { credited_minor: 0, paid_minor: 3270, balance_minor: -545, state: 'refund_due' },
  created_at: '2099-01-05T10:00:00Z', updated_at: paidBack ? '2099-01-06T10:00:00Z' : '2099-01-05T10:00:00Z',
})

for (const paidBack of [false, true]) {
  test(`an invoice leaves the refunded item out${paidBack ? ' and has its refund paid back as a negative payment' : ', its refund still to pay back'}`, async ({ page }) => {
    await page.route(url => url.origin === API_ORIGIN && url.pathname.includes(`/invoices/${INVOICE_ID}`), async route => {
      const req = route.request()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      const path = new URL(req.url()).pathname
      if (path.endsWith(`/invoices/${INVOICE_ID}`) && req.method() === 'GET') return route.fulfill(reply(invoice(paidBack)))
      if (path.endsWith('/sends') || path.endsWith('/reminders')) return route.fulfill(reply([]))
      return route.continue()
    })
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await page.goto(`/invoices/${INVOICE_ID}`)

    const sheet = page.getByRole('article')
    await expect(sheet).toContainText('Product A')
    await expect(sheet).toContainText('Product C')
    await expect(sheet).not.toContainText('Product B')
    await expect(sheet).toContainText(/27[.,]25/)
    await expect(sheet).toContainText(/25[.,]00/)
    await expect(sheet).toContainText(/2[.,]25/)

    const payments = page.getByRole('region', { name: 'Payments' })
    await expect(payments).toContainText(/32[.,]70/)
    if (!paidBack) {
      await expect(payments).toContainText(/To pay back\s*€\s?5[.,]45/)
      await page.screenshot({ path: 'e2e-screenshots/invoice-net-of-refunds-due.png', fullPage: true })
      return
    }
    await expect(payments).toContainText(/-€\s?5[.,]45/)
    await expect(payments).toContainText(/Settled\s*€\s?0[.,]00/)
    await expect(payments.getByRole('link', { name: 'Refund of Product B' })).toHaveAttribute('href', `/refunds/${REFUND_ID}`)
    await expect(payments.getByRole('link', { name: 'Order CO-2951' })).toHaveAttribute('href', `/sales-orders/${ORDER_ID}`)
    await page.screenshot({ path: 'e2e-screenshots/invoice-net-of-refunds-paid-back.png', fullPage: true })
  })
}
