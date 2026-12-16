import { generateKeyPairSync } from 'node:crypto'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bank > Bank connections, and Settings > Bank connections
// where an owner or admin switches them on and sets up Enable Banking.
// Against the real backend the shop's settings are changed only through
// the screen and put back afterwards; no bank, Enable Banking or Revolut
// is ever called (nothing is tested or connected for real). Connecting
// runs the page against a stand-in for the connection API. The modules
// the test switched on are switched off again.
type Mod = { id: string; enabled: boolean }
type Settings = { enabled: boolean; enable_banking_app_id: string; key_set_at: string | null; cleanup_after_days: number }

const APP_ID = '00000000-0000-4000-8000-000000000000'

const connection = {
  id: 'conn-e2e', provider: 'revolut', bank_name: 'Revolut Business', country: '', status: 'linked', valid_until: null,
  last_synced_at: null, last_error_code: '', next_attempt_at: null, accounts: [], offers: [], created_at: '2026-12-04T09:00:00Z',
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

  test('set up from Settings: switch on, add an application key, switch off', async ({ page, request }) => {
    const token = mintToken()
    const before = await api<Settings>(request, token, '/bank-connection-settings', { method: 'GET' })
    test.skip(before.enabled || before.key_set_at !== null || before.enable_banking_app_id !== '', 'this shop has bank connections set up; they are left alone')
    const refuseKey = async () => {
      const res = await request.fetch(`${API_BASE_URL}/bank-connections/keys`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, data: { key: 'k' },
      })
      expect(res.status()).toBe(422)
      expect((await res.json()).error.code).toBe('BANK_CONNECTIONS_OFF')
    }

    try {
      await refuseKey()
      await page.goto('/bank')
      await page.getByRole('button', { name: 'Bank connections' }).click()
      await expect(page).toHaveURL(/\/bank\/connections$/)
      await expect(page.getByText('Live bank connections are switched off')).toBeVisible()
      await expect(page.getByRole('button', { name: 'Paste an API key' })).toHaveCount(0)
      await page.getByRole('link', { name: 'Open bank connection settings' }).click()
      await expect(page).toHaveURL(/\/settings\/bank-connections$/)

      await expect(page.getByLabel('Redirect URL')).toHaveValue(/\/bank\/connections\/callback$/)
      await page.getByRole('checkbox', { name: 'Fetch transactions from banks' }).check()
      await page.getByLabel('Application ID').fill(APP_ID)
      await page.getByLabel('Clear away unfinished or ended bank logins after (days)').fill('14')
      await page.getByRole('button', { name: 'Save', exact: true }).click()
      await expect(page.getByRole('status')).toHaveText('Saved.')
      expect((await api<Settings>(request, token, '/bank-connection-settings', { method: 'GET' })).cleanup_after_days).toBe(14)

      const upload = page.getByLabel('Upload private key (.pem)')
      await upload.setInputFiles({ name: 'not-a-key.pem', mimeType: 'application/x-pem-file', buffer: Buffer.from('hello') })
      await expect(page.getByRole('alert')).toContainText('not a PEM-encoded RSA private key')
      const { privateKey } = generateKeyPairSync('rsa', { modulusLength: 2048 })
      const pem = privateKey.export({ type: 'pkcs8', format: 'pem' }).toString()
      await upload.setInputFiles({ name: 'app.pem', mimeType: 'application/x-pem-file', buffer: Buffer.from(pem) })
      await expect(page.getByRole('status')).toHaveText('Private key saved.')
      await expect(page.getByText(/^([0-9a-f]{2}:){15}[0-9a-f]{2}$/)).toBeVisible()
      await expect(page.getByText('BEGIN PRIVATE KEY')).toHaveCount(0)
      const stored = await api<Settings & { key_fingerprint: string }>(request, token, '/bank-connection-settings', { method: 'GET' })
      expect(JSON.stringify(stored)).not.toContain('PRIVATE KEY')

      // On: both ways to connect are offered (nothing is connected here).
      await page.getByRole('link', { name: 'Open Bank connections' }).click()
      await expect(page).toHaveURL(/\/bank\/connections$/)
      await expect(page.getByRole('button', { name: 'Paste an API key' })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Go to the bank' })).toBeVisible()

      await page.goto('/settings/bank-connections')
      await page.getByRole('button', { name: 'Remove key' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Remove key' }).click()
      await expect(page.getByText('No private key uploaded yet.')).toBeVisible()
      await page.getByRole('checkbox', { name: 'Fetch transactions from banks' }).uncheck()
      await page.getByLabel('Application ID').fill('')
      await page.getByRole('button', { name: 'Save', exact: true }).click()
      await expect(page.getByRole('status')).toHaveText('Saved.')
      await refuseKey()
    } finally {
      await api(request, token, '/bank-connection-settings/key', { method: 'DELETE' })
      await api(request, token, '/bank-connection-settings', { method: 'PUT', body: { enabled: false, enable_banking_app_id: '', cleanup_after_days: before.cleanup_after_days } })
    }
  })

  test('switched on: connect a bank and a Revolut key (stand-in)', async ({ page }) => {
    let connections: unknown[] = []
    let consent: unknown = null
    let chosen: unknown = null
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
        // The bank gave access to two accounts: nothing is read until the
        // shop chooses.
        const made = { ...connection, id: 'conn-eb', provider: 'enablebanking', bank_name: 'Example Bank', country: 'NL', status: 'choose_accounts',
          offers: [{ external_id: 'ext-1', name: 'Current account', iban: '', currency: 'EUR' }, { external_id: 'ext-2', name: 'Savings', iban: '', currency: 'EUR' }] }
        connections = [made]
        return json(made)
      }
      if (url.pathname.endsWith('/bank-connections/conn-eb/accounts') && req.method() === 'POST') {
        chosen = req.postDataJSON()
        const linked = { ...connection, id: 'conn-eb', provider: 'enablebanking', bank_name: 'Example Bank', country: 'NL', accounts: [{ account_id: 'acc-x', synced_at: null }] }
        connections = [linked]
        return json(linked)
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
    // The stand-in "bank" sends the user straight back to the callback. That
    // is a full page load (the app boots again before the callback can finish
    // the consent), so wait for that navigation and the completion call rather
    // than for the URL alone, whose 5 s poll a cold boot can outlast.
    const completed = page.waitForResponse(r => r.url().endsWith('/bank-connections/consents/complete'))
    await page.getByRole('button', { name: 'Go to the bank' }).click()
    await page.waitForURL(/\/bank\/connections\/callback\?/, { waitUntil: 'load' })
    await completed
    await expect(page).toHaveURL(/\/bank\/connections$/)
    expect(consent).toEqual({ country: 'NL', bank: 'Example Bank' })
    await expect(page.getByText('Example Bank gave access to 2 accounts. Choose which to fetch.')).toBeVisible()
    const eb = page.getByTestId('bank-connection').filter({ hasText: 'Example Bank' })
    await expect(eb.getByText('Choose accounts')).toBeVisible()
    await eb.getByRole('checkbox', { name: /Current account/ }).check()
    await eb.getByRole('button', { name: 'Fetch the ticked accounts' }).click()
    await expect(page.getByText('1 account will be fetched.')).toBeVisible()
    expect(chosen).toEqual({ external_ids: ['ext-1'], start_after_existing: false })
    await expect(eb.getByText('Connected')).toBeVisible()

    await page.getByRole('button', { name: 'Paste an API key' }).click()
    await page.getByLabel('API key', { exact: true }).fill('read-only-e2e')
    await page.getByRole('button', { name: 'Connect', exact: true }).click()
    await expect(page.getByText('Connected.')).toBeVisible()
    await expect(page.getByTestId('bank-connection').filter({ hasText: 'Revolut Business' })).toBeVisible()
  })
})
