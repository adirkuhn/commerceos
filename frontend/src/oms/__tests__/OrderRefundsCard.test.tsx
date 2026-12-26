// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { OrderRefundsCard, creditNoteOffered, netPaidMinor, openRefundMinor } from '../OrderRefundsCard'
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

// A refund recorded after the invoice was issued (#295, PR 3).
describe('OrderRefundsCard, credited after the invoice was issued (#295)', () => {
  const credited: SalesOrderRefund = { ...open, invoice_id: 'inv-1', credit_note_id: 'cn-1', after_invoice_issued: true, credit_note_due: false }
  const due: SalesOrderRefund = { ...open, id: 'r-3', item_name: 'Product D', invoice_id: 'inv-1', credit_note_id: null, after_invoice_issued: true, credit_note_due: true }

  it('links the credit note that credits a refund', () => {
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[credited]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={vi.fn()} /></MemoryRouter>)

    const row = screen.getByText('Product B').closest('li')!
    expect(within(row).getByRole('link', { name: 'Credit note' })).toHaveAttribute('href', '/invoices/cn-1')
    expect(within(row).queryByRole('button', { name: /Make a credit note/ })).toBeNull()
  })

  it('offers Make credit note for a refund no credit note credits, and makes it', async () => {
    const onMake = vi.fn().mockResolvedValue(undefined)
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[credited, due]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={onMake} /></MemoryRouter>)

    const row = screen.getByText('Product D').closest('li')!
    expect(within(row).getByText('No credit note')).toBeInTheDocument()
    fireEvent.click(await within(row).findByRole('button', { name: 'Make a credit note for the refund of Product D' }))
    await waitFor(() => expect(onMake).toHaveBeenCalledWith('r-3'))
    expect(screen.getAllByRole('button', { name: /Make a credit note/ })).toHaveLength(1)
  })

  it('offers it for a refund read in from before when the invoice is issued, not while it is a draft', async () => {
    const { rerender } = render(<MemoryRouter><OrderRefundsCard order={order} refunds={[open]} onMarkPaid={vi.fn()} onMakeCreditNote={vi.fn()} /></MemoryRouter>)
    await waitFor(() => expect(screen.getByRole('button', { name: /Mark the refund/ })).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: /Make a credit note/ })).toBeNull()

    rerender(<MemoryRouter><OrderRefundsCard order={order} refunds={[open]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={vi.fn()} /></MemoryRouter>)
    expect(await screen.findByRole('button', { name: 'Make a credit note for the refund of Product B' })).toBeInTheDocument()
  })

  it('shows the server’s refusal', async () => {
    const onMake = vi.fn().mockRejectedValue(new CodedApiError('SALES_ORDER_REFUND_CREDITED', 'English'))
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[due]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={onMake} /></MemoryRouter>)

    fireEvent.click(await screen.findByRole('button', { name: /Make a credit note/ }))
    expect(await screen.findByRole('alert')).toHaveTextContent('A credit note credits this refund already.')
  })

  it('hides Make credit note from a read-only user without the refund rule, and offers it with it', async () => {
    auth.role = 'customer_user'
    const { unmount } = render(<MemoryRouter><OrderRefundsCard order={order} refunds={[due]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={vi.fn()} /></MemoryRouter>)
    await waitFor(() => expect(screen.getByRole('region', { name: 'Refunds' })).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: /Make a credit note/ })).toBeNull()
    unmount()

    auth.rules = ['oms.line_item.refund']
    clearRulesCache()
    render(<MemoryRouter><OrderRefundsCard order={order} refunds={[due]} onMarkPaid={vi.fn()} invoiceIssued onMakeCreditNote={vi.fn()} /></MemoryRouter>)
    expect(await screen.findByRole('button', { name: /Make a credit note/ })).toBeInTheDocument()
  })
})

describe('creditNoteOffered', () => {
  it('is for a refund no credit note credits that is not in the invoice', () => {
    expect(creditNoteOffered({ ...open, credit_note_due: true, invoice_id: 'inv-1' }, false)).toBe(true)
    expect(creditNoteOffered({ ...open, credit_note_id: 'cn-1', credit_note_due: true }, true)).toBe(false)
    expect(creditNoteOffered({ ...open, invoice_id: 'inv-1' }, true)).toBe(false)
    expect(creditNoteOffered(open, true)).toBe(true)
    expect(creditNoteOffered(open, false)).toBe(false)
  })
})

describe('OrderRefundsCard dispatch states (#295 part 2)', () => {
  it('shows how each refund is paid back, with the route and its last answer', () => {
    const failed: SalesOrderRefund = { ...open, dispatch_state: 'failed', route: 'stripe', attempts: 1,
      last_error: "the gateway can't refund this payment" }
    const auto: SalesOrderRefund = { ...paid, dispatch_state: 'paid_automatically', route: 'stripe', last_error: 'old timeout' }
    const dismissed: SalesOrderRefund = { ...open, id: 'r-3', state: 'dismissed', dispatch_state: 'not_needed' }

    render(<OrderRefundsCard order={order} refunds={[failed, auto, dismissed]} onMarkPaid={vi.fn()} />)

    const items = within(screen.getByRole('region', { name: 'Refunds' })).getAllByRole('listitem')
    expect(items[0].textContent).toContain('Failed')
    expect(items[0].textContent).toContain('via Stripe')
    expect(items[0].textContent).toContain("Last answer: the gateway can't refund this payment")
    expect(items[1].textContent).toContain('Paid back automatically')
    expect(items[1].textContent).not.toContain('old timeout')
    expect(items[2].textContent).toContain('Not needed')
    expect(within(items[2]).queryByRole('button', { name: /Mark the refund/ })).toBeNull()
  })

  it('says why a refund waits by hand', () => {
    const byHand: SalesOrderRefund = { ...open, dispatch_state: 'by_hand', route: 'woocommerce',
      last_error: 'recorded in the channel as refund c:901 without moving money: pay the customer yourself, then mark it paid' }

    render(<OrderRefundsCard order={order} refunds={[byHand]} onMarkPaid={vi.fn()} />)

    const card = screen.getByRole('region', { name: 'Refunds' })
    expect(card.textContent).toContain('Pay back by hand')
    expect(card.textContent).toContain('Why by hand: recorded in the channel as refund c:901')
    expect(card.textContent).not.toContain('Last answer')
  })

  it('offers no "Mark as paid" while the refund is being sent', () => {
    const sending: SalesOrderRefund = { ...open, dispatch_state: 'pending', route: 'stripe', being_sent: true }

    render(<OrderRefundsCard order={order} refunds={[sending]} onMarkPaid={vi.fn()} />)

    const card = screen.getByRole('region', { name: 'Refunds' })
    expect(card.textContent).toContain('Sending')
    expect(card.textContent).toContain('Being sent now')
    expect(within(card).queryByRole('button', { name: /Mark the refund/ })).toBeNull()
  })

  it('a dismissed refund is not left to pay', () => {
    expect(openRefundMinor([{ ...open, state: 'dismissed', dispatch_state: 'not_needed' }])).toBe(0)
  })
})
