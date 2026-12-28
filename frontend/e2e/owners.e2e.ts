import { test as base, expect, api, mintToken, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// Bookkeeping > Owners: a VOF adds its two partners (each gets their
// equity accounts) and sets the current year's profit split. Adds
// accounts to the chart, so this runs on a throwaway test shop
// (e2e/test-shop.ts), purged afterwards.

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

test.describe('owners', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(2 * 60_000)

  test('a VOF adds its partners and splits the year', async ({ page, request, token }) => {
    const call = <T,>(path: string, method = 'GET', body?: unknown) => api<T>(request, token, path, { method, body })
    const mods = await call<Mod[]>('/settings/modules')
    if (!mods.find(m => m.id === 'financial')?.enabled) await call('/settings/modules/financial', 'PUT', { enabled: true })
    await page.goto('/settings/chart')
    await page.getByRole('button', { name: 'Set up chart of accounts' }).click()
    await page.getByRole('button', { name: 'Start bookkeeping' }).click()
    await expect(page.getByTestId('chart-held')).toHaveCount(0)

    await page.goto('/bookkeeping')
    await page.getByRole('group', { name: 'Owners' }).getByRole('button', { name: /^Partners/ }).click()
    await expect(page).toHaveURL(/\/bookkeeping\/partners$/)
    await page.getByLabel('Legal form').selectOption('vof')
    await expect(page.getByText('Legal form saved.')).toBeVisible()

    for (const name of ['Anna', 'Bo']) {
      await page.getByRole('button', { name: 'Add partner' }).click()
      const dialog = page.getByRole('dialog', { name: 'New partner' })
      await dialog.getByLabel('Name').fill(name)
      await dialog.getByRole('button', { name: 'Add partner' }).click()
      await expect(page).toHaveURL(/\/bookkeeping\/partners\/[0-9a-f-]{36}$/)
      await expect(page.getByRole('heading', { name })).toBeVisible()
      await expect(page.getByRole('link', { name: new RegExp(`Kapitaal ${name}`) })).toBeVisible()
      await page.getByRole('button', { name: 'Back to partners' }).click()
    }
    await expect(page.getByRole('link', { name: 'Bo' })).toBeVisible()

    await page.getByRole('link', { name: /^Profit split/ }).first().click()
    await expect(page).toHaveURL(/\/bookkeeping\/profit-split\//)
    await page.getByLabel('Share % Anna').fill('60')
    await page.getByLabel('Share % Bo').fill('40')
    await page.getByRole('button', { name: 'Save split' }).click()
    await expect(page.getByText('Profit split saved.')).toBeVisible()

    // Refresh keeps the split.
    await page.reload()
    await expect(page.getByLabel('Share % Anna')).toHaveValue('60')
  })
})
