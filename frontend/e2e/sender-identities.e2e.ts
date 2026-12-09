import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Sender identities: other trading names the shop's documents
// go out as. Identities are archived, never deleted, so the screens run
// against a stand-in and the local shop keeps none from these tests. The
// real backend is then asked, without changing anything, that its routes
// answer and refuse what they should.
type Identity = {
  id: string; trading_name: string; legal_name: string; vat_number: string; chamber_of_commerce: string
  address: { street: string; house_number: string; postal_code: string; city: string; country: string }
  email: string; reply_to: string; phone: string; website: string; iban: string; bic: string; bank_account_name: string
  logo: { content_type: string; data: string } | null; archived_at: string | null; created_at: string; updated_at: string
}
type Workflow = { id: string; name: string; is_default: boolean; sender_identity_id?: string | null }

const API_ORIGIN = new URL(API_BASE_URL).origin
const OUTLET = '22222222-2222-4222-8222-222222222201'
const MISSING = '22222222-2222-4222-8222-2222222222ff'
// A 1x1 PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const blank = (id: string, name: string): Identity => ({
  id, trading_name: name, legal_name: '', vat_number: '', chamber_of_commerce: '',
  address: { street: '', house_number: '', postal_code: '', city: '', country: '' },
  email: '', reply_to: '', phone: '', website: '', iban: '', bic: '', bank_account_name: '', logo: null,
  archived_at: null, created_at: '2026-12-05T09:00:00Z', updated_at: '2026-12-05T09:00:00Z',
})

// standIn answers /sender-identities from memory and records what was sent.
async function standIn(page: Page, start: Identity[] = []) {
  const seen = { created: null as Partial<Identity> | null, updated: null as Partial<Identity> | null, archived: '', restored: '' }
  let list = [...start]
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes('/sender-identities'), async route => {
    const req = route.request()
    const parts = new URL(req.url()).pathname.split('/sender-identities')[1].split('/').filter(Boolean)
    if (parts.length === 0 && req.method() === 'GET') return json(route, 200, { data: list, error: null })
    if (parts.length === 0 && req.method() === 'POST') {
      seen.created = req.postDataJSON()
      const made = { ...blank(OUTLET, ''), ...seen.created, id: OUTLET } as Identity
      list = [...list, made]
      return json(route, 201, { data: made, error: null })
    }
    const [id, action] = parts
    const at = list.findIndex(i => i.id === id)
    if (at < 0) return json(route, 404, { data: null, error: { code: 'SENDER_IDENTITY_NOT_FOUND', message: 'not found' } })
    if (!action && req.method() === 'PUT') {
      seen.updated = req.postDataJSON()
      list[at] = { ...list[at], ...seen.updated }
    } else if (action === 'archive') {
      seen.archived = id
      list[at] = { ...list[at], archived_at: '2026-12-05T10:00:00Z' }
    } else if (action === 'restore') {
      seen.restored = id
      list[at] = { ...list[at], archived_at: null }
    }
    return json(route, 200, { data: list[at], error: null })
  })
  return seen
}

test.describe('sender identities', () => {
  test('adds one with its own bank account and logo, edits, archives and restores it', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/senders')
    await expect(page.getByRole('heading', { name: 'Sender identities', level: 2 })).toBeVisible()
    await expect(page.getByText('Your documents go out under your company profile.')).toBeVisible()

    await page.getByRole('button', { name: 'Add sender identity' }).click()
    await page.getByLabel('Trading name').fill('Example Outlet')
    await page.getByLabel('City').fill('Rotterdam')
    await page.getByLabel('Email', { exact: true }).fill('outlet@example.com')
    await page.getByLabel('IBAN').fill('NL91ABNA0417164300')
    await page.locator('#sender-logo').setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: PNG })

    const preview = page.getByTestId('sender-preview')
    await expect(preview).toContainText('Example Outlet')
    await expect(preview).toContainText('Rotterdam')
    await expect(preview).toContainText('NL91ABNA0417164300')
    await expect(preview.getByRole('img')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/sender-identity-editor.png', fullPage: true })

    await page.getByRole('button', { name: 'Save' }).click()
    const row = page.getByTestId('sender-identity-row')
    await expect(row).toContainText('Example Outlet')
    await expect(row).toContainText('Rotterdam · outlet@example.com')
    expect(seen.created).toMatchObject({ trading_name: 'Example Outlet', email: 'outlet@example.com', iban: 'NL91ABNA0417164300',
      address: { city: 'Rotterdam' }, logo: { content_type: 'image/png', data: PNG.toString('base64') } })

    await page.getByRole('button', { name: 'Edit Example Outlet' }).click()
    await page.getByLabel('Answers go to').fill('help@example.com')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('button', { name: 'Edit Example Outlet' })).toBeVisible()
    expect(seen.updated).toMatchObject({ trading_name: 'Example Outlet', reply_to: 'help@example.com', iban: 'NL91ABNA0417164300' })
    expect(seen.updated?.logo).not.toBeNull()

    await page.getByRole('button', { name: 'Archive Example Outlet' }).click()
    await expect(page.getByText('Archived', { exact: true })).toBeVisible()
    expect(seen.archived).toBe(OUTLET)
    await page.getByRole('button', { name: 'Restore Example Outlet' }).click()
    await expect(page.getByRole('button', { name: 'Archive Example Outlet' })).toBeVisible()
    expect(seen.restored).toBe(OUTLET)
  })

  test('a workflow picks the sender its documents go out as', async ({ page, request }) => {
    const workflows = await api<Workflow[]>(request, mintToken(), '/invoice-workflows', { method: 'GET' })
    const workflow = workflows.find(w => w.is_default) ?? workflows[0]
    await standIn(page, [blank(OUTLET, 'Example Outlet')])
    let picked: unknown = 'none'
    // The pick is answered here: the shop's real workflow is left as it is.
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith(`/invoice-workflows/${workflow.id}/sender-identity`), async route => {
      picked = route.request().postDataJSON()
      const real = await api<Workflow>(request, mintToken(), `/invoice-workflows/${workflow.id}`, { method: 'GET' })
      return json(route, 200, { data: { ...real, sender_identity_id: (picked as { sender_identity_id: string | null }).sender_identity_id }, error: null })
    })

    await page.goto(`/settings/workflows/${workflow.id}`)
    const sender = page.getByRole('combobox', { name: 'Sender' })
    await expect(sender).toHaveValue('')
    await expect(sender.locator('option')).toHaveText(['Company profile', 'Example Outlet'])
    await sender.selectOption('Example Outlet')
    await expect.poll(() => picked).toEqual({ sender_identity_id: OUTLET })
    await expect(sender).toHaveValue(OUTLET)

    const real = await api<Workflow>(request, mintToken(), `/invoice-workflows/${workflow.id}`, { method: 'GET' })
    expect(real.sender_identity_id ?? null).toBe(workflow.sender_identity_id ?? null)
  })

  test('the real API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const before = await api<Identity[]>(request, token, '/sender-identities', { method: 'GET' })
    expect(Array.isArray(before)).toBe(true)

    const call = (method: string, path: string, data?: unknown, as = token) =>
      request.fetch(`${API_BASE_URL}${path}`, { method, headers: { Authorization: `Bearer ${as}`, 'content-type': 'application/json' }, data })

    expect((await call('POST', '/sender-identities', { trading_name: 'Example Outlet', legal_name: '', vat_number: '', chamber_of_commerce: '', address: {}, email: '', reply_to: '', phone: '', website: '', iban: '', bic: '', bank_account_name: '', logo: null }, mintToken('customer_user'))).status()).toBe(403)
    expect((await call('POST', '/sender-identities', {})).status()).toBe(400)
    const badIban = await call('POST', '/sender-identities', { trading_name: 'Example Outlet', iban: 'NL00ABNA0000000000', legal_name: '', vat_number: '', chamber_of_commerce: '', address: {}, email: '', reply_to: '', phone: '', website: '', bic: '', bank_account_name: '', logo: null })
    expect(badIban.status()).toBe(422)
    expect((await badIban.json()).error.code).toBe('SENDER_IDENTITY_INVALID_IBAN')
    const missing = await call('GET', `/sender-identities/${MISSING}`)
    expect(missing.status()).toBe(404)
    expect((await call('POST', `/sender-identities/${MISSING}/archive`)).status()).toBe(404)

    const workflows = await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })
    const workflow = workflows[0]
    const pick = await call('PUT', `/invoice-workflows/${workflow.id}/sender-identity`, { sender_identity_id: MISSING })
    expect(pick.status()).toBe(422)
    expect((await pick.json()).error.code).toBe('SENDER_IDENTITY_NOT_FOUND')
    expect((await call('PUT', `/invoices/${MISSING}/sender-identity`, { sender_identity_id: null })).status()).toBe(404)
    expect((await call('PUT', `/sales-orders/${MISSING}/sender-identity`, { sender_identity_id: null })).status()).toBe(404)

    const after = await api<Identity[]>(request, token, '/sender-identities', { method: 'GET' })
    expect(after).toEqual(before)
    const again = await api<Workflow>(request, token, `/invoice-workflows/${workflow.id}`, { method: 'GET' })
    expect(again.sender_identity_id ?? null).toBe(workflow.sender_identity_id ?? null)
  })
})
