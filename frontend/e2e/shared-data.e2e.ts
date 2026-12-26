import { test, expect, api, mintToken, CONFIGURED } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// Stage 2 of the merge: the data invoices and bookkeeping need from the
// company, customers and suppliers, plus the VAT (set up per country) and
// the chart of accounts behind the Financial module. Each test puts back
// what it changed (the chart itself is never set up here: that happens
// once per shop).

type Profile = Record<string, unknown> & { updated_at?: string }

test.describe('company profile', () => {
  let saved: Profile
  test.beforeEach(async ({ request }) => {
    saved = await api<Profile>(request, mintToken(), '/settings/company-profile', { method: 'GET' })
  })
  test.afterEach(async ({ request }) => {
    const { updated_at: _ignored, ...input } = saved
    await api(request, mintToken(), '/settings/company-profile', { method: 'PUT', body: input })
  })

  test('keeps the BIC, website and small business scheme', async ({ page }) => {
    await page.goto('/settings')
    await page.getByLabel('BIC').fill('abna nl2a')
    await page.getByLabel('Website').fill('example.com')
    const kor = page.getByRole('checkbox', { name: /small business scheme/i })
    if (await kor.isChecked()) await kor.click()
    await kor.click()
    await page.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByRole('status')).toContainText('Saved')

    await page.reload()
    await expect(page.getByLabel('BIC')).toHaveValue('ABNANL2A')
    await expect(page.getByLabel('Website')).toHaveValue('https://example.com')
    await expect(page.getByRole('checkbox', { name: /small business scheme/i })).toBeChecked()
    await page.screenshot({ path: 'e2e-screenshots/company-bank-details.png', fullPage: true })
  })
})

test.describe('customer invoicing', () => {
  let id = ''
  test.afterEach(async ({ request }) => {
    if (id) await api(request, mintToken(), `/customers/${id}`, { method: 'DELETE' })
  })

  test('a customer keeps how it is invoiced', async ({ page, request }) => {
    const c = await api<{ id: string }>(request, mintToken(), '/customers', { method: 'POST', body: { first_name: 'Jan', last_name: 'Voorbeeld (e2e)' } })
    id = c.id

    await page.goto(`/customers/${id}?edit=1`)
    await page.getByLabel('Attention of').fill('Accounts')
    await page.getByLabel('Customer IBAN').fill('nl91 abna 0417 1643 00')
    await page.getByLabel('Payment term (days)').fill('14')
    await page.getByLabel('Language', { exact: true }).selectOption('nl')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByLabel('Attention of')).toHaveCount(0)

    const after = await api<{ invoicing: Record<string, unknown> }>(request, mintToken(), `/customers/${id}`, { method: 'GET' })
    expect(after.invoicing).toEqual({ attention: 'Accounts', reminder_email: '', iban: 'NL91ABNA0417164300', payment_term_days: 14, language: 'nl' })
  })
})

test.describe('supplier details', () => {
  let id = ''
  test.afterEach(async ({ request }) => {
    if (id) await api(request, mintToken(), `/suppliers/${id}`, { method: 'DELETE' })
  })

  test('a supplier keeps its address, tax ids and bank account', async ({ page, request }) => {
    const s = await api<{ id: string }>(request, mintToken(), '/suppliers', { method: 'POST', body: { name: 'Crème Supplies (e2e)', status: 'active' } })
    id = s.id

    await page.goto(`/suppliers/${id}`)
    await page.getByLabel('City').fill('Utrecht')
    await page.getByLabel('VAT number').fill('nl 1234.5678.2b01')
    await page.getByLabel('IBAN').fill('NL91ABNA0417164300')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('button', { name: 'Add supplier' })).toBeVisible()

    const list = await api<{ id: string; details: Record<string, string> }[]>(request, mintToken(), '/suppliers', { method: 'GET' })
    const after = list.find(x => x.id === id)
    expect(after?.details).toMatchObject({ city: 'Utrecht', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })
  })
})

// Turning Invoices and Financial off would pull them from under every spec
// running at the same time, so this runs in a throwaway shop of its own,
// where both start off.
const ownShop = test.extend<object, { shopId: string }>({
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

ownShop.describe('VAT codes and chart of accounts', () => {
  ownShop('VAT is set up by country; Financial brings the chart of accounts', async ({ page, request, token }) => {
    const modules = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    expect(modules.filter(m => m.id === 'invoices' || m.id === 'financial').map(m => m.enabled)).toEqual([false, false])

    // VAT needs no module: pick the country and import (again is harmless).
    await page.goto('/settings/vat-codes')
    await page.getByLabel('Country').selectOption('NL')
    await page.getByRole('button', { name: /^(Import|Update) VAT$/ }).click()
    const sales = page.getByRole('table', { name: 'Sales' })
    await expect(sales.getByRole('row').filter({ hasText: '1a' })).toHaveCount(1)
    await expect(sales.getByText('Default')).toHaveCount(1)
    await expect(page.getByRole('table', { name: 'Purchases' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/vat-codes.png', fullPage: true })
    await expect(page.getByRole('button', { name: 'Chart of accounts' })).toHaveCount(0)

    await page.getByRole('button', { name: 'Modules' }).click()
    await page.getByRole('switch', { name: 'Invoices' }).click()
    await expect(page.getByRole('switch', { name: 'Invoices' })).toBeChecked()
    await page.getByRole('switch', { name: 'Financial' }).click()
    await expect(page.getByRole('switch', { name: 'Financial' })).toBeChecked()
    await page.getByRole('button', { name: 'Chart of accounts' }).click()
    await expect(page.getByRole('heading', { name: 'Chart of accounts' })).toBeVisible()
    const setUp = await api<{ setup: unknown }>(request, token, '/chart', { method: 'GET' })
    if (setUp.setup === null) {
      await expect(page.getByRole('radio', { name: /RGS/ })).toBeChecked()
      await expect(page.getByRole('checkbox', { name: /Kantoorkosten/ })).toBeChecked()
      await expect(page.getByRole('button', { name: 'Set up chart of accounts' })).toBeEnabled()
    }
    await page.screenshot({ path: 'e2e-screenshots/chart-of-accounts.png', fullPage: true })
  })
})
