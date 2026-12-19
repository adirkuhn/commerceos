import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Settings > Custom fields and the fields on a record. Fields are archived,
// never deleted, so the screens run against a stand-in and the local shop
// keeps none from these tests. The real backend is then asked, without
// changing anything, that its routes answer and refuse what they should.
type Field = {
  id: string; entity: string; key: string; labels: Record<string, string>; type: string
  options: { key: string; labels: Record<string, string> }[]; required: boolean; show_on_pdf: boolean; position: number
  archived_at: string | null; created_at: string; updated_at: string
}

const API_ORIGIN = new URL(API_BASE_URL).origin
const MISSING = '33333333-3333-4333-8333-3333333333ff'

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

const made = (id: string, over: Partial<Field>): Field => ({
  id, entity: 'customer', key: id, labels: { en: id }, type: 'text', options: [], required: false, show_on_pdf: false, position: 0,
  archived_at: null, created_at: '2026-12-05T09:00:00Z', updated_at: '2026-12-05T09:00:00Z', ...over,
})

// standIn answers /custom-fields and /custom-field-values from memory and
// records what was sent.
async function standIn(page: Page, start: Field[] = []) {
  const seen = { created: null as Partial<Field> | null, archived: '', restored: '', values: [] as Record<string, string>[] }
  let list = [...start]
  const values: Record<string, string> = {}
  let next = 1
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes('/custom-field'), async route => {
    const req = route.request()
    const url = new URL(req.url())
    if (url.pathname.includes('/custom-field-values/')) {
      if (req.method() === 'PUT') {
        const changed = (req.postDataJSON() as { values: Record<string, string> }).values
        seen.values.push(changed)
        Object.assign(values, changed)
      }
      return json(route, 200, { data: Object.entries(values).filter(([, v]) => v !== '').map(([field_id, value]) => ({ field_id, value })), error: null })
    }
    const parts = url.pathname.split('/custom-fields')[1].split('/').filter(Boolean)
    if (parts.length === 0 && req.method() === 'GET') {
      const entity = url.searchParams.get('entity')
      return json(route, 200, { data: list.filter(f => !entity || f.entity === entity), error: null })
    }
    if (parts.length === 0 && req.method() === 'POST') {
      seen.created = req.postDataJSON()
      const f = made(`f${next++}`, { ...seen.created, position: list.length } as Partial<Field>)
      list = [...list, f]
      return json(route, 201, { data: f, error: null })
    }
    const [id, action] = parts
    const at = list.findIndex(f => f.id === id)
    if (action === 'archive') {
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

test.describe('custom fields', () => {
  test('adds a choice field on invoices, archives and restores it', async ({ page }) => {
    const seen = await standIn(page)
    await page.goto('/settings/custom-fields')
    await expect(page.getByRole('heading', { name: 'Custom fields', level: 2 })).toBeVisible()
    await page.getByRole('tab', { name: 'Invoices' }).click()
    await expect(page.getByText('No fields on invoices yet.')).toBeVisible()

    await page.getByRole('button', { name: 'Add field' }).click()
    const form = page.getByRole('form', { name: 'New field on invoices' })
    await form.getByLabel('Name in English').fill('Cost centre')
    await form.getByLabel('Name in Dutch').fill('Kostenplaats')
    await expect(form.getByLabel('Key')).toHaveValue('cost_centre')
    await form.getByLabel('Type').selectOption({ label: 'Choice' })
    await form.getByLabel('Option 1', { exact: true }).fill('Kitchen')
    await form.getByRole('button', { name: 'Add option' }).click()
    await form.getByLabel('Option 2', { exact: true }).fill('Shop floor')
    await form.getByLabel('Required before a document is issued, made final or booked').check()
    await form.getByLabel('Print on the PDF').check()
    await form.getByRole('button', { name: 'Save field' }).click()

    const row = page.getByTestId('custom-field-row')
    await expect(row).toContainText('Cost centre')
    await expect(row).toContainText('Required')
    await expect(row).toContainText('On PDF')
    expect(seen.created).toEqual({
      entity: 'invoice', key: 'cost_centre', labels: { en: 'Cost centre', nl: 'Kostenplaats' }, type: 'select',
      options: [{ key: 'kitchen', labels: { en: 'Kitchen' } }, { key: 'shop_floor', labels: { en: 'Shop floor' } }],
      required: true, show_on_pdf: true,
    })

    await row.getByRole('button', { name: 'Archive' }).click()
    await expect(page.getByRole('heading', { name: 'Archived' })).toBeVisible()
    await page.getByRole('button', { name: 'Restore' }).click()
    await expect(page.getByRole('heading', { name: 'Archived' })).toHaveCount(0)
    expect(seen.archived).toBe('f1')
    expect(seen.restored).toBe('f1')
  })

  test('a customer fills its fields in inline', async ({ page, request }) => {
    const customers = await api<{ id: string }[]>(request, mintToken(), '/customers', { method: 'GET' })
    test.skip(!customers?.length, 'the shop has no customer to open')
    const seen = await standIn(page, [
      made('segment', { labels: { en: 'Segment' }, type: 'select', options: [{ key: 'retail', labels: { en: 'Retail' } }] }),
      made('since', { labels: { en: 'Customer since' }, type: 'date' }),
    ])
    await page.goto(`/customers/${customers[0].id}?edit=1`)

    const panel = page.getByTestId('custom-fields-panel')
    await expect(panel.getByRole('heading', { name: 'Custom fields' })).toBeVisible()
    await panel.getByLabel('Segment').selectOption({ label: 'Retail' })
    await panel.getByLabel('Customer since').fill('2026-01-15')
    await panel.getByLabel('Segment').focus()
    await expect.poll(() => seen.values).toEqual([{ segment: 'retail' }, { since: '2026-01-15' }])
  })

  test('the real API answers and changes nothing', async ({ request }) => {
    const token = mintToken()
    const before = await api<Field[]>(request, token, '/custom-fields', { method: 'GET' })
    expect(Array.isArray(before)).toBe(true)

    const call = (method: string, path: string, data?: unknown, as = token) =>
      request.fetch(`${API_BASE_URL}${path}`, { method, headers: { Authorization: `Bearer ${as}`, 'content-type': 'application/json' }, data })

    const staff = await call('POST', '/custom-fields', { entity: 'customer', key: 'segment', labels: { en: 'Segment' }, type: 'text' },
      mintToken('customer_user'))
    expect(staff.status()).toBe(403)
    // Custom fields are for owners and admins only (the service checks it):
    // the role guard on /api/v1 turns a customer_user away for the role, as
    // no rule can let them in (#231 follow-up).
    expect((await staff.json()).error.code).toBe('FORBIDDEN')
    expect((await call('POST', '/custom-fields', { entity: 'product', key: 'x', labels: { en: 'X' }, type: 'text' })).status()).toBe(400)
    const noOptions = await call('POST', '/custom-fields', { entity: 'customer', key: 'segment', labels: { en: 'Segment' }, type: 'select' })
    expect(noOptions.status()).toBe(422)
    expect((await noOptions.json()).error.code).toBe('CUSTOM_FIELD_OPTIONS_REQUIRED')
    expect((await call('PUT', `/custom-fields/${MISSING}`, { labels: { en: 'X' }, type: 'text', options: null, required: false, show_on_pdf: false })).status()).toBe(404)
    expect((await call('GET', `/custom-field-values/customer/${MISSING}`)).status()).toBe(404)
    expect((await call('PUT', `/custom-field-values/customer/${MISSING}`, { values: {} })).status()).toBe(404)

    const after = await api<Field[]>(request, token, '/custom-fields', { method: 'GET' })
    expect(after).toEqual(before)
  })
})
