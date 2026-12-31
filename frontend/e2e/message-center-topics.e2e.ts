import { test, expect } from './fixtures'

// #409: the Message Center lists its templates grouped by topic, and shows
// one topic from the URL. Every shop gets the built-in templates, so the
// account emails (sign-in link, newsletter confirmation, ...) are there.
test('the templates are grouped by topic and filtered from the URL', async ({ page }) => {
  await page.goto('/message-center/templates')

  await expect(page.getByRole('rowheader', { name: /^Orders/ })).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('rowheader', { name: /^Customer account/ })).toBeVisible()

  await page.getByRole('group', { name: 'Topics' }).getByRole('button', { name: 'Customer account' }).click()
  await expect(page).toHaveURL(/[?&]topic=account/)
  await expect(page.getByRole('cell', { name: /Sign-in link/ })).toBeVisible()
  await expect(page.getByRole('cell', { name: /Sent by the shop's site/ }).first()).toBeVisible()
  await expect(page.getByRole('rowheader', { name: /^Orders/ })).toHaveCount(0)
  await page.screenshot({ path: 'e2e-screenshots/message-center-topics.png', fullPage: true })

  await page.reload()
  await expect(page.getByRole('cell', { name: /Sign-in link/ })).toBeVisible()
  await expect(page.getByRole('group', { name: 'Topics' }).getByRole('button', { name: 'Customer account' })).toHaveAttribute('aria-pressed', 'true')
})
