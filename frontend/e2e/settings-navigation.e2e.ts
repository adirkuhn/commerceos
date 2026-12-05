import { test, expect } from './fixtures'

// The Settings sidebar: sections under their groups, each still on its
// own /settings/<section> URL, and the settings search. Only reads.
test('sections sit under their groups and keep their URLs', async ({ page }) => {
  await page.goto('/settings')
  const nav = page.getByRole('navigation', { name: 'Settings' })
  await expect(nav.getByRole('group', { name: 'Company' }).getByRole('button', { name: 'Localization' })).toBeVisible()
  await expect(nav.getByRole('group', { name: 'Warehouse' }).getByRole('button', { name: 'Inventory rules' })).toBeVisible()
  await expect(nav.getByRole('group', { name: 'Account' }).getByRole('button', { name: 'Notifications' })).toBeVisible()

  await nav.getByRole('group', { name: 'Sales & documents' }).getByRole('button', { name: 'Pricing' }).click()
  await expect(page).toHaveURL(/\/settings\/pricing$/)
  await expect(page.getByRole('heading', { name: 'Pricing', exact: true }).first()).toBeVisible()

  await page.goto('/settings/vat-codes')
  await expect(page.getByRole('button', { name: 'VAT', exact: true })).toHaveAttribute('aria-current', 'page')
})

test('search finds a section by what it holds and opens it from the keyboard', async ({ page }) => {
  await page.goto('/settings')
  const search = page.getByRole('searchbox', { name: 'Search settings' })

  await search.fill('iban')
  const company = page.getByRole('option').filter({ hasText: 'Company' })
  await expect(company).toContainText('IBAN')
  await search.press('Escape')
  await expect(search).toHaveValue('')
  await expect(page.getByRole('group', { name: 'Company' })).toBeVisible()

  await search.fill('time zone')
  await search.press('Enter')
  await expect(page).toHaveURL(/\/settings\/localization$/)
  await expect(page.getByRole('heading', { name: 'Localization' })).toBeVisible()

  await search.fill('nothing like this')
  await expect(page.getByText('No settings match “nothing like this”')).toBeVisible()
})

test('inventory rules show only settings that are saved', async ({ page }) => {
  await page.goto('/settings/inventory')
  await expect(page.getByRole('heading', { name: 'Inventory rules' })).toBeVisible()
  await expect(page.getByText('FEFO settings')).toHaveCount(0)
  await expect(page.getByText('Overstock threshold (%)')).toHaveCount(0)
})
