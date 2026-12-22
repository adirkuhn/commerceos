import { createHmac, randomUUID } from 'node:crypto'
import { request } from '@playwright/test'
import { createTestShop } from './test-shop'
import { SHOP_TIME_ZONE } from './shop-zone'

// With E2E_TEST_SHOP=1 and no E2E_TENANT_ID, the whole run uses one
// throwaway test shop instead of the dev shop: made here, set up like a
// working shop, and purged by global teardown (it is on the ledger). CI runs
// this way (.github/workflows/e2e.yml); it is also the way to run the suite
// against a stack whose shops must not be touched.
//
// Workers inherit the environment set here, so fixtures.ts signs its tokens
// for the new shop.
const API_BASE_URL = process.env.E2E_API_BASE_URL ?? 'https://api-commerceos.dev.localhost/api/v1'

// Every module but the assistant, which calls an outside AI service.
const MODULES_OFF = new Set(['assistant'])

export function token(tenantId: string, secret: string): string {
  const b64 = (v: object) => Buffer.from(JSON.stringify(v)).toString('base64url')
  const now = Math.floor(Date.now() / 1000)
  const head = `${b64({ alg: 'HS256', typ: 'JWT' })}.${b64({ user_id: randomUUID(), tenant_id: tenantId, role: 'customer_owner', iat: now, exp: now + 3600 })}`
  return `${head}.${createHmac('sha256', secret).update(head).digest('base64url')}`
}

// The module switches specs need on are switched on here, once, before any
// spec runs. A spec that switched a shared module on and back off around
// its tests could switch it off under another spec running alongside (#224).
// For the dev shop, global teardown switches back off what this turned on.
const MODULES_ON = ['invoices']

export const SWITCHED_ON_ENV = 'E2E_MODULES_SWITCHED_ON'

async function switchOnForDevShop(tenantId: string, secret: string) {
  const ctx = await request.newContext({
    ignoreHTTPSErrors: true,
    extraHTTPHeaders: { Authorization: `Bearer ${token(tenantId, secret)}` },
  })
  try {
    const res = await ctx.get(`${API_BASE_URL}/settings/modules`)
    if (!res.ok()) throw new Error(`e2e setup: GET /settings/modules -> ${res.status()} ${await res.text()}`)
    const modules = ((await res.json()) as { data: { id: string; enabled: boolean }[] }).data
    const switched: string[] = []
    for (const id of MODULES_ON) {
      if (modules.find(m => m.id === id)?.enabled !== false) continue
      const put = await ctx.put(`${API_BASE_URL}/settings/modules/${id}`, { data: { enabled: true } })
      if (!put.ok()) throw new Error(`e2e setup: PUT /settings/modules/${id} -> ${put.status()} ${await put.text()}`)
      switched.push(id)
    }
    // Global teardown runs in this same process and reads it back.
    process.env[SWITCHED_ON_ENV] = switched.join(',')
  } finally {
    await ctx.dispose()
  }
}

export default async function globalSetup() {
  // Without the settings every spec skips; nothing to switch on.
  if (process.env.E2E_TENANT_ID && process.env.E2E_JWT_SECRET) {
    await switchOnForDevShop(process.env.E2E_TENANT_ID, process.env.E2E_JWT_SECRET)
    return
  }
  // A test shop has every module but MODULES_OFF switched on below,
  // MODULES_ON among them.
  if (process.env.E2E_TEST_SHOP !== '1' || process.env.E2E_TENANT_ID) return
  const secret = process.env.E2E_JWT_SECRET ?? ''
  if (!secret) throw new Error('E2E_TEST_SHOP=1 needs E2E_JWT_SECRET')

  const tenantId = createTestShop()
  // The local stack's Traefik serves a self-signed certificate.
  const ctx = await request.newContext({
    ignoreHTTPSErrors: true,
    extraHTTPHeaders: { Authorization: `Bearer ${token(tenantId, secret)}` },
  })
  const call = async (path: string, method: string, body?: unknown) => {
    const res = await ctx.fetch(`${API_BASE_URL}${path}`, { method, data: body })
    if (!res.ok()) throw new Error(`test shop setup: ${method} ${path} -> ${res.status()} ${await res.text()}`)
    return ((await res.json()) as { data: unknown }).data
  }

  // Modules in the order of what they build on: the list is in that order.
  const modules = await call('/settings/modules', 'GET') as { id: string; enabled: boolean }[]
  for (const m of modules) {
    if (!m.enabled && !MODULES_OFF.has(m.id)) await call(`/settings/modules/${m.id}`, 'PUT', { enabled: true })
  }
  // Without a timezone every page shows a banner asking for one.
  await call('/settings/tenant', 'PATCH', { timezone: SHOP_TIME_ZONE, date_format: 'DD/MM/YYYY' })
  // Specs that change the company profile put back what they read, and a
  // profile without a legal name can't be saved back.
  const profile = await call('/settings/company-profile', 'GET') as Record<string, unknown> & { address: Record<string, unknown> }
  const { updated_at: _ignored, ...input } = profile
  await call('/settings/company-profile', 'PUT', {
    ...input,
    legal_name: 'E2E Test Shop B.V.',
    address: { ...profile.address, postal_code: '1000 AA', city: 'Amsterdam', country: 'NL' },
  })
  // Specs that need stock use the shop's first warehouse.
  const warehouse = await call('/inventory/warehouses', 'POST', { name: 'Main warehouse' }) as { id: string }

  // Specs that open "the shop's first" customer, product or order skip in
  // an empty shop: give it one of each, like a shop in use. Not named
  // "(e2e)", so the specs' leftover sweeps keep them.
  const customer = await call('/customers', 'POST', { first_name: 'Sample', last_name: 'Customer' }) as { id: string }
  const product = await call('/pms/products', 'POST', { name: 'Sample product', status: 'active' }) as { id: string }
  const variant = await call(`/pms/products/${product.id}/variants`, 'POST', { name: 'Default' }) as { id: string }
  const sku = await call(`/pms/variants/${variant.id}/skus`, 'POST', {
    sku_code: 'SAMPLE-1', price_minor_units: 1000, currency_code: 'EUR', status: 'active', tracks_expiry: false,
  }) as { id: string }
  await call('/sales-orders', 'POST', {
    status: 'processing', warehouse_id: warehouse.id, customer_id: customer.id, currency_code: 'EUR', occurred_at: new Date().toISOString(),
    billing: { first_name: 'Sample', last_name: 'Customer', address_1: 'Voorbeeldstraat 1', postcode: '1000 AA', city: 'Amsterdam', country: 'NL', email: 'sample@example.com' },
    line_items: [{ sku_id: sku.id, name: 'Sample product', quantity: 1, price_minor_units: 1000 }],
  })

  await ctx.dispose()

  process.env.E2E_TENANT_ID = tenantId
  console.log(`e2e: test shop ${tenantId}`)
}
