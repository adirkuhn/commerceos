// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import { PastOrdersInvoicing, runnable } from '../PastOrdersInvoicing'
import type { PastOrderCheck, PastOrderOutcome } from '../types'

// Invoicing past paid orders in bulk (#326).

const ready: PastOrderCheck = { sales_order_id: 'o-1', number: 'CO-1', source: 'woocommerce', payment_method: 'revolut_cc', currency: 'EUR',
  occurred_at: '2026-11-05T10:00:00Z', total_minor_units: 1210, ready: true }
const filed: PastOrderCheck = { ...ready, sales_order_id: 'o-2', number: 'CO-2', ready: false, error_code: 'INVOICE_ORDER_IN_FILED_PERIOD' }
const noAccount: PastOrderCheck = { ...ready, sales_order_id: 'o-3', number: 'CO-3', ready: false, error_code: 'PAYMENT_METHOD_NO_ACCOUNT' }

let writes: string[]
let bodies: Record<string, unknown>
let outcomes: PastOrderOutcome[]

beforeEach(() => {
  bodies = {}
  outcomes = [{ sales_order_id: 'o-1', ok: true, invoice_id: 'inv-1' }]
  writes = recordWrites((_method, path) => path.endsWith('/preview') ? { orders: [ready, filed, noAccount], more: false } : outcomes)
  const recorded = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (input, init) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    if (init?.body) bodies[new URL(url, 'http://localhost').pathname] = JSON.parse(String(init.body))
    return recorded(input, init)
  })
})

afterEach(() => vi.unstubAllGlobals())

describe('runnable', () => {
  it('takes ready orders, and filed-period ones only when included', () => {
    expect(runnable(ready, false)).toBe(true)
    expect(runnable(filed, false)).toBe(false)
    expect(runnable(filed, true)).toBe(true)
    expect(runnable(noAccount, true)).toBe(false)
  })
})

describe('PastOrdersInvoicing', () => {
  it('checks the range from the URL, then invoices the ready orders', async () => {
    renderAt(<PastOrdersInvoicing token="t" />, '/invoices', '/invoices/from-orders?from=2026-11-01&to=2026-11-30&source=woocommerce')

    await userEvent.click(screen.getByRole('button', { name: 'Check' }))
    expect(await screen.findByText('3 orders without an invoice, 1 ready.')).toBeInTheDocument()
    expect(bodies['/api/v1/invoices/from-orders/preview']).toEqual({ from: '2026-11-01', to: '2026-11-30', sources: ['woocommerce'] })
    expect(screen.getByText(/no account/i)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Invoice 1 order' }))
    expect(await screen.findByText('1 order invoiced.')).toBeInTheDocument()
    expect(bodies['/api/v1/invoices/from-orders']).toEqual({ sales_order_ids: ['o-1'], include_filed_periods: false })
    expectWritesCoveredBy('invoices.fromOrders', writes)
  })

  it('includes orders in a filed period only when asked, and tells what was not done', async () => {
    outcomes = [{ sales_order_id: 'o-1', ok: true, invoice_id: 'inv-1' }, { sales_order_id: 'o-2', ok: false, error_code: 'INVOICE_ORDER_ALREADY_INVOICED' }]
    renderAt(<PastOrdersInvoicing token="t" />, '/invoices', '/invoices/from-orders?from=2026-11-01&to=2026-11-30')

    await userEvent.click(screen.getByRole('button', { name: 'Check' }))
    await userEvent.click(await screen.findByRole('checkbox', { name: /Also invoice 1 order dated in a filed VAT period/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Invoice 2 orders' }))

    expect(bodies['/api/v1/invoices/from-orders']).toEqual({ sales_order_ids: ['o-1', 'o-2'], include_filed_periods: true })
    expect(await screen.findByText('1 order was not invoiced:')).toBeInTheDocument()
    expect(screen.getByText('CO-2')).toBeInTheDocument()
  })

  it('cannot check without a range', () => {
    renderAt(<PastOrdersInvoicing token="t" />, '/invoices', '/invoices/from-orders')
    expect(screen.getByRole('button', { name: 'Check' })).toBeDisabled()
  })
})
