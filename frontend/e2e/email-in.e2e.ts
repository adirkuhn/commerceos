import { test, expect, api, mintToken } from './fixtures'

// Settings > Documents by email: the shop's mailbox for incoming
// documents is set up (switched off, so the scheduler never dials the
// made-up server), tried against a stand-in answer, a domain ignored and
// taken off the list again, and the mailbox removed. A shop
// that already has a mailbox is left alone.
type Mod = { id: string; enabled: boolean }

test.describe('documents by email', () => {
  const switched: string[] = []
  let made = false

  test.beforeEach(async ({ request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    for (const id of ['invoices', 'financial']) {
      if (!mods.find(m => m.id === id)?.enabled) {
        await api(request, token, `/settings/modules/${id}`, { method: 'PUT', body: { enabled: true } })
        switched.push(id)
      }
    }
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    if (made) await api(request, token, '/incoming-mailbox', { method: 'DELETE' }).catch(() => undefined)
    const ignored = await api<{ id: string; sender: string }[]>(request, token, '/incoming-mailbox/ignored-senders', { method: 'GET' }).catch(() => [])
    for (const s of ignored.filter(s => s.sender === 'e2e-ignored.example')) {
      await api(request, token, `/incoming-mailbox/ignored-senders/${s.id}`, { method: 'DELETE' }).catch(() => undefined)
    }
    made = false
    for (const id of switched.reverse()) await api(request, token, `/settings/modules/${id}`, { method: 'PUT', body: { enabled: false } })
    switched.length = 0
  })

  test('set the mailbox up, test it and remove it', async ({ page, request, token }) => {
    const existing = await api(request, token, '/incoming-mailbox', { method: 'GET' }).then(() => true, () => false)
    test.skip(existing, 'the shop already has a mailbox; leave it alone')

    await page.goto('/settings/email-in')
    await expect(page.getByRole('heading', { name: 'Documents by email' })).toBeVisible()
    await expect(page.getByText('No mailbox set up yet.')).toBeVisible()

    await page.getByLabel('Read this mailbox').uncheck()
    await page.getByLabel('Mail server (IMAP)').fill('imap.example.invalid')
    await page.getByLabel('User name').fill('docs@example.com')
    await page.getByLabel('Password').fill('e2e-not-a-password')
    made = true
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('status')).toHaveText('Saved.')
    await expect(page.getByLabel('Password')).toHaveAttribute('placeholder', 'Leave empty to keep the saved password')

    const saved = await api<{ enabled: boolean; host: string; has_password: boolean }>(request, token, '/incoming-mailbox', { method: 'GET' })
    expect(saved).toMatchObject({ enabled: false, host: 'imap.example.invalid', has_password: true })
    expect(JSON.stringify(saved)).not.toContain('e2e-not-a-password')

    await page.route('**/api/v1/incoming-mailbox/test', route => route.fulfill({ status: 204 }))
    await page.getByRole('button', { name: 'Test connection' }).click()
    await expect(page.getByRole('status')).toHaveText('The mailbox can be read.')

    await page.unroute('**/api/v1/incoming-mailbox/test')
    await page.route('**/api/v1/incoming-mailbox/test', route => route.fulfill({
      status: 422, contentType: 'application/json',
      body: JSON.stringify({ data: null, error: { code: 'EMAIL_IN_LOGIN_FAILED', message: 'refused', detail: 'Invalid credentials' } }),
    }))
    await page.getByRole('button', { name: 'Test connection' }).click()
    await expect(page.getByRole('alert')).toHaveText('The mail server refused the user name or password. (Invalid credentials)')

    await page.unroute('**/api/v1/incoming-mailbox/test')

    // Senders whose mails become no documents: a whole domain, added and
    // taken off again.
    await expect(page.getByText('No mails were skipped.')).toBeVisible()
    await page.getByLabel('Address or domain to ignore').fill('@E2E-Ignored.example')
    await page.getByRole('button', { name: 'Ignore', exact: true }).click()
    const list = page.getByTestId('email-in-ignored-list')
    await expect(list).toContainText('e2e-ignored.example')
    await expect(list).toContainText('Whole domain')
    const ignored = await api<{ id: string; sender: string; domain: boolean }[]>(request, token, '/incoming-mailbox/ignored-senders', { method: 'GET' })
    expect(ignored.find(s => s.sender === 'e2e-ignored.example')).toMatchObject({ domain: true })
    await page.getByRole('button', { name: 'Stop ignoring e2e-ignored.example' }).click()
    await expect(list.getByText('e2e-ignored.example')).toHaveCount(0)

    await page.getByRole('button', { name: 'Remove mailbox' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Remove mailbox' }).click()
    await expect(page.getByText('No mailbox set up yet.')).toBeVisible()
    made = false
  })
})
