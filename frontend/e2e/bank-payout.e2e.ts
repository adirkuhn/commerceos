import { test as base, expect, api, mintToken, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// A payout from a payment provider is booked as gross, fee and net: the
// net moves from the provider account and the fee it kept goes on the
// payment fees account. Postings are permanent, so this runs on a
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
type Account = { id: string; role: string }
type BankAccount = { id: string; name: string }
type Tx = { id: string; amount_minor: number; payout_of: string | null; linked_minor: number }
type Line = { ledger_account_id: string; debit_minor: number; credit_minor: number }
type Entry = { id: string; lines: Line[] }

test.describe('payouts from a payment provider', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(3 * 60_000)

  test('books a payout as gross, fee and net, and undoing it removes the fee', async ({ page, request, token }) => {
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
    const fees = accounts.find(a => a.role === 'payment_fees')
    expect(fees, 'a new chart has a payment fees account').toBeTruthy()

    const main = await call<BankAccount>('/bank-accounts', 'POST', { name: 'Main', kind: 'bank', iban: null, currency: 'EUR', active: true })
    const stripe = await call<BankAccount>('/bank-accounts', 'POST', { name: 'Stripe', kind: 'payment_provider', provider: 'stripe', currency: 'EUR', active: true })
    const today = new Date().toISOString().slice(0, 10)
    const payout = await call<Tx>(`/bank-accounts/${main.id}/transactions`, 'POST', {
      booking_date: today, amount_minor: 9700, counterparty_name: 'Stripe', counterparty_iban: '', description: 'STRIPE PAYOUT',
    })

    await page.goto(`/bank/${main.id}`)
    await page.getByRole('row').filter({ hasText: 'STRIPE PAYOUT' }).click()
    const panel = page.getByRole('dialog', { name: 'Match transaction' })
    await panel.getByRole('button', { name: 'Stripe', exact: true }).click()
    await expect(panel.getByText(/only the net amount is booked/)).toBeVisible()
    await panel.getByLabel('Kept by the provider').fill('3,00')
    await expect(panel.getByText('€100.00')).toBeVisible()
    await panel.getByRole('button', { name: 'Book payout' }).click()
    await expect(panel.getByText('Transfer · Stripe')).toBeVisible()
    await page.keyboard.press('Escape')

    const stripeTxs = await call<Tx[]>(`/bank-transactions?account_id=${stripe.id}`)
    const fee = stripeTxs.find(t => t.payout_of === payout.id)!
    expect(fee).toMatchObject({ amount_minor: -300, linked_minor: -300 })

    const entries = (id: string) => call<Entry[]>(`/journal-entries?source_type=bank_transaction&source_id=${id}`)
    await expect.poll(async () => (await entries(fee.id)).length, { timeout: 30_000 }).toBe(1)
    expect((await entries(fee.id))[0].lines.find(l => l.ledger_account_id === fees!.id)).toMatchObject({ debit_minor: 300 })

    const m = await call<{ allocations: { id: string }[] }>(`/bank-transactions/${payout.id}/matches`)
    await call(`/bank-transactions/${payout.id}/matches/allocations/${m.allocations[0].id}`, 'DELETE')
    expect((await call<Tx[]>(`/bank-transactions?account_id=${stripe.id}`)).some(t => t.payout_of === payout.id)).toBe(false)
  })
})
