import { test as base, expect, api, mintToken, API_BASE_URL, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// Financial > Bank > To classify: a payment typed in on an invoice made
// elsewhere waits for its bank transaction. It shows under Waiting
// payments and is booked elsewhere, on a partner's private account: it
// leaves the list. Postings are permanent, so this runs on a throwaway
// test shop (e2e/test-shop.ts), purged afterwards.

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
type VatCode = { id: string; kind: string; active: boolean }
type Ledger = { id: string }
type Invoice = { id: string }

const CUSTOMER = 'Anna Voorbeeld'

test.describe('to classify', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(2 * 60_000)

  test('a waiting payment is booked elsewhere and leaves the list', async ({ page, request, token }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const call = <T,>(path: string, method = 'GET', body?: unknown) => api<T>(request, token, path, { method, body })
    for (const id of ['contacts', 'invoices', 'financial']) {
      const mods = await call<Mod[]>('/settings/modules')
      if (!mods.find(m => m.id === id)?.enabled) await call(`/settings/modules/${id}`, 'PUT', { enabled: true })
    }
    await page.goto('/settings/chart')
    await page.getByRole('button', { name: 'Set up chart of accounts' }).click()
    await page.getByRole('button', { name: 'Start bookkeeping' }).click()
    await expect(page.getByTestId('chart-held')).toHaveCount(0)
    const privateAccount = await call<Ledger>('/ledger-accounts', 'POST', { code: '1890', name: 'Private Anna', type: 'equity' })

    const vat = (await call<VatCode[]>('/vat-codes')).find(c => c.kind === 'sales' && c.active)
    expect(vat, 'the shop has a sales VAT code').toBeTruthy()
    const number = 'E2E-TC-1'
    const res = await request.post(`${API_BASE_URL}/invoices/external`, {
      headers: { Authorization: `Bearer ${token}` },
      multipart: { invoice: JSON.stringify({
        number, date: '2026-11-01', bill_to: { name: CUSTOMER }, currency: 'EUR',
        lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: vat!.id }],
      }) },
    })
    expect(res.status(), await res.text()).toBe(201)
    const invoice = ((await res.json()) as { data: Invoice }).data
    await call(`/invoices/${invoice.id}/payments`, 'POST', { paid_on: '2026-11-02', amount_minor: 5000, note: 'paid in cash to Anna' })

    await page.goto('/bank')
    await page.getByRole('button', { name: 'To classify' }).click()
    await expect(page).toHaveURL(/\/bank\/to-classify$/)
    await expect(page.getByRole('heading', { name: 'To classify' })).toBeVisible()
    await expect(page.getByLabel('Suspense account')).toContainText('1 waiting payment')

    await page.getByRole('tab', { name: 'Waiting payments' }).click()
    await expect(page).toHaveURL(/tab=payments/)
    const row = page.getByRole('row').filter({ hasText: number })
    await expect(row).toContainText(CUSTOMER)
    await expect(row.getByRole('link', { name: number })).toHaveAttribute('href', `/invoices/${invoice.id}`)

    await row.getByRole('button', { name: 'Book elsewhere' }).click()
    const dialog = page.getByRole('dialog', { name: 'Book elsewhere' })
    await dialog.getByLabel('Account').selectOption(privateAccount.id)
    await dialog.getByRole('button', { name: 'Book' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('row').filter({ hasText: number })).toHaveCount(0)
    await expect(page.getByLabel('Suspense account')).toContainText('0 waiting payments')

    // Refresh keeps the tab.
    await page.reload()
    await expect(page.getByRole('tab', { name: 'Waiting payments' })).toHaveAttribute('aria-selected', 'true')
  })
})
