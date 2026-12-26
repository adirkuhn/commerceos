// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { AutoRefundSection } from '../AutoRefundSection'
import { clearRulesCache } from '../../auth/useCanWrite'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import type { RefundRouteSetting } from '../../oms/types'

const auth = vi.hoisted(() => ({ role: 'customer_owner', rules: [] as string[] }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 },
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

const defaults: RefundRouteSetting[] = [
  { route: 'woocommerce', automatic: false, default_automatic: false },
  { route: 'stripe', automatic: true, default_automatic: true },
  { route: 'revolut', automatic: true, default_automatic: true },
]

beforeEach(() => {
  auth.role = 'customer_owner'
  auth.rules = []
  clearRulesCache()
})
afterEach(() => vi.unstubAllGlobals())

describe('AutoRefundSection', () => {
  it('shows each route with its switch, WooCommerce off by default', async () => {
    recordWrites(() => ({ routes: defaults }))
    render(<AutoRefundSection />)
    expect(await screen.findByRole('switch', { name: 'Send refunds through WooCommerce automatically' })).not.toBeChecked()
    expect(screen.getByRole('switch', { name: 'Send refunds through Stripe automatically' })).toBeChecked()
    expect(screen.getByRole('switch', { name: 'Send refunds through Revolut automatically' })).toBeChecked()
    expect(screen.getByText(/Refunds already waiting stay on Refunds to pay/)).toBeInTheDocument()
  })

  it('switches one route, sending only that route', async () => {
    const bodies: string[] = []
    const writes = recordWrites((method) => ({ routes: method === 'PUT' ? [{ ...defaults[0], automatic: true }, defaults[1], defaults[2]] : defaults }))
    const stubbed = globalThis.fetch
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.body) bodies.push(String(init.body))
      return stubbed(input, init)
    }))
    render(<AutoRefundSection />)

    fireEvent.click(await screen.findByRole('switch', { name: 'Send refunds through WooCommerce automatically' }))

    await waitFor(() => expect(screen.getByRole('switch', { name: 'Send refunds through WooCommerce automatically' })).toBeChecked())
    expect(bodies).toEqual([JSON.stringify({ routes: [{ route: 'woocommerce', automatic: true }] })])
    expect(screen.getByText('Saved')).toBeInTheDocument()
    expectWritesCoveredBy('refunds.automaticSetting', writes)
  })

  it('shows a failed save', async () => {
    let calls = 0
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls++
      if (calls === 1) return { ok: true, status: 200, json: async () => ({ data: { routes: defaults }, error: null }) }
      return { ok: false, status: 422, json: async () => ({ data: null, error: { code: 'REFUND_ROUTE_UNKNOWN', message: 'x' } }) }
    }))
    render(<AutoRefundSection />)
    fireEvent.click(await screen.findByRole('switch', { name: 'Send refunds through Stripe automatically' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('There is no such refund route to switch.')
  })

  it('is read-only for a user without the rule', async () => {
    auth.role = 'customer_user'
    recordWrites(() => ({ routes: defaults }))
    render(<AutoRefundSection />)
    expect(await screen.findByRole('switch', { name: 'Send refunds through Stripe automatically' })).toBeDisabled()
  })
})
