import { test as base, expect, api, mintToken, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// Bookkeeping > Owners: a VOF adds its two partners (each gets their
// equity accounts), sets the current year's profit split and keeps a
// fiscal correction on the income-tax page. Adds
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
    // Financial builds on contacts and invoices.
    for (const id of ['contacts', 'invoices', 'financial']) {
      const mods = await call<Mod[]>('/settings/modules')
      if (!mods.find(m => m.id === id)?.enabled) await call(`/settings/modules/${id}`, 'PUT', { enabled: true })
    }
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
      await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
      // Capital, deposits, withdrawals: the chart's own RGS account when it has
      // a free one (the full chart does for partner 1), else a new one named
      // after the partner. Either way each shows by code and name, not by id.
      const named = /^\d+ \S/
      await expect(page.locator('dd').getByRole('link')).toHaveText([named, named, named])
      await page.getByRole('button', { name: 'Back to partners' }).click()
    }
    await expect(page.getByRole('link', { name: 'Bo', exact: true })).toBeVisible()

    await page.getByRole('link', { name: /^Profit split/ }).first().click()
    await expect(page).toHaveURL(/\/bookkeeping\/profit-split\//)
    await page.getByLabel('Share % Anna').fill('60')
    await page.getByLabel('Share % Bo').fill('40')
    await page.getByRole('button', { name: 'Save split' }).click()
    await expect(page.getByText('Profit split saved.')).toBeVisible()

    // Refresh keeps the split.
    await page.reload()
    await expect(page.getByLabel('Share % Anna')).toHaveValue('60')

    // The income-tax page: Anna's figures, with a fiscal correction kept.
    await page.goto('/bookkeeping/income-tax')
    await expect(page.getByRole('heading', { name: 'Profit from the business' })).toBeVisible()
    await page.getByLabel('Partner').selectOption({ label: 'Bo' })
    await expect(page).toHaveURL(/partner=/)
    await page.getByRole('button', { name: 'Add correction' }).click()
    await page.getByLabel('Description of correction 1').fill('Fines')
    await page.getByLabel('Amount of correction 1').fill('50')
    await page.getByRole('button', { name: 'Save corrections' }).click()
    await expect(page.getByText('Corrections saved.')).toBeVisible()
    await page.reload()
    await expect(page.getByLabel('Description of correction 1')).toHaveValue('Fines')

    // Bo's deductions: the hours criterion gives the zelfstandigenaftrek,
    // kept over a reload.
    await expect(page.getByText(/Without the hours criterion/)).toBeVisible()
    await page.getByRole('checkbox', { name: /Worked at least 1225 hours/ }).check()
    await expect(page.getByText(/Without the hours criterion/)).toBeHidden()
    await page.reload()
    await expect(page.getByRole('checkbox', { name: /Worked at least 1225 hours/ })).toBeChecked()

    // The year's tax figures, at their own URL: the shop's own, then the app's again.
    await page.getByRole('link', { name: 'Check or change the figures' }).click()
    await expect(page).toHaveURL(/\/bookkeeping\/income-tax\/figures\?year=/)
    await page.getByLabel('Zelfstandigenaftrek (€)').fill('1000')
    await page.getByRole('button', { name: 'Save these figures' }).click()
    await expect(page.getByText('Figures saved.')).toBeVisible()
    await expect(page.getByText('Your own figures')).toBeVisible()
    await page.getByRole('button', { name: "Use the app's figures" }).click()
    await expect(page.getByText("Back to the app's figures.")).toBeVisible()
  })
})
