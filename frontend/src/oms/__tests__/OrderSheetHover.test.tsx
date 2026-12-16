// @vitest-environment jsdom
import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { SalesOrder } from '../types'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', address: {} })) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../customers/api', () => ({ getCustomer: vi.fn(async () => ({ id: 'c-1', display_name: 'Beispiel GmbH', email: 'info@example.com' })) }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(async () => []) }))

import { OrderSheet } from '../OrderSheet'

const billing = { first_name: 'Jan', last_name: 'Voorbeeld', company: 'Beispiel GmbH', address_1: 'Marktplatz 2', city: 'Berlin', postcode: '10115', country: 'DE' }

function order(over: Partial<SalesOrder> = {}): SalesOrder {
  return {
    id: 'so-1', tenant_id: 't', source: 'manual', external_order_id: '', number: 'CO-1017', order_key: '', status: 'processing',
    billing, shipping: { ...billing, address_1: 'Bahnhofstraße 9' }, currency_code: 'EUR',
    discount_total_minor_units: 0, shipping_total_minor_units: 0, tax_total_minor_units: 0, total_minor_units: 0, payment_status: 'paid',
    occurred_at: '2026-11-27T10:00:00Z', created_at: '2026-11-27T10:00:00Z',
    ...over,
  } as SalesOrder
}

function show(o: SalesOrder) {
  return render(<MemoryRouter><OrderSheet token="t" order={o} lines={[]} changesByLine={new Map()} /></MemoryRouter>)
}

describe('OrderSheet addresses', () => {
  it('show the customer card on the billing and shipping names', async () => {
    show(order({ customer_id: 'c-1' }))

    for (const region of ['Bill to', 'Ship to']) {
      fireEvent.pointerOver(within(screen.getByRole('region', { name: region })).getByText('Beispiel GmbH'), { pointerType: 'mouse' })
      expect(await screen.findByRole('dialog', { name: 'Beispiel GmbH' }, { timeout: 2000 })).toHaveTextContent('info@example.com')
      fireEvent.keyDown(document, { key: 'Escape' })
    }
  })

  it('show no card for an order without a customer', async () => {
    show(order({ customer_id: null }))

    fireEvent.pointerOver(within(screen.getByRole('region', { name: 'Bill to' })).getByText('Beispiel GmbH'), { pointerType: 'mouse' })
    await new Promise(r => setTimeout(r, 400))

    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
