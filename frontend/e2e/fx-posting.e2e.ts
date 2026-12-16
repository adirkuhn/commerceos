import { test as base, expect, api, mintToken, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// A sales invoice in another currency than the shop's: it is booked at the
// rate of its issue date, and the payment at its own date's rate books the
// difference as an exchange gain. Postings are permanent, so this runs on a
// throwaway test shop (e2e/test-shop.ts), purged afterwards.

const test = base.extend<object, { shopId: string }>({
  shopId: [async ({}, use) => {
    if (!CONFIGURED) {
      await use('')
      return
    }
    const id = createTestShop()
    try {
      await use(id)
    } finally {
      purgeTestShop(id)
    }
  }, { scope: 'worker' }],
  token: async ({ shopId }, use) => { await use(shopId ? mintToken('customer_owner', shopId) : '') },
})

type Mod = { id: string; enabled: boolean }
type VatCode = { id: string; kind: string; active: boolean; rate_basis_points: number }
type Invoice = { id: string; status: string; exchange_rate: string | null; gross_in_shop_currency: number | null }
type Line = { ledger_account_id: string; debit_minor: number; credit_minor: number; foreign_currency: string | null; foreign_amount_minor: number | null }
type Entry = { id: string; kind: string; lines: Line[] }
type Account = { id: string; role: string }

test.describe('documents in another currency', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(3 * 60_000)

  test('a USD invoice is booked at its rate and its payment books the exchange difference', async ({ page, request, token }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const call = <T,>(path: string, method = 'GET', body?: unknown) => api<T>(request, token, path, { method, body })

    for (const id of ['contacts', 'sales', 'invoices', 'financial']) {
      const mods = await call<Mod[]>('/settings/modules')
      if (!mods.find(m => m.id === id)?.enabled) await call(`/settings/modules/${id}`, 'PUT', { enabled: true })
    }
    await page.goto('/settings/chart')
    await page.getByRole('button', { name: 'Set up chart of accounts' }).click()
    // A new chart is held: nothing is posted until bookkeeping is started.
    await page.getByRole('button', { name: 'Start bookkeeping' }).click()
    await expect(page.getByTestId('chart-held')).toHaveCount(0)
    const accounts = await call<Account[]>('/ledger-accounts')
    const role = (r: string) => accounts.find(a => a.role === r)!.id
    expect(accounts.some(a => a.role === 'exchange_result'), 'a new chart has an exchange result account').toBe(true)

    // 1 EUR = 1.10 USD in November, 1.00 USD in December.
    await call('/fx/rates/USD/2025-11-01', 'PUT', { rate_micros: 1_100_000 })
    await call('/fx/rates/USD/2025-12-01', 'PUT', { rate_micros: 1_000_000 })

    const vat = (await call<VatCode[]>('/vat-codes')).find(c => c.kind === 'sales' && c.active && c.rate_basis_points === 2100)!
    const draft = await call<Invoice>('/invoices', 'POST', {
      bill_to: { name: 'Jan Voorbeeld', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' }, currency: 'USD', issue_date: '2025-11-10',
      lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: vat.id }],
    })

    await page.goto(`/invoices/${draft.id}`)
    await expect(page.getByText('Takes the exchange rate of its date when issued.')).toBeVisible()
    await page.getByRole('button', { name: 'Issue invoice' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Issue invoice' }).click()
    await expect(page.getByText('1 EUR = 1.1 USD')).toBeVisible()
    const issued = await call<Invoice>(`/invoices/${draft.id}`)
    expect(issued.exchange_rate).toBe('1.1')
    expect(issued.gross_in_shop_currency).toBe(11000)

    const entries = (type: string, id: string) => call<Entry[]>(`/journal-entries?source_type=${type}&source_id=${id}`)
    await expect.poll(async () => (await entries('sales_invoice', draft.id)).length, { timeout: 30_000 }).toBe(1)
    const sale = (await entries('sales_invoice', draft.id))[0]
    const debtors = sale.lines.find(l => l.ledger_account_id === role('debtors'))!
    expect(debtors).toMatchObject({ debit_minor: 11000, foreign_currency: 'USD', foreign_amount_minor: 12100 })

    const paid = await call<{ payments: { id: string }[] }>(`/invoices/${draft.id}/payments`, 'POST', { paid_on: '2025-12-05', amount_minor: 12100 })
    const paymentId = paid.payments[0].id
    await expect.poll(async () => (await entries('invoice_payment', paymentId)).length, { timeout: 30_000 }).toBe(1)
    const payment = (await entries('invoice_payment', paymentId))[0]
    expect(payment.lines.find(l => l.ledger_account_id === role('debtors'))).toMatchObject({ credit_minor: 11000 })
    expect(payment.lines.find(l => l.ledger_account_id === role('exchange_result'))).toMatchObject({ credit_minor: 1100 })

    await page.goto(`/bookkeeping/entries/${payment.id}`)
    await expect(page.getByTestId('foreign-amount').first()).toContainText('121')
  })
})
