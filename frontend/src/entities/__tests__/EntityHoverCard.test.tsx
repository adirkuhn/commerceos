// @vitest-environment jsdom
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'

const on = vi.hoisted(() => ({ contacts: true }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (id: string) => id !== 'contacts' || on.contacts }) }))
vi.mock('../../customers/api', () => ({ getCustomer: vi.fn() }))
vi.mock('../../invoices/api', () => ({ getInvoice: vi.fn() }))
vi.mock('../../deliveries/courierApi', () => ({ getCourier: vi.fn(), getPayout: vi.fn() }))

import * as customers from '../../customers/api'
import * as invoices from '../../invoices/api'
import * as couriers from '../../deliveries/courierApi'
import { EntityHoverCard } from '../EntityHoverCard'
import { EntityLink } from '../EntityLink'
import { forgetSummaries } from '../summaries'
import type { Customer } from '../../customers/types'
import type { Invoice } from '../../invoices/types'
import type { Courier, Payout } from '../../deliveries/courierTypes'

const customer = { id: 'c-1', display_name: 'Example Shop B.V.', email: 'info@example.com', first_name: '', last_name: '',
  client_number: '7', billing: { city: 'Utrecht', phone: '+31 30 000 0000' } } as unknown as Customer

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
  on.contacts = true
  vi.mocked(customers.getCustomer).mockResolvedValue(customer)
})

describe('EntityHoverCard', () => {
  it('opens on keyboard focus with the record’s details and a link to it', async () => {
    renderAt(<EntityLink type="customer" id="c-1">Example Shop</EntityLink>, '/')

    act(() => screen.getByRole('link', { name: 'Example Shop' }).focus())

    const card = await screen.findByRole('dialog', { name: 'Example Shop B.V.' }, { timeout: 2000 })
    expect(card).toHaveTextContent('Customer')
    expect(card).toHaveTextContent('info@example.com')
    expect(card).toHaveTextContent('Utrecht')
    expect(screen.getByRole('link', { name: 'Open customer' })).toHaveAttribute('href', '/customers/c-1')
    expect(customers.getCustomer).toHaveBeenCalledWith('', 'c-1')
  })

  it('opens after the pointer rests on the name, not at once', async () => {
    renderAt(<EntityHoverCard type="customer" id="c-1"><span>Example Shop</span></EntityHoverCard>, '/')

    fireEvent.pointerOver(screen.getByText('Example Shop'), { pointerType: 'mouse' })

    expect(screen.queryByRole('dialog')).toBeNull()
    expect(await screen.findByRole('dialog', {}, { timeout: 2000 })).toBeInTheDocument()
  })

  it('closes with Escape', async () => {
    renderAt(<EntityLink type="customer" id="c-1">Example Shop</EntityLink>, '/')
    act(() => screen.getByRole('link').focus())
    await screen.findByRole('dialog', {}, { timeout: 2000 })

    fireEvent.keyDown(document, { key: 'Escape' })

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('loads a record once, however often its card opens', async () => {
    renderAt(<>
      <EntityLink type="customer" id="c-1">First</EntityLink>
      <EntityLink type="customer" id="c-1">Second</EntityLink>
    </>, '/')

    act(() => screen.getByRole('link', { name: 'First' }).focus())
    await screen.findByRole('dialog', { name: 'Example Shop B.V.' }, { timeout: 2000 })
    act(() => screen.getByRole('link', { name: 'Second' }).focus())
    await waitFor(() => expect(screen.getByRole('dialog', { name: 'Example Shop B.V.' })).toBeInTheDocument())

    expect(customers.getCustomer).toHaveBeenCalledTimes(1)
  })

  it('says so when the details cannot be loaded', async () => {
    vi.mocked(invoices.getInvoice).mockRejectedValue(new Error('down'))
    renderAt(<EntityLink type="invoice" id="i-1">2026-0001</EntityLink>, '/')

    act(() => screen.getByRole('link').focus())

    expect(await screen.findByText('Could not load the details.', {}, { timeout: 2000 })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open invoice' })).toHaveAttribute('href', '/invoices/i-1')
  })

  it('shows an invoice’s state, customer and total', async () => {
    vi.mocked(invoices.getInvoice).mockResolvedValue({ id: 'i-1', number: '2026-0001', status: 'issued', currency: 'EUR',
      settlement: { state: 'overdue' }, bill_to: { name: 'Beispiel GmbH' }, issue_date: '2026-11-01', due_date: '2026-11-15',
      totals: { gross_minor: 3025 } } as unknown as Invoice)
    renderAt(<EntityLink type="invoice" id="i-1">2026-0001</EntityLink>, '/')

    act(() => screen.getByRole('link').focus())

    const card = await screen.findByRole('dialog', { name: '2026-0001' }, { timeout: 2000 })
    expect(card).toHaveTextContent('Overdue')
    expect(card).toHaveTextContent('Beispiel GmbH')
    expect(card).toHaveTextContent('30.25')
  })

  it('shows a courier: kind, contact, rate and whether it is active', async () => {
    vi.mocked(couriers.getCourier).mockResolvedValue({ id: 'k-1', name: 'Jan de Koerier', kind: 'person', email: 'jan@example.com', phone: '06 000',
      currency_code: 'EUR', vat_rate_basis_points: 2100, default_rate: { fixed_minor: 300, per_km_minor: 40 }, method_rates: [], active: true,
      created_at: '', updated_at: '' } as Courier)
    renderAt(<EntityLink type="courier" id="k-1">Jan</EntityLink>, '/')

    act(() => screen.getByRole('link').focus())

    const card = await screen.findByRole('dialog', { name: 'Jan de Koerier' }, { timeout: 2000 })
    expect(card).toHaveTextContent('Courier')
    expect(card).toHaveTextContent('Active')
    expect(card).toHaveTextContent('Person')
    expect(card).toHaveTextContent('jan@example.com')
    expect(card).toHaveTextContent('06 000')
    expect(card).toHaveTextContent(/3[.,]00 \+ .*0[.,]40\/km/)
    expect(screen.getByRole('link', { name: 'Open courier' })).toHaveAttribute('href', '/couriers/k-1')
  })

  it('shows a courier payment: courier, status, period, shipments, total and invoice', async () => {
    vi.mocked(couriers.getPayout).mockResolvedValue({ id: 'p-1', courier_id: 'k-1', courier_name: 'Jan de Koerier', currency_code: 'EUR',
      period_from: '2026-12-01', period_to: '2026-12-31', status: 'open', totals: { subtotal_minor: 1000, vat_minor: 210, total_minor: 1210 },
      invoice_reference: 'JK-12', paid_on: null, deliveries: 2, created_at: '2026-12-14T10:00:00Z', lines: [], files: [] } as unknown as Payout)
    renderAt(<EntityLink type="payout" id="p-1">14/12</EntityLink>, '/')

    act(() => screen.getByRole('link').focus())

    const card = await screen.findByRole('dialog', { name: 'Courier payment' }, { timeout: 2000 })
    expect(card).toHaveTextContent('To pay')
    expect(card).toHaveTextContent('Jan de Koerier')
    expect(card).toHaveTextContent('Shipments2')
    expect(card).toHaveTextContent(/12[.,]10/)
    expect(card).toHaveTextContent('JK-12')
    expect(card).toHaveTextContent(/01\/12\/2026|12\/01\/2026|2026-12-01/)
    expect(screen.getByRole('link', { name: 'Open courier payment' })).toHaveAttribute('href', '/couriers/payouts/p-1')
  })

  it('is left out while the record’s module is off', async () => {
    on.contacts = false
    renderAt(<EntityLink type="customer" id="c-1">Example Shop</EntityLink>, '/')

    act(() => screen.getByRole('link').focus())
    await new Promise(r => setTimeout(r, 400))

    expect(screen.queryByRole('dialog')).toBeNull()
    expect(customers.getCustomer).not.toHaveBeenCalled()
  })
})
