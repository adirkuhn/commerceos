import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Modules: turning Marketing off takes its pages out of the
// menu, its page URLs show not-found and its API answers 404; turning it
// back on brings everything back. Restores the module whatever happens.
test.describe('modules', () => {
  // Both tests switch modules of the one shop: never at the same time.
  test.describe.configure({ mode: 'serial' })
  test.beforeEach(async ({ request }) => {
    await api(request, mintToken(), '/settings/modules/sales', { method: 'PUT', body: { enabled: true } })
    await api(request, mintToken(), '/settings/modules/marketing', { method: 'PUT', body: { enabled: true } })
  })
  test.afterEach(async ({ request }) => {
    await api(request, mintToken(), '/settings/modules/sales', { method: 'PUT', body: { enabled: true } })
    await api(request, mintToken(), '/settings/modules/marketing', { method: 'PUT', body: { enabled: true } })
  })

  test('turns Marketing off and on again', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/settings/modules')
    const marketing = page.getByRole('switch', { name: 'Marketing' })
    await expect(marketing).toBeVisible()
    if (!(await marketing.isChecked())) await marketing.click()
    await expect(marketing).toBeChecked()
    await expect(page.getByText('Needed by: Sales channels, Warehouse, Marketing, Reports')).toBeVisible()

    await marketing.click()
    await expect(marketing).not.toBeChecked()
    const nav = page.getByRole('navigation', { name: 'Main' })
    await expect(nav.getByRole('button', { name: 'Marketing' })).toHaveCount(0)
    await page.screenshot({ path: 'e2e-screenshots/modules-marketing-off.png' })

    const res = await request.fetch(`${API_BASE_URL}/promotions`, {
      headers: { Authorization: `Bearer ${mintToken()}` }, ignoreHTTPSErrors: true,
    })
    expect(res.status()).toBe(404)
    expect((await res.json()).error.code).toBe('MODULE_OFF')

    await page.goto('/promotions')
    await expect(page.getByText(/page not found/i)).toBeVisible()

    await page.goto('/settings/modules')
    await page.getByRole('switch', { name: 'Marketing' }).click()
    await expect(page.getByRole('switch', { name: 'Marketing' })).toBeChecked()
    await expect(nav.getByRole('button', { name: 'Marketing' })).toBeVisible()
  })

  test('refuses to turn off a module another one that is on needs', async ({ page, request }) => {
    const token = mintToken()
    const core = await request.fetch(`${API_BASE_URL}/settings/modules/sales`, {
      method: 'PUT', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { enabled: false }, ignoreHTTPSErrors: true,
    })
    expect(core.status()).toBe(422)
    expect((await core.json()).error.code).toBe('MODULE_IN_USE')

    await page.goto('/settings/modules')
    await page.getByRole('switch', { name: 'Contacts' }).click()
    await expect(page.getByRole('alert')).toContainText('first.')
    await expect(page.getByRole('switch', { name: 'Contacts' })).toBeChecked()
  })
})
