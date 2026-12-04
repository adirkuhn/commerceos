import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bank > Bank connections. The installation switches live
// connections on (BANK_CONNECTIONS_ENABLED); the dev stack leaves them off,
// so the real backend is checked for the off state -- the page says so and
// the API refuses, Revolut keys included. The on state runs the page
// against a stand-in for the connection API: nothing reaches a bank and
// nothing is stored. The modules the test switched on are switched off again.
type Mod = { id: string; enabled: boolean }
type Availability = { enabled: boolean }

const connection = {
  id: 'conn-e2e', provider: 'revolut', bank_name: 'Revolut Business', country: '', status: 'linked', valid_until: null,
  last_synced_at: null, last_error_code: '', next_attempt_at: null, accounts: [], created_at: '2026-12-04T09:00:00Z',
}

test.describe('bank connections', () => {
  const switched: string[] = []

  test.beforeEach(async ({ page, request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    for (const id of ['invoices', 'financial']) {
      if (!mods.find(m => m.id === id)?.enabled) {
        await api(request, token, `/settings/modules/${id}`, { method: 'PUT', body: { enabled: true } })
        switched.push(id)
      }
    }
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
  })

  test.afterEach(async ({ request }) => {
    for (const id of switched.reverse()) await api(request, mintToken(), `/settings/modules/${id}`, { method: 'PUT', body: { enabled: false } })
    switched.length = 0
  })

  test('off on this installation: the page says so and the API refuses', async ({ page, request }) => {
    const token = mintToken()
    const list = await api<{ availability: Availability }>(request, token, '/bank-connections', { method: 'GET' })
    test.skip(list.availability.enabled, 'this stack has live bank connections switched on')

    const res = await request.fetch(`${API_BASE_URL}/bank-connections/keys`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, data: { key: 'k' },
    })
    expect(res.status()).toBe(422)
    expect((await res.json()).error.code).toBe('BANK_CONNECTIONS_OFF')

    await page.goto('/bank')
    await page.getByRole('button', { name: 'Bank connections' }).click()
    await expect(page).toHaveURL(/\/bank\/connections$/)
    await expect(page.getByText('Live bank connections are switched off')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Go to the bank' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Paste an API key' })).toHaveCount(0)
  })

  test('switched on: connect a bank and a Revolut key (stand-in)', async ({ page }) => {
    let connections: unknown[] = []
    let consent: unknown = null
    await page.route(url => url.pathname.includes('/bank-connections'), async route => {
      const req = route.request()
      const url = new URL(req.url())
      const json = (data: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify({ data }) })
      if (url.pathname.endsWith('/bank-connections') && req.method() === 'GET') {
        return json({ availability: { enabled: true, enable_banking: true, revolut: true }, connections })
      }
      if (url.pathname.endsWith('/bank-connections/banks')) {
        return json([{ name: 'Example Bank', country: url.searchParams.get('country'), logo: '', max_consent_days: 180 }])
      }
      if (url.pathname.endsWith('/bank-connections/consents')) {
        consent = req.postDataJSON()
        return json({ url: '/bank/connections/callback?state=s-e2e&code=c-e2e' })
      }
      if (url.pathname.endsWith('/bank-connections/consents/complete')) {
        expect(req.postDataJSON()).toEqual({ state: 's-e2e', code: 'c-e2e' })
        const made = { ...connection, id: 'conn-eb', provider: 'enablebanking', bank_name: 'Example Bank', country: 'NL', accounts: [{ account_id: 'acc-x', synced_at: null }] }
        connections = [made]
        return json(made)
      }
      if (url.pathname.endsWith('/bank-connections/keys')) {
        expect(req.postDataJSON()).toEqual({ key: 'read-only-e2e' })
        connections = [...connections, connection]
        return json(connection, 201)
      }
      return route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: { code: 'NOT_FOUND' } }) })
    })

    await page.goto('/bank/connections')
    await page.getByRole('button', { name: 'Example Bank' }).click()
    await page.getByRole('button', { name: 'Go to the bank' }).click()

    // The stand-in "bank" sends the user straight back to the callback.
    await expect(page).toHaveURL(/\/bank\/connections$/)
    expect(consent).toEqual({ country: 'NL', bank: 'Example Bank' })
    await expect(page.getByText('Example Bank is connected with 1 account.')).toBeVisible()
    await expect(page.getByTestId('bank-connection').filter({ hasText: 'Example Bank' }).getByText('Connected')).toBeVisible()

    await page.getByRole('button', { name: 'Paste an API key' }).click()
    await page.getByLabel('Read-only API key').fill('read-only-e2e')
    await page.getByRole('button', { name: 'Connect', exact: true }).click()
    await expect(page.getByText('Connected.')).toBeVisible()
    await expect(page.getByTestId('bank-connection').filter({ hasText: 'Revolut Business' })).toBeVisible()
  })
})
