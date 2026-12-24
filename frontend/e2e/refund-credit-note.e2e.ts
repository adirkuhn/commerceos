import { test, expect, API_BASE_URL } from './fixtures'

// #295 (Part 1, PR 3): the issue's example, refunded after the invoice
// was issued. The invoice of 32.70 (paid in full) stays as issued; Product
// B (5.45) refunded in packing gets one draft credit note of -5.45 that
// names the refund. Once the refund is paid back, the -5.45 payment is on
// the invoice, and the credit note shows the refund paid back, linked to
// that payment. Both documents are served from stand-ins: an issued
// invoice is permanent and takes a real number.
const API_ORIGIN = new URL(API_BASE_URL).origin
const INVOICE_ID = 'e2e-refund-credited-invoice'
const NOTE_ID = 'e2e-refund-credit-note'
const ORDER_ID = '4c1d0f55-2a7b-4e3c-9f6d-8b0e3a2f2953'
const REFUND_ID = 'd3f9b7e5-0c2a-4f4b-9e8d-6a5c4b3f2953'
const reply = (data: unknown) => ({ status: 200, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data, error: null }) })

const line = (id: string, description: string, qty: number, gross: number, net: number, vat: number) => ({
  id, description, quantity_milli: qty * 1000, unit_price_minor: Math.abs(gross / qty), vat_code_id: 'v9', vat_rate_basis_points: 900,
  product_id: null, sku_id: null, ledger_account_id: null, amount_minor: gross, net_minor: net, vat_minor: vat,
})
const billTo = { name: 'Jan Voorbeeld', attention: '', address_1: 'Hoofdstraat 1', address_2: '', postcode: '1234 AB', city: 'Utrecht', country: 'NL', email: '', vat_number: '' }

const invoice = (paidBack: boolean) => ({
  id: INVOICE_ID, number: '2099-0296', status: 'issued', external: false, file_name: null, overdue: false,
  credits_invoice_id: null, credits_invoice_number: '', customer_id: null, sales_order_id: ORDER_ID, bill_to: billTo,
  reference: 'CO-2953', currency: 'EUR', prices_include_tax: true, language: 'en', issue_date: '2099-01-05', due_date: '2099-01-05', payment_term_days: 0,
  notes: '', layout_id: null, lines_edited: false, refund_review: false, credited_refunds: [],
  lines: [line('l-a', 'Product A', 2, 2180, 2000, 180), line('l-b', 'Product B', 1, 545, 500, 45), line('l-s', 'Shipping', 1, 545, 500, 45)],
  totals: { net_minor: 3000, vat_minor: 270, gross_minor: 3270, by_rate: [{ rate_basis_points: 900, net_minor: 3000, vat_minor: 270 }] },
  credit_notes: paidBack ? [{ id: NOTE_ID, number: '2099-0297', issue_date: '2099-01-06', gross_minor: -545 }] : [],
  payments: [
    { id: 'pay-order', paid_on: '2099-01-05', amount_minor: 3270, note: 'Webshop card, order CO-2953', bank_transaction_id: null, bank_link: '', refund: null, created_at: '2099-01-05T10:00:00Z' },
    ...(paidBack ? [{ id: 'pay-back', paid_on: '2099-01-07', amount_minor: -545, note: 'Refund Product B, order CO-2953', bank_transaction_id: null, bank_link: '',
      refund: { id: REFUND_ID, sales_order_id: ORDER_ID, order_number: 'CO-2953', item_name: 'Product B', quantity: 1 }, created_at: '2099-01-07T10:00:00Z' }] : []),
  ],
  settlement: paidBack
    ? { credited_minor: -545, paid_minor: 2725, balance_minor: 0, state: 'paid' }
    : { credited_minor: 0, paid_minor: 3270, balance_minor: 0, state: 'paid' },
  created_at: '2099-01-05T10:00:00Z', updated_at: '2099-01-05T10:00:00Z',
})

const creditNote = (paidBack: boolean) => ({
  ...invoice(false), id: NOTE_ID, number: paidBack ? '2099-0297' : '', status: paidBack ? 'issued' : 'draft',
  credits_invoice_id: INVOICE_ID, credits_invoice_number: '2099-0296', sales_order_id: null, issue_date: paidBack ? '2099-01-06' : null, due_date: null,
  lines: [line('cn-b', 'Product B', -1, -545, -500, -45)],
  totals: { net_minor: -500, vat_minor: -45, gross_minor: -545, by_rate: [{ rate_basis_points: 900, net_minor: -500, vat_minor: -45 }] },
  credit_notes: [], payments: [], settlement: null,
  credited_refunds: [{ id: REFUND_ID, sales_order_id: ORDER_ID, order_number: 'CO-2953', item_name: 'Product B', quantity: 1, amount_minor: 545,
    currency: 'EUR', paid_on: paidBack ? '2099-01-07' : null, invoice_payment_id: paidBack ? 'pay-back' : null }],
})

async function serve(page: import('@playwright/test').Page, paidBack: boolean) {
  await page.route(url => url.origin === API_ORIGIN && (url.pathname.includes(`/invoices/${INVOICE_ID}`) || url.pathname.includes(`/invoices/${NOTE_ID}`)), async route => {
    const req = route.request()
    if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
    const path = new URL(req.url()).pathname
    if (path.endsWith(`/invoices/${INVOICE_ID}`) && req.method() === 'GET') return route.fulfill(reply(invoice(paidBack)))
    if (path.endsWith(`/invoices/${NOTE_ID}`) && req.method() === 'GET') return route.fulfill(reply(creditNote(paidBack)))
    if (path.endsWith('/sends') || path.endsWith('/reminders')) return route.fulfill(reply([]))
    return route.continue()
  })
  await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
}

test('a refund after the invoice was issued has one draft credit note of -5.45; the invoice stays 32.70', async ({ page }) => {
  await serve(page, false)
  await page.goto(`/invoices/${INVOICE_ID}`)
  await expect(page.getByRole('article')).toContainText(/32[.,]70/)
  await expect(page.getByRole('article')).toContainText('Product B')

  await page.goto(`/invoices/${NOTE_ID}`)
  await expect(page.getByText(/Credits invoice 2099-0296|2099-0296/).first()).toBeVisible()
  await expect(page.getByText(/-€\s?5[.,]45/).first()).toBeVisible()
  const refunds = page.getByRole('region', { name: 'For refunds' })
  await expect(refunds.getByRole('link', { name: 'Refund of Product B' })).toHaveAttribute('href', `/refunds/${REFUND_ID}`)
  await expect(refunds.getByRole('link', { name: 'Order CO-2953' })).toHaveAttribute('href', `/sales-orders/${ORDER_ID}`)
  await expect(refunds).toContainText('Not paid back yet')
  await page.screenshot({ path: 'e2e-screenshots/refund-credit-note-draft.png', fullPage: true })
})

test('marked paid: the payment back is on the invoice and the credit note shows the refund paid', async ({ page }) => {
  await serve(page, true)
  await page.goto(`/invoices/${INVOICE_ID}`)
  const payments = page.getByRole('region', { name: 'Payments' })
  await expect(payments).toContainText(/-€\s?5[.,]45/)
  await expect(payments).toContainText(/Settled\s*€\s?0[.,]00/)

  await page.goto(`/invoices/${NOTE_ID}`)
  const refunds = page.getByRole('region', { name: 'For refunds' })
  await expect(refunds).toContainText('Paid back on')
  await expect(refunds.getByRole('link', { name: 'Payment on the invoice' })).toHaveAttribute('href', `/invoices/${INVOICE_ID}#payment-pay-back`)
  await page.screenshot({ path: 'e2e-screenshots/refund-credit-note-paid.png', fullPage: true })
})
