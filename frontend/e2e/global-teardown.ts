import { request } from '@playwright/test'
import { SWITCHED_ON_ENV, token } from './global-setup'
import { sweepTestShops } from './test-shop'

const API_BASE_URL = process.env.E2E_API_BASE_URL ?? 'https://api-commerceos.dev.localhost/api/v1'

// Runs after every suite, also when tests failed: no throwaway shop stays,
// and on the dev shop the modules global setup switched on are off again.
export default async function globalTeardown() {
  sweepTestShops()
  await switchBackOff()
}

async function switchBackOff() {
  const ids = (process.env[SWITCHED_ON_ENV] ?? '').split(',').filter(Boolean)
  const tenantId = process.env.E2E_TENANT_ID ?? ''
  const secret = process.env.E2E_JWT_SECRET ?? ''
  if (!ids.length || !tenantId || !secret) return
  const ctx = await request.newContext({ ignoreHTTPSErrors: true, extraHTTPHeaders: { Authorization: `Bearer ${token(tenantId, secret)}` } })
  try {
    for (const id of ids.reverse()) await ctx.put(`${API_BASE_URL}/settings/modules/${id}`, { data: { enabled: false } })
  } finally {
    await ctx.dispose()
  }
}
