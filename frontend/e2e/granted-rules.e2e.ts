import { randomUUID } from 'node:crypto'
import type { APIRequestContext } from '@playwright/test'
import { test, expect, api, mintToken, keepModules, removeBankAccount, CONFIGURED, API_BASE_URL } from './fixtures'

// An owner grants a read-only user (customer_user) one rule on the Users
// page's terms -- "create products", "import statements", "create orders"
// -- and the user then sees the action and carries it through, every step
// of it (#222, #207), without changing anything that existed before it
// (#231). The group, its grant and everything the test made are removed
// again.
const READER = randomUUID()
const run = randomUUID().slice(0, 8)

type Group = { id: string }

// A group holding rule, with the reader in it; returns its removal.
async function grant(request: APIRequestContext, rule: string): Promise<() => Promise<void>> {
  const owner = mintToken()
  const group = await api<Group>(request, owner, '/iam/groups', { method: 'POST', body: { name: `E2E granted ${rule} ${run}` } })
  await api(request, owner, `/iam/groups/${group.id}/members`, { method: 'POST', body: { user_id: READER } })
  await api(request, owner, `/iam/groups/${group.id}/permissions`, { method: 'POST', body: { rule } })
  return () => api(request, mintToken(), `/iam/groups/${group.id}`, { method: 'DELETE' }).then(() => undefined)
}

// The browser signs in as the read-only reader.
test.use({ token: async ({}, use) => { await use(CONFIGURED ? mintToken('customer_user', undefined, READER) : '') } })

test.describe('rules granted to a read-only user', () => {
  test('granted "create products", the user creates a simple product with its SKU', async ({ page, request }) => {
    const name = `E2E granted product ${run}`
    const code = `E2E-G-${run}`
    const revoke = await grant(request, 'pms.products.create')
    let productId = ''
    try {
      await page.goto('/products')
      await page.getByRole('button', { name: 'New product' }).click()
      await page.getByLabel('Name', { exact: true }).fill(name)
      await page.getByLabel('SKU code').fill(code)
      await page.getByLabel('Price', { exact: true }).fill('4.50')
      await page.getByRole('button', { name: 'Create product' }).click()

      await expect(page).toHaveURL(/\/products\/[0-9a-f-]{36}/)
      productId = page.url().split('/products/')[1].split(/[?#]/)[0]
      await expect(page.getByRole('alert')).toHaveCount(0)
      const detail = await api<{ variants: { skus: { sku_code: string }[] }[] }>(request, mintToken(), `/pms/products/${productId}`, { method: 'GET' })
      expect(detail.variants).toHaveLength(1)
      expect(detail.variants[0].skus.map(s => s.sku_code)).toEqual([code])
    } finally {
      if (productId) await api(request, mintToken(), `/pms/products/${productId}`, { method: 'DELETE' }).catch(() => undefined)
      await revoke()
    }
  })

  // #231 follow-up: collections are open to rules (no fixed owner/admin
  // gate any more); settings stay owner-only and are not offered.
  test('granted "create collections", the user adds a collection; owner-only rules are not offered', async ({ request }) => {
    const owner = mintToken()
    const reader = mintToken('customer_user', undefined, READER)
    const body = { name: `E2E granted collection ${run}`, slug: `e2e-granted-${run}`, type: 'manual', sort: 'manual' }
    const create = () => request.fetch(`${API_BASE_URL}/collections`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${reader}` }, data: body,
    })
    const offered = (await api<{ rules: { rule: string }[] }>(request, owner, '/iam/permission-rules', { method: 'GET' })).rules.map(r => r.rule)
    expect(offered).toContain('pms.collections.create')
    expect(offered).not.toContain('settings.tenant.update')

    const refused = await create()
    expect(refused.status()).toBe(403)
    expect((await refused.json()).error.code).toBe('READ_ONLY_ROLE')

    const revoke = await grant(request, 'pms.collections.create')
    let id = ''
    try {
      const res = await create()
      expect(res.status()).toBe(201)
      id = (await res.json()).data.id
    } finally {
      if (id) await api(request, owner, `/collections/${id}`, { method: 'DELETE' }).catch(() => undefined)
      await revoke()
    }
  })

  // #243: saving an existing manual collection is one call, so "update
  // collections" alone saves its name and products together.
  test('granted "update collections", the user edits a manual collection\'s name and products', async ({ page, request }) => {
    const owner = mintToken()
    type Product = { id: string }
    const first = await api<Product>(request, owner, '/pms/products', { method: 'POST', body: { name: `E2E granted first ${run}`, status: 'active' } })
    const second = await api<Product>(request, owner, '/pms/products', { method: 'POST', body: { name: `E2E granted second ${run}`, status: 'active' } })
    const collection = await api<{ id: string }>(request, owner, '/collections', {
      method: 'POST',
      body: { name: `E2E granted edit ${run}`, slug: `e2e-granted-edit-${run}`, type: 'manual', sort: 'manual', product_ids: [first.id] },
    })
    const revoke = await grant(request, 'pms.collections.update')
    try {
      await page.goto(`/collections/${collection.id}`)
      await page.getByLabel('Name', { exact: true }).fill(`E2E granted edited ${run}`)
      await page.getByRole('button', { name: `Remove E2E granted first ${run}` }).click()
      await page.getByLabel('Search products to add').fill(`E2E granted second ${run}`)
      await page.getByRole('button', { name: `E2E granted second ${run}` }).click()
      await page.getByRole('button', { name: 'Save' }).click()

      await expect(page).toHaveURL(/\/collections(\?|$)/)
      const saved = await api<{ name: string; product_ids: string[] }>(request, owner, `/collections/${collection.id}`, { method: 'GET' })
      expect(saved.name).toBe(`E2E granted edited ${run}`)
      expect(saved.product_ids).toEqual([second.id])
    } finally {
      await api(request, owner, `/collections/${collection.id}`, { method: 'DELETE' }).catch(() => undefined)
      for (const p of [first, second]) await api(request, owner, `/pms/products/${p.id}`, { method: 'DELETE' }).catch(() => undefined)
      await revoke()
    }
  })

  // #231 follow-up: writes whose use case checks for an owner or admin
  // (couriers, custom fields, ...) take no rule either: not offered, named
  // as owner-only, and the reader is turned away for the role.
  test('a write checked for owners and admins in its use case offers no rule', async ({ request }) => {
    const owner = mintToken()
    const reader = mintToken('customer_user', undefined, READER)
    const catalogue = await api<{ rules: { rule: string }[]; owner_only: string[] }>(request, owner, '/iam/permission-rules', { method: 'GET' })
    const offered = catalogue.rules.map(r => r.rule)
    for (const rule of ['deliveries.couriers.create', 'settings.custom_fields.create']) {
      expect(offered).not.toContain(rule)
      expect(catalogue.owner_only).toContain(rule)
    }
    expect(catalogue.owner_only).not.toContain('pms.collections.create')

    const res = await request.fetch(`${API_BASE_URL}/custom-fields`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${reader}` },
      data: { entity: 'customer', label: `E2E owner-only ${run}`, type: 'text' },
    })
    expect(res.status()).toBe(403)
    const err = (await res.json()).error
    expect(err.code).toBe('FORBIDDEN')
    expect(err.message).toBe('insufficient role')
  })

  test('granted "import statements", the user reads, maps and imports a CSV', async ({ page, request }) => {
    const restoreModules = await keepModules(request)
    const owner = mintToken()
    for (const id of ['invoices', 'financial']) await api(request, owner, `/settings/modules/${id}`, { method: 'PUT', body: { enabled: true } })
    const name = `E2E granted import ${run}`
    const account = await api<{ id: string }>(request, owner, '/bank-accounts', { method: 'POST', body: { name, kind: 'bank', iban: null, currency: 'EUR', active: true } })
    const revoke = await grant(request, 'finance.bank_imports.create')
    try {
      await page.goto('/bank')
      await page.getByRole('button', { name: 'Import statement' }).click()
      const dialog = page.getByRole('dialog')
      await dialog.getByLabel('Account', { exact: true }).selectOption(account.id)
      await dialog.getByLabel('Statement file').setInputFiles({
        name: 'e2e-granted.csv', mimeType: 'text/csv',
        buffer: Buffer.from('Datum;Omschrijving;Bedrag\n05-11-2026;Example Client;40,00\n06-11-2026;Coffee beans;-12,50\n'),
      })
      const map = dialog.getByRole('region', { name: 'Which column holds what?' })
      await map.getByLabel('Column 1').selectOption('date')
      await map.getByLabel('Column 2').selectOption('description')
      await map.getByLabel('Column 3').selectOption('amount')
      await map.getByLabel('Decimal comma (1.234,56)').check()
      await dialog.getByRole('button', { name: 'Save columns and import' }).click()
      await expect(dialog.getByText(`${name}: 2 added, 0 already there`)).toBeVisible()
    } finally {
      for (const i of await api<{ id: string; added: number }[]>(request, mintToken(), `/bank-accounts/${account.id}/imports`, { method: 'GET' })) {
        if (i.added > 0) await api(request, mintToken(), `/bank-imports/${i.id}`, { method: 'DELETE' })
      }
      await removeBankAccount(request, mintToken(), account.id)
      await revoke()
      await restoreModules()
    }
  })

  // #231: "create orders" saves, discards and confirms the user's own
  // draft orders, not a colleague's.
  test('granted "create orders", the user changes only their own draft orders', async ({ request }) => {
    const owner = mintToken()
    const reader = mintToken('customer_user', undefined, READER)
    const revoke = await grant(request, 'oms.sales_orders.create')
    const colleagues = await api<{ id: string }>(request, owner, '/sales-order-drafts', { method: 'POST', body: { content: { customer_note: `E2E colleague ${run}` } } })
    let mine = ''
    const send = (method: string, id: string, body?: unknown) =>
      request.fetch(`${API_BASE_URL}/sales-order-drafts/${id}`, {
        method, headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${reader}` }, data: body,
      })
    try {
      for (const res of [await send('PUT', colleagues.id, { content: { customer_note: 'changed' } }), await send('DELETE', colleagues.id)]) {
        expect(res.status()).toBe(403)
        expect((await res.json()).error.code).toBe('SALES_ORDER_DRAFT_NOT_YOURS')
      }
      // Confirming a draft removes it: only one's own, too. Refused before
      // anything is written (the warehouse is never looked at).
      const confirm = await request.fetch(`${API_BASE_URL}/sales-orders`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${reader}` },
        data: { draft_id: colleagues.id, warehouse_id: randomUUID(), currency_code: 'EUR', occurred_at: new Date().toISOString(),
          line_items: [{ free_line: true, name: 'E2E line', quantity: 1, price_minor_units: 100 }] },
      })
      expect(confirm.status()).toBe(403)
      expect((await confirm.json()).error.code).toBe('SALES_ORDER_DRAFT_NOT_YOURS')
      const kept = await api<{ content: { customer_note: string } }>(request, owner, `/sales-order-drafts/${colleagues.id}`, { method: 'GET' })
      expect(kept.content.customer_note).toBe(`E2E colleague ${run}`)

      mine = (await api<{ id: string }>(request, reader, '/sales-order-drafts', { method: 'POST', body: { content: { customer_note: 'mine' } } })).id
      expect((await send('PUT', mine, { content: { customer_note: 'mine, changed' } })).status()).toBe(200)
      expect((await send('DELETE', mine)).status()).toBe(204)
      mine = ''
    } finally {
      if (mine) await api(request, owner, `/sales-order-drafts/${mine}`, { method: 'DELETE' }).catch(() => undefined)
      await api(request, owner, `/sales-order-drafts/${colleagues.id}`, { method: 'DELETE' }).catch(() => undefined)
      await revoke()
    }
  })
})
