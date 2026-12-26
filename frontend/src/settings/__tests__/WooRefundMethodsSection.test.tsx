// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { WooRefundMethodsSection, toWooRefundMethodInput } from '../WooRefundMethodsSection'
import { clearRulesCache } from '../../auth/useCanWrite'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import type { WooRefundMethod } from '../../oms/types'

const auth = vi.hoisted(() => ({ role: 'customer_owner', rules: [] as string[] }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 },
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

const methods: WooRefundMethod[] = [
  { payment_method: '', title: '', orders: 1, mode: 'by_hand', max_order_age_days: null, recheck_after_hours: 0, saved: false },
  { payment_method: 'bacs', title: 'Bank transfer', orders: 3, mode: 'by_hand', max_order_age_days: null, recheck_after_hours: 0, saved: false },
  { payment_method: 'stripe', title: 'Card', orders: 9, mode: 'gateway', max_order_age_days: 30, recheck_after_hours: 48, saved: true },
]

// fetchBodies records the body of every write.
function fetchBodies(): string[] {
  const bodies: string[] = []
  const stubbed = globalThis.fetch
  vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    if (init?.body) bodies.push(String(init.body))
    return stubbed(input, init)
  }))
  return bodies
}

beforeEach(() => {
  auth.role = 'customer_owner'
  auth.rules = []
  clearRulesCache()
})
afterEach(() => vi.unstubAllGlobals())

describe('WooRefundMethodsSection', () => {
  it('shows every method with its setting, by hand by default', async () => {
    recordWrites(() => methods)
    render(<WooRefundMethodsSection />)

    expect(await screen.findByRole('combobox', { name: 'How refunds of bacs are paid back' })).toHaveValue('by_hand')
    expect(screen.getByText('Bank transfer')).toBeInTheDocument()
    expect(screen.getByText('3 orders')).toBeInTheDocument()
    expect(screen.getByText('1 order')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'How refunds of (no payment method) are paid back' })).toHaveValue('by_hand')
    expect(screen.getByRole('combobox', { name: 'How refunds of stripe are paid back' })).toHaveValue('gateway')
    expect(screen.getByRole('spinbutton', { name: 'Max order age in days for stripe' })).toHaveValue(30)
    expect(screen.getByRole('spinbutton', { name: 'Max order age in days for bacs' })).toHaveValue(null)
    expect(screen.getByRole('spinbutton', { name: 'Check again after hours for stripe' })).toHaveValue(48)
    expect(screen.getAllByRole('option', { name: 'Through the gateway' })).toHaveLength(3)
    expect(screen.getAllByRole('option', { name: 'Record in WooCommerce only' })).toHaveLength(3)
  })

  it('saves one row, sending only that method', async () => {
    const saved = { ...methods[1], mode: 'record' as const, max_order_age_days: 60, recheck_after_hours: 24, saved: true }
    const writes = recordWrites((method) => (method === 'PUT' ? [methods[0], saved, methods[2]] : methods))
    const bodies = fetchBodies()
    render(<WooRefundMethodsSection />)

    fireEvent.change(await screen.findByRole('combobox', { name: 'How refunds of bacs are paid back' }), { target: { value: 'record' } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Max order age in days for bacs' }), { target: { value: '60' } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Check again after hours for bacs' }), { target: { value: '24' } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Max order age in days for stripe' }), { target: { value: '7' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save bacs' }))

    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Saved'))
    expect(bodies).toEqual([JSON.stringify({ methods: [{ payment_method: 'bacs', mode: 'record', max_order_age_days: 60, recheck_after_hours: 24 }] })])
    expect(screen.getByRole('combobox', { name: 'How refunds of bacs are paid back' })).toHaveValue('record')
    expect(screen.getByRole('spinbutton', { name: 'Max order age in days for stripe' })).toHaveValue(7)
    expectWritesCoveredBy('refunds.wooCommerceMethods', writes)
  })

  it('clearing the age sends no limit', async () => {
    recordWrites(() => methods)
    const bodies = fetchBodies()
    render(<WooRefundMethodsSection />)

    fireEvent.change(await screen.findByRole('spinbutton', { name: 'Max order age in days for stripe' }), { target: { value: '' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save stripe' }))

    await waitFor(() => expect(bodies).toHaveLength(1))
    expect(JSON.parse(bodies[0])).toEqual({ methods: [{ payment_method: 'stripe', mode: 'gateway', max_order_age_days: null, recheck_after_hours: 48 }] })
  })

  it('shows a failed save', async () => {
    let calls = 0
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls++
      if (calls === 1) return { ok: true, status: 200, json: async () => ({ data: methods, error: null }) }
      return { ok: false, status: 422, json: async () => ({ data: null, error: { code: 'WOOCOMMERCE_REFUND_MAX_AGE_INVALID', message: 'x' } }) }
    }))
    render(<WooRefundMethodsSection />)
    fireEvent.click(await screen.findByRole('button', { name: 'Save stripe' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The order age limit is between 1 and 3650 days, or empty for no limit.')
  })

  it('shows a failed load', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 500, json: async () => ({ data: null, error: { code: 'INTERNAL', message: 'x' } }) })))
    render(<WooRefundMethodsSection />)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('says when there are no WooCommerce orders', async () => {
    recordWrites(() => [])
    render(<WooRefundMethodsSection />)
    expect(await screen.findByText('No WooCommerce orders yet.')).toBeInTheDocument()
  })

  it('is read-only for a user without the rule', async () => {
    auth.role = 'customer_user'
    recordWrites(() => methods)
    render(<WooRefundMethodsSection />)
    expect(await screen.findByRole('combobox', { name: 'How refunds of stripe are paid back' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Save stripe' })).not.toBeInTheDocument()
  })

  it('a user holding the rule can save', async () => {
    auth.role = 'customer_user'
    auth.rules = ['oms.woocommerce_refund_methods.update']
    recordWrites(() => methods)
    render(<WooRefundMethodsSection />)
    expect(await screen.findByRole('button', { name: 'Save stripe' })).toBeEnabled()
  })
})

describe('toWooRefundMethodInput', () => {
  it('reads empty as no limit and off', () => {
    expect(toWooRefundMethodInput('x', { mode: 'record', maxAge: ' ', recheck: '' })).toEqual({ payment_method: 'x', mode: 'record', max_order_age_days: null, recheck_after_hours: 0 })
    expect(toWooRefundMethodInput('', { mode: 'gateway', maxAge: '14', recheck: '6' })).toEqual({ payment_method: '', mode: 'gateway', max_order_age_days: 14, recheck_after_hours: 6 })
  })
})
