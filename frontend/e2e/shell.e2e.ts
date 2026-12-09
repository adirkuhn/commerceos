import { test, expect, api, mintToken } from './fixtures'

// The app shell: grouped sidebar, page titles, account menu, keyboard
// shortcuts, the search box and appearance -- against the real backend.
test.describe('app shell', () => {
  test('sidebar groups navigate and the title follows', async ({ page, request }) => {
    // Reports is a module the shop may have switched off; turn it on for
    // this test and put it back as it was.
    const token = mintToken()
    const modules = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    const reportsWasOn = modules.find(m => m.id === 'reports')?.enabled ?? false
    if (!reportsWasOn) await api(request, token, '/settings/modules/reports', { method: 'PUT', body: { enabled: true } })
    try {
      await sidebarGroupsNavigate(page)
    } finally {
      if (!reportsWasOn) await api(request, mintToken(), '/settings/modules/reports', { method: 'PUT', body: { enabled: false } })
    }
  })

  async function sidebarGroupsNavigate(page: import('@playwright/test').Page) {
    await page.goto('/')
    const nav = page.getByRole('navigation', { name: 'Main' })

    await nav.getByRole('button', { name: 'Customers' }).click()
    await expect(page).toHaveURL(/\/customers$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Customers' })).toBeVisible()
    await expect(nav.getByRole('button', { name: 'Customers' })).toHaveAttribute('aria-current', 'page')

    // One Reports link; the reports list themselves beside the report.
    await nav.getByRole('button', { name: 'Reports' }).click()
    await expect(page).toHaveURL(/\/reports$/)
    await page.getByRole('navigation', { name: 'Reports' }).getByRole('button', { name: 'Sales Trends' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Reports: Sales Trends' })).toBeVisible()
    await expect(nav.getByRole('button', { name: 'Reports' })).toHaveAttribute('aria-current', 'page')
  }

  test('Shift and a letter jumps to a page, and can be turned off', async ({ page }) => {
    await page.goto('/')
    await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible()
    await page.keyboard.press('Shift+P')
    await expect(page).toHaveURL(/\/products$/)

    // Typing a capital in a field never jumps.
    await page.keyboard.press('ControlOrMeta+k')
    await page.keyboard.press('Shift+O')
    await expect(page).toHaveURL(/\/products$/)
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Account: Owner' }).click()
    await page.getByRole('menuitemcheckbox', { name: 'Keyboard shortcuts (Shift + letter)' }).click()
    await page.keyboard.press('Shift+O')
    await page.waitForTimeout(200)
    await expect(page).toHaveURL(/\/products$/)

    await page.getByRole('button', { name: 'Account: Owner' }).click()
    await page.getByRole('menuitemcheckbox', { name: 'Keyboard shortcuts (Shift + letter)' }).click()
    await page.keyboard.press('Shift+O')
    await expect(page).toHaveURL(/\/sales-orders$/)
  })

  test('the search box finds pages and real records, and lists all results', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/')
    await page.keyboard.press('ControlOrMeta+k')
    const search = page.getByRole('combobox', { name: 'Search everything...' })
    await expect(search).toBeFocused()
    await expect(page.getByRole('group', { name: 'Go to' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/search-empty.png' })

    await search.fill('supp')
    await expect(page.getByRole('option', { name: 'Suppliers (⇧S)' })).toHaveAttribute('aria-selected', 'true')
    await page.screenshot({ path: 'e2e-screenshots/search-typing.png' })
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/suppliers$/)
    await expect(page.getByRole('listbox')).toBeHidden()

    await page.keyboard.press('ControlOrMeta+k')
    await search.fill('su')
    await page.getByRole('option', { name: 'All results for “su”' }).click()
    await expect(page).toHaveURL(/\/search\?q=su$/)
    await expect(page.getByRole('heading', { level: 1, name: 'Search' })).toBeVisible()
    await expect(page.getByRole('button', { name: /^All/ })).toHaveAttribute('aria-pressed', 'true')
    await page.screenshot({ path: 'e2e-screenshots/search-all-results.png' })
  })

  test('on a phone the search opens over the top bar', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/')
    await page.getByRole('button', { name: 'Search', exact: true }).click()
    const search = page.getByRole('combobox', { name: 'Search everything...' })
    await expect(search).toBeFocused()
    await expect(page.getByRole('group', { name: 'Go to' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/search-phone.png' })
    await page.getByRole('button', { name: 'Close search' }).click()
    await expect(search).toBeHidden()
  })

  test('account menu does not sign out on first click', async ({ page }) => {
    await page.goto('/')
    await page.getByRole('button', { name: 'Account: Owner' }).click()
    await expect(page.getByRole('menu')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('menu')).toBeHidden()
    await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible()
  })

  test('appearance choice survives a reload', async ({ page }) => {
    await page.goto('/')
    const html = page.locator('html')
    await expect(html).not.toHaveClass(/dark/)

    await page.getByRole('button', { name: 'Appearance: Light' }).click()
    await expect(page.getByRole('button', { name: 'Appearance: Dark' })).toBeVisible()
    await expect(html).toHaveClass(/dark/)

    await page.reload()
    await expect(html).toHaveClass(/dark/)
  })

  test('a personal look survives a reload and can go back to the shop default', async ({ page }) => {
    await page.goto('/')
    const html = page.locator('html')
    await page.getByRole('button', { name: 'Account: Owner' }).click()
    await page.getByRole('menuitemradio', { name: 'Graphite' }).click()
    await expect(html).toHaveClass(/look-graphite/)

    await page.reload()
    await expect(html).toHaveClass(/look-graphite/)

    await page.getByRole('button', { name: 'Account: Owner' }).click()
    await page.getByRole('menuitemradio', { name: 'Shop default' }).click()
    await expect(html).not.toHaveClass(/look-graphite/)
  })
})
