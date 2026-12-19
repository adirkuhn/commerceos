// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../orderRulesApi', () => ({
  listOrderRules: vi.fn(), createOrderRule: vi.fn(), updateOrderRule: vi.fn(), deleteOrderRule: vi.fn(), getOrderRuleOptions: vi.fn(),
}))
vi.mock('../../paymentmethods/api', () => ({ listPaymentMethods: vi.fn() }))
import * as api from '../orderRulesApi'
import { listPaymentMethods } from '../../paymentmethods/api'
import type { PaymentMethods } from '../../paymentmethods/types'
import { MemoryRouter } from 'react-router-dom'
import type { OrderRule } from '../orderRulesApi'
import { WorkflowOrderRules as Rules } from '../WorkflowOrderRules'

const WorkflowOrderRules = (p: { token: string; workflowId: string }) => <MemoryRouter><Rules {...p} /></MemoryRouter>

const options = {
  sources: ['pos', 'manual', 'woocommerce', 'bol', 'whatsapp', 'internal'] as api.OrderRuleSource[],
  statuses: ['processing', 'on-hold', 'shipped', 'completed'] as api.OrderRuleStatus[],
  payment_methods: [{ code: 'ideal', title: 'iDEAL' }, { code: 'cod', title: '' }],
}

const rule = (over: Partial<OrderRule> = {}): OrderRule => ({
  id: 'r-1', workflow_id: 'wf-1', name: 'POS sales', enabled: true, sources: ['pos'], payment_methods: [],
  payment_kinds: [], payment_accounts: [], paid_at_checkout: false, trigger_status: 'completed', action: 'issue', send_email: false, settle: false, hold_zero_vat: true, active_from: '2026-12-03', created_at: '', updated_at: '', ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getOrderRuleOptions).mockResolvedValue(options)
  vi.mocked(api.listOrderRules).mockResolvedValue([])
  vi.mocked(listPaymentMethods).mockRejectedValue(new Error('offline'))
})

describe('workflow order -> invoice rules', () => {
  it('adds a rule for shipped Woo orders paid by iDEAL that is issued and emailed', async () => {
    vi.mocked(api.createOrderRule).mockImplementation((_t, _w, input) => Promise.resolve(rule({ ...input, id: 'r-9' })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    expect(await screen.findByText('No rules yet.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add a rule' }))
    const box = within(screen.getByRole('group', { name: 'New rule' }))
    await userEvent.type(box.getByLabelText('Rule name'), 'Woo shipped')
    await userEvent.click(box.getByRole('checkbox', { name: 'On' }))
    await userEvent.click(box.getByRole('checkbox', { name: 'WOO' }))
    await userEvent.click(box.getByRole('checkbox', { name: 'iDEAL' }))
    expect(box.getByRole('checkbox', { name: 'cod' })).toBeInTheDocument()
    await userEvent.selectOptions(box.getByLabelText('When the order is'), 'shipped')
    expect(box.queryByRole('checkbox', { name: 'Email it to the customer' })).not.toBeInTheDocument()
    await userEvent.selectOptions(box.getByLabelText('Then'), 'issue')
    await userEvent.click(box.getByRole('checkbox', { name: 'Email it to the customer' }))
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    await waitFor(() => expect(api.createOrderRule).toHaveBeenCalledWith('tok', 'wf-1', {
      name: 'Woo shipped', enabled: true, sources: ['woocommerce'], payment_methods: ['ideal'],
      payment_kinds: [], payment_accounts: [], paid_at_checkout: false, trigger_status: 'shipped', action: 'issue', send_email: true, settle: true, hold_zero_vat: true,
    }))
    expect(await screen.findByText(/Invoices orders made from/)).toBeInTheDocument()
  })

  it('a draft is never emailed', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule({ send_email: true, settle: true })])
    vi.mocked(api.updateOrderRule).mockImplementation((_t, id, input) => Promise.resolve(rule({ ...input, id })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.selectOptions(box.getByLabelText('Then'), 'draft')
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    await waitFor(() => expect(api.updateOrderRule).toHaveBeenCalledWith('tok', 'r-1', expect.objectContaining({ action: 'draft', send_email: false, settle: false })))
  })

  it('an issued invoice can be paid when the order was', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.updateOrderRule).mockImplementation((_t, id, input) => Promise.resolve(rule({ ...input, id })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.click(box.getByRole('checkbox', { name: 'Record the payment when the order is paid' }))
    expect(box.getByText(/booked as paid on the issue date/)).toBeInTheDocument()
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    await waitFor(() => expect(api.updateOrderRule).toHaveBeenCalledWith('tok', 'r-1', expect.objectContaining({ action: 'issue', settle: true })))
    await userEvent.selectOptions(box.getByLabelText('Then'), 'draft')
    expect(box.queryByRole('checkbox', { name: 'Record the payment when the order is paid' })).not.toBeInTheDocument()
  })

  it('emailing the invoice records the payment too, so a paid order is never asked to pay again (#205)', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.updateOrderRule).mockImplementation((_t, id, input) => Promise.resolve(rule({ ...input, id })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    const settle = box.getByRole('checkbox', { name: 'Record the payment when the order is paid' })
    const email = box.getByRole('checkbox', { name: 'Email it to the customer' })
    expect(box.queryByText(/An emailed invoice records the payment/)).not.toBeInTheDocument()
    await userEvent.click(email)
    expect(settle).toBeChecked()
    expect(box.getByText(/An emailed invoice records the payment/)).toBeInTheDocument()
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))
    await waitFor(() => expect(api.updateOrderRule).toHaveBeenCalledWith('tok', 'r-1', expect.objectContaining({ send_email: true, settle: true })))

    // Locked while the invoice is emailed (#224), with the reason.
    expect(settle).toBeDisabled()
    expect(settle).toHaveAccessibleDescription(/An emailed invoice records the payment/)
    await userEvent.click(email)
    expect(email).not.toBeChecked()
    expect(settle).toBeEnabled()
    expect(settle).toBeChecked()
    expect(box.queryByText(/An emailed invoice records the payment/)).not.toBeInTheDocument()
    await userEvent.click(settle)
    expect(settle).not.toBeChecked()
  })

  it('a rule saved before #205 that emails without recording the payment is fixed by ticking it', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule({ send_email: true, settle: false })])
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    const settle = box.getByRole('checkbox', { name: 'Record the payment when the order is paid' })
    await userEvent.click(settle)
    expect(settle).toBeChecked()
    expect(box.getByRole('checkbox', { name: 'Email it to the customer' })).toBeChecked()
  })

  it('shows the API refusal of an email without recording the payment inline', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule({ send_email: true, settle: false })])
    vi.mocked(api.updateOrderRule).mockRejectedValue(Object.assign(new Error('a rule that emails the invoice must also record the checkout payment'),
      { code: 'ORDER_RULE_EMAIL_NEEDS_SETTLE' }))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.type(box.getByLabelText('Rule name'), '!')
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    expect(await box.findByRole('alert')).toHaveTextContent(/must also record the checkout payment/)
  })

  it('an issuing rule can stop keeping invoices with 0% VAT lines as drafts', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.updateOrderRule).mockImplementation((_t, id, input) => Promise.resolve(rule({ ...input, id })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    const hold = box.getByRole('checkbox', { name: 'Keep as draft when a line has 0% VAT' })
    expect(hold).toBeChecked()
    expect(box.getByText(/export, reverse charge or exempt/)).toBeInTheDocument()
    await userEvent.click(hold)
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    await waitFor(() => expect(api.updateOrderRule).toHaveBeenCalledWith('tok', 'r-1', expect.objectContaining({ action: 'issue', hold_zero_vat: false })))
    await userEvent.selectOptions(box.getByLabelText('Then'), 'draft')
    expect(box.queryByRole('checkbox', { name: 'Keep as draft when a line has 0% VAT' })).not.toBeInTheDocument()
  })

  it('shows why a rule was refused', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.updateOrderRule).mockRejectedValue(Object.assign(new Error('another rule already has this name'), { code: 'ORDER_RULE_NAME_TAKEN' }))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.type(box.getByLabelText('Rule name'), '!')
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    expect(await box.findByRole('alert')).toBeInTheDocument()
  })

  it('deletes a rule after asking', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.deleteOrderRule).mockResolvedValue(null)
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.click(box.getByRole('button', { name: 'Delete rule' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete rule' }))

    await waitFor(() => expect(api.deleteOrderRule).toHaveBeenCalledWith('tok', 'r-1'))
    expect(await screen.findByText('No rules yet.')).toBeInTheDocument()
  })

  it('picks orders by the shop\'s payment methods: paid at checkout, a kind, an account', async () => {
    const shop: PaymentMethods = {
      methods: [
        { channel: 'pos', code: 'card', name: 'Card terminal', kind: 'card_online', account_id: 'fa-psp', not_paid_at_checkout: false,
          title: '', order_count: 4, last_seen_at: null, saved: true, suggestion: null },
        { channel: 'woocommerce', code: 'stripe', name: '', kind: 'card_online', account_id: 'fa-psp', not_paid_at_checkout: false,
          title: 'Card', order_count: 2, last_seen_at: null, saved: true, suggestion: null },
        { channel: 'woocommerce', code: 'bacs', name: '', kind: 'bank_transfer', account_id: null, not_paid_at_checkout: true,
          title: '', order_count: 1, last_seen_at: null, saved: true, suggestion: null },
      ],
      without_method: [],
      accounts: [
        { id: 'fa-psp', name: 'Example Pay', kind: 'payment_provider', provider: 'other', active: true, ledger_code: '1105' },
        { id: 'fa-old', name: 'Closed till', kind: 'cash', provider: '', active: false, ledger_code: null },
      ],
    }
    vi.mocked(listPaymentMethods).mockResolvedValue(shop)
    vi.mocked(api.listOrderRules).mockResolvedValue([rule()])
    vi.mocked(api.updateOrderRule).mockImplementation((_t, id, input) => Promise.resolve(rule({ ...input, id })))
    render(<WorkflowOrderRules token="tok" workflowId="wf-1" />)

    const box = within(await screen.findByRole('group', { name: 'POS sales' }))
    await userEvent.click(await box.findByRole('checkbox', { name: 'Paid at checkout (2 methods)' }))
    await userEvent.click(within(box.getByRole('group', { name: 'Kind:' })).getByRole('checkbox', { name: 'Cash' }))
    const into = within(box.getByRole('group', { name: 'Paid into:' }))
    expect(into.queryByRole('checkbox', { name: 'Closed till' })).not.toBeInTheDocument()
    await userEvent.click(into.getByRole('checkbox', { name: 'Example Pay' }))
    expect(box.getByRole('link', { name: 'Payment methods' })).toHaveAttribute('href', '/settings/payment-methods')
    await userEvent.click(box.getByRole('button', { name: 'Save rule' }))

    await waitFor(() => expect(api.updateOrderRule).toHaveBeenCalledWith('tok', 'r-1', expect.objectContaining({
      payment_methods: [], payment_kinds: ['cash'], payment_accounts: ['fa-psp'], paid_at_checkout: true,
    })))
  })
})
