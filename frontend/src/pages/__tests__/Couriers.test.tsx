// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { acceptConfirm } from '../../test/confirm'
import Couriers from '../Couriers'
import type { Courier, CourierStatement, Payout, StatementLine } from '../../deliveries/courierTypes'

let role = 'customer_owner'
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'tok', user: { role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../deliveries/courierApi')
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn() }))
vi.mock('../../oms/api', () => ({ listUsedShippingMethods: vi.fn() }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn() }))

import * as api from '../../deliveries/courierApi'
import * as settingsApi from '../../settings/api'
import * as omsApi from '../../oms/api'
import * as bookkeepingApi from '../../bookkeeping/api'
import type { VatCode } from '../../bookkeeping/types'
import type { TenantSettings } from '../../settings/types'

const jan: Courier = {
  id: 'c-1', name: 'Jan', kind: 'person', email: '', phone: '', currency_code: 'EUR', vat_rate_basis_points: 2100,
  default_rate: { fixed_minor: 500, per_km_minor: 0 }, method_rates: [{ shipping_method: 'own_van', fixed_minor: 300, per_km_minor: 40 }],
  active: true, created_at: '', updated_at: '',
}

function line(overrides: Partial<StatementLine>): StatementLine {
  return {
    sales_order_id: 'so-1', order_number: '1001', delivery_date: '2026-12-12', shipping_method: 'flat_rate', shipping_method_title: 'Flat rate',
    recipient_name: 'Jane', recipient_city: 'Utrecht', distance_km: null, rate: { fixed_minor: 500, per_km_minor: 0 },
    amount_minor: 500, needs_km: false, payout_id: null, ...overrides,
  }
}

function statement(lines: StatementLine[]): CourierStatement {
  return { courier: jan, from: '2026-12-01', to: '2026-12-31', lines, unpaid: { subtotal_minor: 500, vat_minor: 105, total_minor: 605 }, needs_km: lines.filter(l => l.needs_km).length }
}

const payout: Payout = {
  id: 'p-1', courier_id: 'c-1', courier_name: 'Jan', currency_code: 'EUR', period_from: '2026-11-01', period_to: '2026-11-30',
  vat_rate_basis_points: 2100, totals: { subtotal_minor: 1000, vat_minor: 210, total_minor: 1210 }, invoice_reference: 'INV-11', note: '',
  status: 'paid', paid_at: '2026-12-01T10:00:00Z', lines: [],
}

beforeEach(() => {
  vi.resetAllMocks()
  role = 'customer_owner'
  vi.mocked(settingsApi.getTenantSettings).mockResolvedValue({ default_currency: 'EUR' } as TenantSettings)
  vi.mocked(omsApi.listUsedShippingMethods).mockResolvedValue([
    { method: 'cb_frozen_delivery', title: 'Entrega de congelados', orders: 12, last_used_at: '2026-12-05T10:00:00Z' },
    { method: 'flat_rate', title: 'PostNL', orders: 40, last_used_at: '2026-12-06T10:00:00Z' },
  ])
  vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([
    { kind: 'purchase', active: true, rate_basis_points: 2100 }, { kind: 'purchase', active: true, rate_basis_points: 900 },
    { kind: 'sales', active: true, rate_basis_points: 600 },
  ] as VatCode[])
  vi.mocked(api.listCouriers).mockResolvedValue([jan])
  vi.mocked(api.getCourier).mockResolvedValue(jan)
  vi.mocked(api.listCourierPayouts).mockResolvedValue([payout])
  vi.mocked(api.getCourierStatement).mockResolvedValue(statement([
    line({}),
    line({ sales_order_id: 'so-2', order_number: '1002', shipping_method: 'own_van', rate: { fixed_minor: 300, per_km_minor: 40 }, amount_minor: 300, needs_km: true }),
    line({ sales_order_id: 'so-3', order_number: '1003', payout_id: 'p-0' }),
  ]))
})

describe('Couriers page', () => {
  it('lists couriers with their default rate', async () => {
    renderAt(<Couriers />, '/couriers')

    const link = await screen.findByRole('link', { name: 'Open Jan' })
    expect(link).toHaveAttribute('href', '/couriers/c-1')
    expect(screen.getByRole('link', { name: /New courier/ })).toBeInTheDocument()
  })

  it('shows each courier with contact, rate, method rates and status', async () => {
    vi.mocked(api.listCouriers).mockResolvedValue([
      { ...jan, email: 'jan@example.com', phone: '0612345678' },
      { ...jan, id: 'c-2', name: 'Snel', kind: 'company', method_rates: [], active: false },
    ])
    renderAt(<Couriers />, '/couriers')

    const jansRow = await screen.findByRole('link', { name: 'Open Jan' })
    expect(jansRow).toHaveTextContent('jan@example.com')
    expect(jansRow).toHaveTextContent('0612345678')
    expect(jansRow).toHaveTextContent('€5.00')
    expect(jansRow).toHaveTextContent('1 method rate')
    expect(jansRow).toHaveTextContent('Active')
    const snel = screen.getByRole('link', { name: 'Open Snel' })
    expect(snel).toHaveTextContent('Company')
    expect(snel).toHaveTextContent('Archived')
    expect(screen.getByText('2 couriers')).toBeInTheDocument()
  })

  it("sums up the courier's period and steps a month back and forward", async () => {
    const { router } = renderAt(<Couriers />, '/couriers', '/couriers/c-1?from=2026-12-01&to=2026-12-31')

    await screen.findAllByTestId('statement-line')
    expect(screen.getByRole('link', { name: 'Couriers' })).toHaveAttribute('href', '/couriers')
    expect(within(screen.getByLabelText('Deliveries')).getByText('3')).toBeInTheDocument()
    expect(within(screen.getByLabelText('Km missing')).getByText('1')).toBeInTheDocument()
    expect(within(screen.getByLabelText('Still to pay')).getByText('€6.05')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Previous month' }))
    expect(router.state.location.search).toBe('?from=2026-11-01&to=2026-11-30')
    await userEvent.click(screen.getByRole('button', { name: 'Next month' }))
    expect(router.state.location.search).toBe('?from=2026-12-01&to=2026-12-31')
  })

  it('adds a courier, picking a shipping method by name for its own rate', async () => {
    vi.mocked(api.createCourier).mockResolvedValue({ ...jan, id: 'c-9' })
    const { router } = renderAt(<Couriers />, '/couriers', '/couriers/new')

    await waitFor(() => expect(screen.getByLabelText('Currency')).toHaveValue('EUR'))
    await userEvent.click(screen.getByRole('radio', { name: 'Company' }))
    await userEvent.type(screen.getByLabelText('Company name'), 'Snel Koeriers')
    // VAT quick choices come from the shop's purchase VAT codes.
    expect(screen.queryByRole('button', { name: '6%' })).not.toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: '21%' }))
    await userEvent.clear(screen.getByLabelText('Per delivery'))
    await userEvent.type(screen.getByLabelText('Per delivery'), '3')
    await userEvent.clear(screen.getByLabelText('Per km'))
    await userEvent.type(screen.getByLabelText('Per km'), '0,40')
    expect(screen.getByTestId('rate-example')).toHaveTextContent('A 10 km delivery pays €7.00 + €1.47 VAT.')

    await userEvent.click(screen.getByRole('combobox', { name: 'Add a shipping method' }))
    await userEvent.click(screen.getByRole('option', { name: 'Entrega de congelados · cb_frozen_delivery' }))
    const row = screen.getByTestId('method-rate')
    expect(row).toHaveTextContent('Entrega de congelados')
    const perKm = within(row).getByLabelText('Per km for Entrega de congelados')
    await userEvent.clear(perKm)
    await userEvent.type(perKm, '0,45')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createCourier).toHaveBeenCalledWith('tok', expect.objectContaining({
      name: 'Snel Koeriers', kind: 'company', currency_code: 'EUR', vat_rate_basis_points: 2100,
      default_rate: { fixed_minor: 300, per_km_minor: 40 },
      method_rates: [{ shipping_method: 'cb_frozen_delivery', fixed_minor: 300, per_km_minor: 45 }],
    })))
    await waitFor(() => expect(router.state.location.pathname).toBe('/couriers/c-9'))
  })

  it('takes a method no order used yet by its id', async () => {
    renderAt(<Couriers />, '/couriers', '/couriers/new')

    await userEvent.click(await screen.findByRole('combobox', { name: 'Add a shipping method' }))
    await userEvent.click(screen.getByRole('option', { name: 'Type a method id' }))
    await userEvent.type(screen.getByLabelText('Type a method id'), 'new_bike{Enter}')

    expect(screen.getByTestId('method-rate')).toHaveTextContent('new_bike')
  })

  it("shows the courier's deliveries, takes km, and marks the chosen ones paid", async () => {
    vi.mocked(api.setDeliveryDistance).mockResolvedValue({} as never)
    vi.mocked(api.payCourier).mockResolvedValue(payout)
    renderAt(<Couriers />, '/couriers', '/couriers/c-1?from=2026-12-01&to=2026-12-31')

    const rows = await screen.findAllByTestId('statement-line')
    expect(api.getCourierStatement).toHaveBeenCalledWith('tok', 'c-1', '2026-12-01', '2026-12-31')
    expect(within(rows[1]).getByText('Km missing')).toBeInTheDocument()
    expect(within(rows[2]).getByText('Paid')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Select order 1002' })).toBeDisabled()
    expect(screen.getByRole('checkbox', { name: 'Select order 1003' })).toBeDisabled()
    expect(screen.getByText('1 delivery is paid per km and has no km yet.')).toBeInTheDocument()

    const km = screen.getByLabelText('Km for order 1002')
    await userEvent.type(km, '12,5')
    km.blur()
    await waitFor(() => expect(api.setDeliveryDistance).toHaveBeenCalledWith('tok', 'so-2', 12.5))

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select every delivery that can be paid' }))
    expect(within(screen.getByLabelText('Selected')).getByText('€6.05')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Mark 1 paid' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Their invoice number'), 'INV-12')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark paid' }))

    await waitFor(() => expect(api.payCourier).toHaveBeenCalledWith('tok', {
      courier_id: 'c-1', from: '2026-12-01', to: '2026-12-31', sales_order_ids: ['so-1'], invoice_reference: 'INV-12', note: '',
    }))
    expect(await screen.findByRole('status')).toHaveTextContent('Marked paid.')
  })

  it('shows why paying failed', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(api.payCourier).mockRejectedValue(CodedApiError.fromEnvelope({ code: 'DELIVERY_PAYOUT_ALREADY_PAID', message: 'paid' }, 409))
    renderAt(<Couriers />, '/couriers', '/couriers/c-1?from=2026-12-01&to=2026-12-31')

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select order 1001' }))
    await userEvent.click(screen.getByRole('button', { name: 'Mark 1 paid' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Mark paid' }))

    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('A chosen delivery was already paid.')
  })

  it('voids a payout after asking', async () => {
    vi.mocked(api.voidPayout).mockResolvedValue({ ...payout, status: 'voided' })
    renderAt(<Couriers />, '/couriers', '/couriers/c-1')

    await userEvent.click(within(await screen.findByTestId('payout')).getByRole('button', { name: 'Void' }))
    await acceptConfirm()

    await waitFor(() => expect(api.voidPayout).toHaveBeenCalledWith('tok', 'p-1'))
  })

  it('is read only for a user who may not pay', async () => {
    role = 'customer_user'
    renderAt(<Couriers />, '/couriers', '/couriers/c-1')

    await screen.findAllByTestId('statement-line')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select order 1001' }))
    expect(screen.queryByRole('button', { name: /Mark 1 paid/ })).not.toBeInTheDocument()
    expect(within(screen.getByTestId('payout')).queryByRole('button', { name: 'Void' })).not.toBeInTheDocument()
  })
})
