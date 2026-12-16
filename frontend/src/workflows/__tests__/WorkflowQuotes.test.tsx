// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useParams } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Workflow } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setWorkflowSender: vi.fn() }))
vi.mock('../api', () => ({
  listWorkflows: vi.fn(), createWorkflow: vi.fn(), updateWorkflow: vi.fn(), deleteWorkflow: vi.fn(), setDefaultWorkflow: vi.fn(), sampleWorkflowText: vi.fn(), nextWorkflowNumber: vi.fn(),
}))
vi.mock('../../paymentmethods/api', () => ({ listPaymentMethods: vi.fn(async () => ({ methods: [], accounts: [] })) }))
vi.mock('../orderRulesApi', () => ({
  listOrderRules: vi.fn(() => Promise.resolve([])), createOrderRule: vi.fn(), updateOrderRule: vi.fn(), deleteOrderRule: vi.fn(),
  getOrderRuleOptions: vi.fn(() => Promise.resolve({ sources: [], statuses: [], payment_methods: [] })),
  getOrderRuleSettings: vi.fn(() => Promise.resolve({ walk_in_name: '' })), updateOrderRuleSettings: vi.fn(),
}))
vi.mock('../../bank/api', () => ({ listAccounts: vi.fn(() => Promise.resolve([])) }))
vi.mock('../../inventory/api', () => ({ listWarehouses: vi.fn() }))
import * as api from '../api'
import * as inventory from '../../inventory/api'
import { WorkflowsSection } from '../WorkflowsSection'

const texts = { en: 'x', nl: 'x', 'pt-BR': 'x' }
const workflow = (id: string, over: Partial<Workflow> = {}): Workflow => ({
  id, name: id, payment_term_days: 14, number_format: '{year}-{number:4}', payment_texts: {}, standard_payment_texts: texts,
  reminders: { on: false, first_after_days: 7, repeat_days: 14, max: 3 }, reminder_subjects: {}, reminder_texts: {},
  standard_reminder_subjects: texts, standard_reminder_texts: texts,
  quotes: { signing: false, link_days: 30, shop_signs_first: false, auto_order: false, order_warehouse_id: null },
  standard_quote_email_subjects: { en: 'Quote {quote_number} from {company}', nl: 'Offerte {quote_number} van {company}', 'pt-BR': 'Orçamento {quote_number}' },
  standard_quote_email_texts: { en: 'See the quote.', nl: 'Bekijk de offerte.', 'pt-BR': 'Veja.' },
  is_default: true, created_at: '', updated_at: '', ...over,
})

function Section() {
  const { id } = useParams()
  return <WorkflowsSection workflowId={id} />
}

function open() {
  render(
    <MemoryRouter initialEntries={['/settings/workflows/wf-1']}>
      <Routes><Route path="/settings/workflows/:id" element={<Section />} /></Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listWorkflows).mockResolvedValue([workflow('wf-1')])
  vi.mocked(api.updateWorkflow).mockResolvedValue(workflow('wf-1'))
  vi.mocked(api.sampleWorkflowText).mockResolvedValue('')
  vi.mocked(api.nextWorkflowNumber).mockResolvedValue('2026-0001')
  vi.mocked(inventory.listWarehouses).mockResolvedValue([
    { id: 'wh-1', name: 'Main', active: true } as never, { id: 'wh-2', name: 'Old', active: false } as never,
  ])
})

describe('workflow quotes section', () => {
  it('is off by default and keeps the standard settings', async () => {
    open()
    const quotes = within(await screen.findByRole('region', { name: 'Quotes' }))
    expect(quotes.getByRole('checkbox', { name: 'Customers can accept or decline quotes online' })).not.toBeChecked()
    expect(quotes.queryByLabelText('Link valid (days)')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-1', expect.objectContaining({
      quotes: { signing: false, link_days: 30, shop_signs_first: false, auto_order: false, order_warehouse_id: null },
      quote_email_subjects: {}, quote_email_texts: {},
    })))
  })

  it('answers online with a link valid 14 days, the shop signing first and orders from a warehouse', async () => {
    open()
    const quotes = within(await screen.findByRole('region', { name: 'Quotes' }))
    await userEvent.click(quotes.getByRole('checkbox', { name: 'Customers can accept or decline quotes online' }))
    const days = quotes.getByLabelText('Link valid (days)')
    await userEvent.clear(days)
    await userEvent.type(days, '14')
    await userEvent.click(quotes.getByRole('checkbox', { name: 'The shop can sign a quote before sending it' }))
    await userEvent.click(quotes.getByRole('checkbox', { name: 'Make a sales order as soon as a quote is accepted' }))
    expect(quotes.getByRole('alert')).toHaveTextContent('Pick the warehouse')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(api.updateWorkflow).not.toHaveBeenCalled()

    const wh = quotes.getByLabelText('Stock from warehouse')
    await waitFor(() => expect(within(wh).getAllByRole('option')).toHaveLength(2), { timeout: 2000 })
    await userEvent.selectOptions(wh, 'wh-1')
    await userEvent.clear(quotes.getByLabelText('Subject'))
    await userEvent.type(quotes.getByLabelText('Subject'), 'Your quote ')
    await userEvent.selectOptions(quotes.getByLabelText('Insert in the quote email'), 'link')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-1', expect.objectContaining({
      quotes: { signing: true, link_days: 14, shop_signs_first: true, auto_order: true, order_warehouse_id: 'wh-1' },
      quote_email_subjects: { en: 'Your quote {link}' },
    })))
  })
})
