import { createHmac, randomUUID } from 'node:crypto'
import { test as base, expect, type APIRequestContext, type Page } from '@playwright/test'
import { SHOP_TIME_ZONE } from './shop-zone'

// Shared E2E setup: a signed-in owner session for the real local backend.
//
// The backend's CORS only allows the deployed frontend origin, so API calls
// from the dev server are routed through Playwright and answered with a CORS
// header for this origin. Request and response bodies pass through untouched.
const SECRET = process.env.E2E_JWT_SECRET ?? ''
const TENANT_ID = process.env.E2E_TENANT_ID ?? ''
export const API_BASE_URL = process.env.E2E_API_BASE_URL ?? 'https://api-commerceos.dev.localhost/api/v1'
export const CONFIGURED = SECRET !== '' && TENANT_ID !== ''
export const NOT_CONFIGURED_REASON =
  'E2E needs E2E_JWT_SECRET (backend JWT_SECRET) and E2E_TENANT_ID (a tenant_settings.tenant_id) -- see playwright.config.ts'

function b64url(value: object): string {
  return Buffer.from(JSON.stringify(value)).toString('base64url')
}

// Same shape lm2 issues (backend/infrastructure/middleware/auth.go Claims).
// userId: the same user across tokens (e.g. one put in a group); a new
// one each time by default.
export function mintToken(role = 'customer_owner', tenantId = TENANT_ID, userId = randomUUID()): string {
  const now = Math.floor(Date.now() / 1000)
  const header = b64url({ alg: 'HS256', typ: 'JWT' })
  const payload = b64url({ user_id: userId, tenant_id: tenantId, role, iat: now, exp: now + 3600 })
  const signature = createHmac('sha256', SECRET).update(`${header}.${payload}`).digest('base64url')
  return `${header}.${payload}.${signature}`
}

async function signIn(page: Page, token: string, appearance: 'light' | 'dark' | 'system', look: Look | null) {
  await page.addInitScript(([jwt, theme, look]) => {
    localStorage.setItem('commerceos_jwt', jwt)
    localStorage.setItem('commerceos_scanner_jwt', jwt)
    // Initial appearance only -- a choice made during the test must survive reloads.
    if (localStorage.getItem('commerceos.theme') === null) localStorage.setItem('commerceos.theme', theme)
    // null: no look of one's own, so the shop default shows.
    if (look !== null && localStorage.getItem('commerceos.look') === null) localStorage.setItem('commerceos.look', look)
  }, [token, appearance, look] as const)

  const apiOrigin = new URL(API_BASE_URL).origin
  await page.route(`${apiOrigin}/**`, async route => {
    const origin = await route.request().headerValue('origin')
    const cors = {
      'access-control-allow-origin': origin ?? '*',
      'access-control-allow-headers': 'Content-Type, Authorization',
      'access-control-allow-methods': 'GET, POST, PATCH, PUT, DELETE, OPTIONS',
    }
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: cors })
      return
    }
    const response = await route.fetch()
    // Until the backend image with /settings/appearance is deployed the live
    // API 404s it -- answer with the defaults then, as the real one would.
    if (response.status() === 404 && route.request().method() === 'GET' && route.request().url().endsWith('/settings/appearance')) {
      await route.fulfill({ response, status: 200, headers: { ...response.headers(), ...cors }, json: { data: DEFAULT_APPEARANCE_RESPONSE, error: null } })
      return
    }
    await route.fulfill({ response, headers: { ...response.headers(), ...cors } })
  })
}

export const DEFAULT_APPEARANCE_RESPONSE = {
  default_look: 'wallet', corners: 'normal', text_size: 'normal', density: 'comfortable', updated_at: null,
}

export type Look = 'wallet' | 'graphite'

interface Fixtures {
  token: string
  appearance: 'light' | 'dark' | 'system'
  // The person's own look; null follows the shop default.
  look: Look | null
}

export const test = base.extend<Fixtures>({
  appearance: ['light', { option: true }],
  look: ['wallet' as Look | null, { option: true }],
  token: async ({}, use) => { await use(CONFIGURED ? mintToken() : '') },
  page: async ({ page, token, appearance, look }, use) => {
    test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
    await signIn(page, token, appearance, look)
    await use(page)
    // Requests still on their way when the test ends (a page polling, say)
    // would otherwise fail the test once the page closes under them.
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  },
})

export { expect }

// Direct API call with the test session (setup/teardown of test data).
// Uses Playwright's request context, which honours ignoreHTTPSErrors.
export async function api<T>(
  request: APIRequestContext, token: string, path: string, init: { method: string; body?: unknown },
): Promise<T> {
  const res = await request.fetch(`${API_BASE_URL}${path}`, {
    method: init.method,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
    data: init.body,
  })
  const body = await res.json().catch(() => ({}))
  if (!res.ok()) throw new Error(`${init.method} ${path} -> ${res.status()} ${JSON.stringify(body)}`)
  return (body as { data: T }).data
}

// A throwaway product with one SKU, for an order line or a stock page: a
// sales order line needs a product (or must be a free line, which is never
// picked or packed), and the local shop may have none. With stock, the SKU
// gets a lot in the warehouse and a receipt of that many units. remove()
// deletes it again; a product with stock history can't be deleted (the shop
// archives it instead), so a failed delete is left alone.
export interface E2EStock { warehouseId: string; quantity: number; lot?: string; expiry?: string }
export interface E2EProduct { productId: string; skuId: string; skuCode: string; batchId: string | null; remove: () => Promise<void> }
export async function makeProduct(request: APIRequestContext, token: string, name: string, stock?: E2EStock): Promise<E2EProduct> {
  const product = await api<{ id: string }>(request, token, '/pms/products', { method: 'POST', body: { name, status: 'active' } })
  const variant = await api<{ id: string }>(request, token, `/pms/products/${product.id}/variants`, { method: 'POST', body: { name: 'Default' } })
  const code = `E2E-${randomUUID().slice(0, 8)}`
  const sku = await api<{ id: string }>(request, token, `/pms/variants/${variant.id}/skus`, {
    method: 'POST', body: { sku_code: code, price_minor_units: 500, currency_code: 'EUR', status: 'active', tracks_expiry: !!stock?.expiry },
  })
  let batchId: string | null = null
  if (stock) {
    const batch = await api<{ id: string }>(request, token, `/inventory/skus/${sku.id}/batches`, {
      method: 'POST', body: { warehouse_id: stock.warehouseId, lot_number: stock.lot ?? code, ...(stock.expiry ? { expiry_date: stock.expiry } : {}) },
    })
    batchId = batch.id
    await api(request, token, `/inventory/skus/${sku.id}/movements`, {
      method: 'POST', body: { warehouse_id: stock.warehouseId, batch_id: batch.id, type: 'receipt', quantity_delta: stock.quantity },
    })
  }
  return {
    productId: product.id,
    skuId: sku.id,
    skuCode: code,
    batchId,
    remove: () => api(request, token, `/pms/products/${product.id}`, { method: 'DELETE' }).then(() => undefined, () => undefined),
  }
}

// Removes a bank account a test made. One with bookings in the ledger
// can't be deleted (BANK_ACCOUNT_HAS_BOOKINGS; older backends answered 500
// on the journal_lines key): it is made inactive instead, renamed and its
// IBAN freed, so a later run neither finds it by name nor clashes on IBAN.
interface E2EBankAccount { name: string; kind: string; provider: string | null; currency: string; opening_balance_minor: number; opening_date: string | null }
export async function removeBankAccount(request: APIRequestContext, token: string, id: string): Promise<void> {
  try {
    await api(request, token, `/bank-accounts/${id}`, { method: 'DELETE' })
  } catch (err) {
    if (!/BANK_ACCOUNT_HAS_BOOKINGS|journal_lines/.test(String(err))) throw err
    const a = await api<E2EBankAccount>(request, token, `/bank-accounts/${id}`, { method: 'GET' })
    await api(request, token, `/bank-accounts/${id}`, {
      method: 'PUT',
      body: {
        name: `${a.name} (kept: has bookings)`.slice(0, 80), kind: a.kind, provider: a.provider, iban: null, currency: a.currency,
        active: false, opening_balance_minor: a.opening_balance_minor, opening_date: a.opening_date,
      },
    })
  }
}

// A throwaway sales order of the test's own (one free line, no stock), for
// a spec that only needs some order to open. Not "the shop's newest order":
// that is often another spec's, deleted under it half way (#224).
// undefined when the shop has no warehouse or sales VAT code; remove()
// deletes it again.
export interface E2EOrder { id: string; remove: () => Promise<void> }
export async function makeOrder(request: APIRequestContext, token: string, status = 'processing'): Promise<E2EOrder | undefined> {
  const [warehouse] = await api<{ id: string }[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  const vat = (await api<{ id: string; kind: string; active: boolean }[]>(request, token, '/vat-codes', { method: 'GET' }))
    .find(c => c.kind === 'sales' && c.active)
  if (!warehouse || !vat) return undefined
  const { sales_order: order } = await api<{ sales_order: { id: string } }>(request, token, '/sales-orders', { method: 'POST', body: {
    warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(), status,
    billing: { first_name: 'Jan', last_name: 'Voorbeeld (e2e)', email: 'jan@example.com' },
    total_minor_units: 1210, tax_total_minor_units: 210,
    line_items: [{ free_line: true, name: 'Item (e2e)', vat_code_id: vat.id, quantity: 1, price_minor_units: 1000,
      subtotal_minor_units: 1000, subtotal_tax_minor_units: 210, total_minor_units: 1000, total_tax_minor_units: 210 }],
  } })
  return {
    id: order.id,
    remove: () => api(request, token, `/sales-orders/${order.id}`, { method: 'DELETE' }).then(() => undefined, () => undefined),
  }
}

// The shop's first warehouse; the tests that need stock skip without one.
export async function firstWarehouse(request: APIRequestContext, token: string): Promise<{ id: string; name: string } | undefined> {
  const [warehouse] = await api<{ id: string; name: string }[]>(request, token, '/inventory/warehouses', { method: 'GET' })
  return warehouse
}

// Shop-wide settings a test saves on the real backend: read them first and
// put them back afterwards, also when the test fails. GET the path, then PUT
// the same body (without updated_at) to restore.
export async function keepSetting(request: APIRequestContext, path: string): Promise<() => Promise<void>> {
  const saved = await api<Record<string, unknown>>(request, mintToken(), path, { method: 'GET' })
  return async () => {
    const { updated_at: _ignored, ...input } = saved
    await api(request, mintToken(), path, { method: 'PUT', body: input })
  }
}

// The shop's module switches, put back one by one afterwards.
export async function keepModules(request: APIRequestContext): Promise<() => Promise<void>> {
  const saved = await api<{ id: string; enabled: boolean }[]>(request, mintToken(), '/settings/modules', { method: 'GET' })
  return async () => {
    const now = await api<{ id: string; enabled: boolean }[]>(request, mintToken(), '/settings/modules', { method: 'GET' })
    // Turn on first, then off, so a module's dependencies are on when it is.
    const changed = saved.filter(m => now.find(n => n.id === m.id)?.enabled !== m.enabled)
    for (const m of [...changed.filter(m => m.enabled), ...changed.filter(m => !m.enabled).reverse()]) {
      await api(request, mintToken(), `/settings/modules/${m.id}`, { method: 'PUT', body: { enabled: m.enabled } })
    }
  }
}

/**
 * The shop's calendar date, n days from today, as YYYY-MM-DD. The test shop
 * runs on SHOP_TIME_ZONE (global-setup), and the app counts days in that
 * zone: a UTC date is a day behind just after midnight in Amsterdam.
 */
export function shopDate(n = 0): string {
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: SHOP_TIME_ZONE, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
  const d = new Date(`${today}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}
