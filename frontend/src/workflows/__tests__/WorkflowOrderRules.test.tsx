// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../orderRulesApi', () => ({
  listOrderRules: vi.fn(), createOrderRule: vi.fn(), updateOrderRule: vi.fn(), deleteOrderRule: vi.fn(), getOrderRuleOptions: vi.fn(),
}))
import * as api from '../orderRulesApi'
import type { OrderRule } from '../orderRulesApi'
import { WorkflowOrderRules } from '../WorkflowOrderRules'

const options = {
  sources: ['pos', 'manual', 'woocommerce', 'bol', 'whatsapp', 'internal'] as api.OrderRuleSource[],
  statuses: ['processing', 'on-hold', 'shipped', 'completed'] as api.OrderRuleStatus[],
  payment_methods: [{ code: 'ideal', title: 'iDEAL' }, { code: 'cod', title: '' }],
}

const rule = (over: Partial<OrderRule> = {}): OrderRule => ({
  id: 'r-1', workflow_id: 'wf-1', name: 'POS sales', enabled: true, sources: ['pos'], payment_methods: [],
  trigger_status: 'completed', action: 'issue', send_email: false, settle: false, active_from: '2026-12-03', created_at: '', updated_at: '', ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getOrderRuleOptions).mockResolvedValue(options)
  vi.mocked(api.listOrderRules).mockResolvedValue([])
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
      trigger_status: 'shipped', action: 'issue', send_email: true, settle: false,
    }))
    expect(await screen.findByText(/Invoices orders made from/)).toBeInTheDocument()
  })

  it('a draft is never emailed', async () => {
    vi.mocked(api.listOrderRules).mockResolvedValue([rule({ send_email: true })])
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
})
