// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { OrderRefundsCard, netPaidMinor, openRefundMinor } from '../OrderRefundsCard'
import type { SalesOrder, SalesOrderRefund } from '../types'
import { CodedApiError } from '../../api/codedApiError'
import { clearRulesCache } from '../../auth/useCanWrite'
import { today } from '../../journal/lines'

const auth = vi.hoisted(() => ({ role: undefined as string | undefined, rules: [] as string[] }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: auth.role ? { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 } : null,
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

const order = { id: 'so-1', currency_code: 'EUR', total_minor_units: 3270, payment_status: 'paid' } as SalesOrder
const open: SalesOrderRefund = {
  id: 'r-1', sales_order_id: 'so-1', line_item_id: 'li-1', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
  currency_code: 'EUR', state: 'open', reason: 'out of stock', reference: '', created_at: '2026-12-20T09:00:00Z',
}
const paid: SalesOrderRefund = { ...open, id: 'r-2', item_name: 'Product C', quantity: 2, amount_minor_units: 1000, state: 'paid', paid_on: '2026-12-21', reference: 're_9' }

beforeEach(() => {
  auth.role = 'customer_owner'
  auth.rules = []
  clearRulesCache()
})

describe('openRefundMinor / netPaidMinor', () => {
  it('sums what is still owed back, and what the customer paid net of what was paid back', () => {
    expect(openRefundMinor([open, paid])).toBe(545)
    expect(netPaidMinor(order, [open, paid])).toBe(2270)
    expect(netPaidMinor({ ...order, payment_status: 'awaiting_payment' }, [paid])).toBeNull()
  })
})

describe('OrderRefundsCard', () => {
  it('shows nothing for an order without refunds', () => {
    const { container } = render(<OrderRefundsCard order={order} refunds={[]} onMarkPaid={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('lists each refund as a negative amount with its item, state and the refund still to pay', () => {
    render(<OrderRefundsCard order={order} refunds={[open, paid]} onMarkPaid={vi.fn()} />)

    const card = screen.getByRole('region', { name: 'Refunds' })
    expect(card.textContent).toContain('Product B')
    expect(card.textContent).toContain('2 × Product C')
    expect(card.textContent).toContain('-€5.45')
    expect(card.textContent).toContain('-€10.00')
    expect(card.textContent).toContain('To pay back')
    expect(card.textContent).toContain('Paid back')
    expect(card.textContent).toContain('re_9')
    expect(card.textContent).toMatch(/Refund to pay\s*€5\.45/)
    expect(card.textContent).toMatch(/Net paid\s*€22\.70/)
    expect(screen.getAllByRole('button', { name: /Mark the refund for/ })).toHaveLength(1)
  })

  it('marks an open refund paid with the day and the reference given', async () => {
    const onMarkPaid = vi.fn().mockResolvedValue(undefined)
    render(<OrderRefundsCard order={order} refunds={[open]} onMarkPaid={onMarkPaid} />)

    fireEvent.click(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' }))
    const dialog = screen.getByRole('dialog', { name: 'Refund paid back' })
    expect((within(dialog).getByLabelText('Paid back on') as HTMLInputElement).value).toBe(today())
    fireEvent.change(within(dialog).getByLabelText('Paid back on'), { target: { value: '2026-12-22' } })
    fireEvent.change(within(dialog).getByLabelText('Reference (optional)'), { target: { value: ' re_1 ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(onMarkPaid).toHaveBeenCalledWith('r-1', { paid_on: '2026-12-22', reference: 're_1' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('sends no reference when none was typed, and shows the server’s refusal', async () => {
    const onMarkPaid = vi.fn().mockRejectedValue(new CodedApiError('REFUND_PAID_ON_IN_FUTURE', 'English'))
    render(<OrderRefundsCard order={order} refunds={[open]} onMarkPaid={onMarkPaid} />)

    fireEvent.click(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' }))
    const dialog = screen.getByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Mark as paid' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent("can't be in the future")
    expect(onMarkPaid).toHaveBeenCalledWith('r-1', { paid_on: today() })
  })

  it('hides Mark as paid from a read-only user without the refund rule', async () => {
    auth.role = 'customer_user'
    render(<OrderRefundsCard order={order} refunds={[open]} onMarkPaid={vi.fn()} />)

    await waitFor(() => expect(screen.getByRole('region', { name: 'Refunds' })).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: /Mark the refund/ })).toBeNull()
    expect(screen.getByRole('region').textContent).toMatch(/Refund to pay/)
  })

  it('offers Mark as paid to a read-only user holding the refund rule', async () => {
    auth.role = 'customer_user'
    auth.rules = ['oms.line_item.refund']
    render(<OrderRefundsCard order={order} refunds={[open]} onMarkPaid={vi.fn()} />)

    expect(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' })).toBeInTheDocument()
  })
})

describe('OrderRefundsCard, linked to its invoice (#295)', () => {
  it('links the invoice a refund is recorded on and the payment that paid it back', () => {
    const recorded: SalesOrderRefund = { ...paid, invoice_id: 'inv-1', invoice_payment_id: 'pay-2' }
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[open, recorded]} onMarkPaid={vi.fn()} /></MemoryRouter>)

    const row = screen.getByText('2 × Product C').closest('li')!
    expect(within(row).getByRole('link', { name: 'Invoice' })).toHaveAttribute('href', '/invoices/inv-1')
    expect(within(row).getByRole('link', { name: 'Payment' })).toHaveAttribute('href', '/invoices/inv-1#payment-pay-2')
    const openRow = screen.getByText('Product B').closest('li')!
    expect(within(openRow).queryByRole('link')).toBeNull()
  })

  it('says a refund paid back is not on its invoice yet when its payment was removed', () => {
    const unlinked: SalesOrderRefund = { ...paid, invoice_id: 'inv-1', invoice_payment_id: null }
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[unlinked]} onMarkPaid={vi.fn()} /></MemoryRouter>)

    const row = screen.getByText('2 × Product C').closest('li')!
    expect(within(row).getByRole('link', { name: 'Invoice' })).toBeInTheDocument()
    expect(within(row).getByText('No payment on the invoice')).toBeInTheDocument()
  })
})
