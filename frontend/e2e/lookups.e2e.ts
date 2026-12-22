import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Lookups and the VIES / KVK buttons on the company form. The
// screens run against a stand-in: VIES and KVK are never called, and the
// shop's lookup settings and company profile are left as they are. The
// real backend is then asked, without changing anything, that its routes
// answer and refuse what they should.
type Settings = {
  vies_enabled: boolean; kvk_enabled: boolean; kvk_environment: 'production' | 'test'
  kvk_ready: boolean; kvk_key_set_at: string | null; kvk_key_fingerprint: string
  kvk_website_enabled: boolean; kvk_source: '' | 'api' | 'website'
}

// source is where the backend sends KVK searches: the official API when
// ready, else the website search when on.
const source = (s: Settings): Settings['kvk_source'] => s.kvk_ready ? 'api' : s.kvk_website_enabled ? 'website' : ''

const API_ORIGIN = new URL(API_BASE_URL).origin
const KEY = 'l7xxexample0000000000000000000000000'

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const off = (): Settings => ({
  vies_enabled: false, kvk_enabled: false, kvk_environment: 'production', kvk_ready: false, kvk_key_set_at: null, kvk_key_fingerprint: '',
  kvk_website_enabled: false, kvk_source: '',
})

// standIn answers the lookup routes from memory and records what was sent.
async function standIn(page: Page, start: Settings = off()) {
  let s = { ...start }
  const seen = { saved: null as unknown, key: '', tested: 0, websiteChecked: 0, website: [] as boolean[], vatChecked: '', searched: '', searches: 0, profile: '' }
  await page.route(url => url.origin === API_ORIGIN && /\/(lookups|lookup-settings|vat-checks|kvk)(\/|$|\?)/.test(url.pathname + '/'), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname.replace(/^.*\/api\/v1/, '')
    const method = req.method()
    if (path === '/lookups') return json(route, 200, { data: { vies: s.vies_enabled, kvk: source(s) !== '', kvk_source: source(s) }, error: null })
    if (path === '/lookup-settings' && method === 'GET') return json(route, 200, { data: s, error: null })
    if (path === '/lookup-settings' && method === 'PUT') {
      seen.saved = req.postDataJSON()
      s = { ...s, ...(seen.saved as Partial<Settings>) }
      s.kvk_ready = s.kvk_enabled && s.kvk_key_set_at !== null
      s.kvk_source = source(s)
      return json(route, 200, { data: s, error: null })
    }
    if (path === '/lookup-settings/kvk-key' && method === 'PUT') {
      seen.key = (req.postDataJSON() as { api_key: string }).api_key
      s = { ...s, kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_key_fingerprint: '1a:2b:3c:4d:5e:6f:70:81', kvk_ready: s.kvk_enabled }
      s.kvk_source = source(s)
      return json(route, 200, { data: s, error: null })
    }
    if (path === '/lookup-settings/kvk-key/test') {
      seen.tested++
      return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*' } })
    }
    if (path === '/lookup-settings/kvk-website' && method === 'PUT') {
      const on = (req.postDataJSON() as { enabled: boolean }).enabled
      seen.website.push(on)
      s = { ...s, kvk_website_enabled: on }
      s.kvk_source = source(s)
      return json(route, 200, { data: s, error: null })
    }
    if (path === '/lookup-settings/kvk-website/check') {
      seen.websiteChecked++
      return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*' } })
    }
    if (path === '/vat-checks' && method === 'POST') {
      seen.vatChecked = (req.postDataJSON() as { vat_number: string }).vat_number
      return json(route, 200, { data: { vat_number: 'NL123456782B01', valid: true, name: 'EXAMPLE SHOP B.V.', address: 'VOORBEELDSTRAAT 1\n1234 AB AMSTERDAM', checked_at: '2026-12-05T10:00:00Z' }, error: null })
    }
    if (path.startsWith('/vat-checks/')) return json(route, 404, { data: null, error: { code: 'VAT_CHECK_NOT_FOUND', message: 'never checked' } })
    if (path === '/kvk/search') {
      seen.searched = new URL(req.url()).searchParams.get('q') ?? ''
      seen.searches++
      return json(route, 200, { data: [{ kvk_number: '12345678', establishment_number: '000012345678', name: 'Example Shop B.V.', street: 'Voorbeeldstraat', city: 'Amsterdam', main: true }], error: null })
    }
    if (path.startsWith('/kvk/profiles/')) {
      seen.profile = path
      return json(route, 200, { data: { kvk_number: '12345678', establishment_number: '000012345678', name: 'Example Shop B.V.', trade_names: ['Example Shop B.V.'],
        legal_form: 'B.V.', address: { street: 'Voorbeeldstraat', house_number: '1a', postal_code: '1234 AB', city: 'Amsterdam', country: 'NL' } }, error: null })
    }
    return json(route, 404, { data: null, error: { code: 'NOT_FOUND', message: path } })
  })
  return seen
}

test.describe('company lookups', () => {
  test('switches VIES and KVK on and keeps the key out of sight', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/lookups')
    await expect(page.getByRole('heading', { name: 'Lookups', level: 2 })).toBeVisible()
    await expect(page.getByRole('checkbox', { name: 'Check VAT numbers with VIES' })).not.toBeChecked()
    await expect(page.getByRole('checkbox', { name: 'Find businesses in the KVK register' })).not.toBeChecked()

    await page.getByRole('checkbox', { name: 'Check VAT numbers with VIES' }).check()
    await page.getByRole('checkbox', { name: 'Find businesses in the KVK register' }).check()
    await page.getByLabel('KVK environment').selectOption('test')
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(page.getByRole('status')).toHaveText('Lookup settings saved.')
    expect(seen.saved).toEqual({ vies_enabled: true, kvk_enabled: true, kvk_environment: 'test' })

    await page.getByLabel('API key', { exact: true }).fill(KEY)
    await page.getByRole('button', { name: 'Save key' }).click()
    await expect(page.getByTestId('kvk-key-state')).toContainText('1a:2b:3c:4d:5e:6f:70:81')
    expect(seen.key).toBe(KEY)
    await expect(page.getByLabel('Replace the key')).toHaveValue('')
    await expect(page.locator('body')).not.toContainText(KEY)

    await page.getByRole('button', { name: 'Test key' }).click()
    await expect(page.getByRole('status')).toHaveText('KVK accepted the key.')
    expect(seen.tested).toBe(1)
    await page.screenshot({ path: 'e2e-screenshots/lookup-settings.png', fullPage: true })
  })

  test('switches the experimental KVK website search on after a warning, and checks it', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/lookups')
    await expect(page.getByRole('heading', { name: 'KVK website search (experimental)' })).toBeVisible()
    await expect(page.getByText(/not an official KVK service/)).toBeVisible()
    const toggle = page.getByRole('checkbox', { name: 'Use the KVK website search while no API key is set up' })
    await expect(toggle).not.toBeChecked()

    await page.getByRole('button', { name: 'Check website search' }).click()
    await expect(page.getByRole('status')).toHaveText('The KVK website search answered from this server.')
    expect(seen.websiteChecked).toBe(1)

    // The switch saves at once and shows the saved state, so it turns on
    // when the server answers rather than on the click itself.
    await toggle.click()
    await expect(page.getByRole('status')).toHaveText('KVK website search switched on.')
    await expect(toggle).toBeChecked()
    expect(seen.website).toEqual([true])
    await page.screenshot({ path: 'e2e-screenshots/lookup-settings-kvk-website.png', fullPage: true })
  })

  test('the company form finds a business through the KVK website search', async ({ page }) => {
    const seen = await standIn(page, { ...off(), kvk_website_enabled: true, kvk_source: 'website' })
    await page.goto('/settings/company')
    await expect(page.getByLabel('Legal name')).toBeVisible()
    await page.getByLabel('Chamber of Commerce number').fill('12345678')
    await page.getByRole('button', { name: 'Find in KVK' }).click()
    const dialog = page.getByRole('dialog', { name: 'Find in the KVK register' })
    await expect(dialog.getByText(/Experimental/)).toBeVisible()
    await dialog.getByRole('button', { name: 'Search' }).click()
    await dialog.getByRole('button', { name: /Example Shop B.V./ }).click()
    await expect(dialog).toBeHidden()
    expect(seen.searched).toBe('12345678')
    await expect(page.getByLabel('Legal name')).toHaveValue('Example Shop B.V.')
  })

  test('a new company customer is suggested from KVK while typing its name and gets its address', async ({ page }) => {
    const seen = await standIn(page, { ...off(), kvk_website_enabled: true, kvk_source: 'website' })
    await page.goto('/customers/new')
    await page.getByRole('radio', { name: 'Company' }).click()
    const name = page.getByRole('combobox', { name: 'Company name' })
    await name.pressSequentially('Example sh', { delay: 30 })
    const option = page.getByRole('option', { name: /Example Shop B.V./ })
    await expect(option).toBeVisible()
    // One search for the whole name, typed without pausing.
    expect(seen.searches).toBe(1)
    expect(seen.searched).toBe('Example sh')
    await page.screenshot({ path: 'e2e-screenshots/customer-kvk-suggestions.png' })

    await name.press('Enter')
    await expect(page.getByRole('listbox')).toBeHidden()
    await expect(name).toHaveValue('Example Shop B.V.')
    await expect(page.getByLabel('KVK number')).toHaveValue('12345678')
    await expect(page.getByLabel('Billing address line 1')).toHaveValue('Voorbeeldstraat 1a')
    await expect(page.getByLabel('Billing postcode')).toHaveValue('1234 AB')
    await expect(page.getByLabel('Billing city')).toHaveValue('Amsterdam')
    await expect(page.getByLabel('Billing country')).toHaveValue('NL')
    expect(seen.profile).toBe('/kvk/profiles/12345678')
  })

  test('the company form checks its VAT number and fills itself from KVK without saving', async ({ page }) => {
    const seen = await standIn(page, { ...off(), vies_enabled: true, kvk_enabled: true, kvk_ready: true, kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_key_fingerprint: '1a:2b' })
    let profileSaves = 0
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith('/settings/company-profile'), async route => {
      if (route.request().method() === 'PUT') profileSaves++
      return route.fallback()
    })
    await page.goto('/settings/company')
    await expect(page.getByLabel('Legal name')).toBeVisible()

    await page.getByLabel('VAT number').fill('NL123456782B01')
    await page.getByRole('button', { name: 'Check with VIES' }).click()
    await expect(page.getByText(/Valid VAT number/)).toBeVisible()
    await expect(page.getByText('EXAMPLE SHOP B.V.')).toBeVisible()
    expect(seen.vatChecked).toBe('NL123456782B01')

    await page.getByLabel('Chamber of Commerce number').fill('12345678')
    await page.getByRole('button', { name: 'Find in KVK' }).click()
    const dialog = page.getByRole('dialog', { name: 'Find in the KVK register' })
    await expect(dialog.getByLabel('KVK number or name')).toHaveValue('12345678')
    await dialog.getByRole('button', { name: 'Search' }).click()
    await dialog.getByRole('button', { name: /Example Shop B.V./ }).click()
    await expect(dialog).toBeHidden()
    expect(seen.searched).toBe('12345678')
    expect(seen.profile).toBe('/kvk/profiles/12345678')

    await expect(page.getByLabel('Legal name')).toHaveValue('Example Shop B.V.')
    await expect(page.getByLabel('Establishment number')).toHaveValue('000012345678')
    await expect(page.getByLabel('Street')).toHaveValue('Voorbeeldstraat')
    await expect(page.getByLabel('City')).toHaveValue('Amsterdam')
    await page.screenshot({ path: 'e2e-screenshots/company-kvk-filled.png', fullPage: true })
    expect(profileSaves).toBe(0)
  })

  test('the real API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const call = (method: string, path: string, data?: unknown, as = token) =>
      request.fetch(`${API_BASE_URL}${path}`, { method, headers: { Authorization: `Bearer ${as}`, 'content-type': 'application/json' }, data })

    const before = await api<Settings>(request, token, '/lookup-settings', { method: 'GET' })
    const av = await api<{ vies: boolean; kvk: boolean; kvk_source: string }>(request, mintToken('customer_user'), '/lookups', { method: 'GET' })
    expect(av).toEqual({ vies: before.vies_enabled, kvk: before.kvk_source !== '', kvk_source: before.kvk_source })
    expect(before.kvk_source).toBe(source(before))

    expect((await call('GET', '/lookup-settings', undefined, mintToken('customer_user'))).status()).toBe(403)
    expect((await call('PUT', '/lookup-settings', { vies_enabled: true, kvk_enabled: true, kvk_environment: 'test' }, mintToken('customer_user'))).status()).toBe(403)
    expect((await call('PUT', '/lookup-settings/kvk-website', { enabled: true }, mintToken('customer_user'))).status()).toBe(403)
    expect((await call('POST', '/lookup-settings/kvk-website/check', undefined, mintToken('customer_user'))).status()).toBe(403)
    expect((await call('PUT', '/lookup-settings/kvk-website', {})).status()).toBe(400)
    const badKey = await call('PUT', '/lookup-settings/kvk-key', { api_key: 'has spaces in it' })
    expect(badKey.status()).toBe(422)
    expect((await badKey.json()).error.code).toBe('KVK_INVALID_KEY')
    expect((await call('PUT', '/lookup-settings', { vies_enabled: true, kvk_enabled: true, kvk_environment: 'staging' })).status()).toBe(400)

    // Only asked while off, so VIES and KVK are never called from here.
    if (!before.vies_enabled) {
      const vat = await call('POST', '/vat-checks', { vat_number: 'NL123456782B01' })
      expect(vat.status()).toBe(409)
      expect((await vat.json()).error.code).toBe('VIES_OFF')
    }
    if (!before.kvk_enabled && !before.kvk_website_enabled) {
      const kvk = await call('GET', '/kvk/search?q=Example')
      expect(kvk.status()).toBe(409)
      expect((await kvk.json()).error.code).toBe('KVK_OFF')
    }
    const never = await call('GET', '/vat-checks/XX000')
    expect(never.status()).toBe(404)

    const after = await api<Settings>(request, token, '/lookup-settings', { method: 'GET' })
    expect(after).toEqual(before)
  })
})
