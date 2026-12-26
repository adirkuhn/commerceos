import { test, expect, api } from './fixtures'

// Message Center > Sent: the Read receipts setting. On by default; switched
// off and back on, with an own receipt address saved and cleared again.
// The shop's setting is put back as it was.
type Settings = { ask: boolean; address: string; sender_address: string; email_in_on: boolean }

test.describe('read receipts', () => {
  let before: Settings | null = null

  test.afterEach(async ({ request, token }) => {
    if (before) await api(request, token, '/read-receipt-settings', { method: 'PUT', body: { ask: before.ask, address: before.address } })
    before = null
  })

  test('switch read receipts off with an own address, then back on', async ({ page, request, token }) => {
    before = await api<Settings>(request, token, '/read-receipt-settings', { method: 'GET' })
    await api(request, token, '/read-receipt-settings', { method: 'PUT', body: { ask: true, address: '' } })

    await page.goto('/message-center/sent')
    const summary = page.locator('summary', { hasText: 'Read receipts' })
    await expect(summary).toContainText('On')
    await summary.click()
    await expect(page.getByText(/only sees receipts that arrive in the mailbox read by Documents by email/)).toBeVisible()
    if (!before.email_in_on) await expect(page.getByRole('note')).toContainText('Documents by email is off')

    await page.getByLabel('Ask for read receipts').uncheck()
    await page.getByLabel('Send receipts to').fill('receipts@e2e-shop.example')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('status')).toHaveText('Saved.')
    await expect(summary).toContainText('Off')
    expect(await api<Settings>(request, token, '/read-receipt-settings', { method: 'GET' }))
      .toMatchObject({ ask: false, address: 'receipts@e2e-shop.example' })

    await page.getByLabel('Ask for read receipts').check()
    await page.getByLabel('Send receipts to').fill('')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(summary).toContainText('On')
    expect(await api<Settings>(request, token, '/read-receipt-settings', { method: 'GET' }))
      .toMatchObject({ ask: true, address: '' })
  })
})
