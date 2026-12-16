// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useParams } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import type { Workflow } from '../types'

vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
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
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { WorkflowsSection } from '../WorkflowsSection'

const standardTexts = { en: 'Please pay {amount} by {due_date}.', nl: 'Graag {amount} betalen voor {due_date}.', 'pt-BR': 'Pague {amount}.' }
const standardSubjects = { en: 'Reminder {invoice_number}', nl: 'Herinnering {invoice_number}', 'pt-BR': 'Lembrete {invoice_number}' }
const standardReminderTexts = { en: 'Still {unpaid}.', nl: 'Nog {unpaid}.', 'pt-BR': 'Ainda {unpaid}.' }
const standardPaidTexts = { en: 'Already paid.', nl: 'Al betaald.', 'pt-BR': 'Já pago.' }
const standardPaidSubjects = { en: 'Invoice {invoice_number} (paid)', nl: 'Factuur {invoice_number} (betaald)', 'pt-BR': 'Fatura {invoice_number} (paga)' }
const standardPaidEmailTexts = { en: 'Paid, thanks.', nl: 'Betaald, dank je.', 'pt-BR': 'Paga, obrigado.' }
const workflow = (id: string, name: string, over: Partial<Workflow> = {}): Workflow => ({
  id, name, payment_term_days: 14, number_format: '{year}-{number:4}', payment_texts: {}, standard_payment_texts: standardTexts,
  reminders: { on: false, first_after_days: 7, repeat_days: 14, max: 3 }, reminder_subjects: {}, reminder_texts: {},
  standard_reminder_subjects: standardSubjects, standard_reminder_texts: standardReminderTexts,
  is_default: false, created_at: '', updated_at: '', ...over,
})

function Section() {
  const { id } = useParams()
  return <WorkflowsSection workflowId={id} />
}

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/settings/workflows" element={<Section />} />
        <Route path="/settings/workflows/:id" element={<Section />} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listWorkflows).mockResolvedValue([workflow('wf-1', 'Standard', { is_default: true }), workflow('wf-2', 'Trade', { payment_term_days: 30 })])
  vi.mocked(api.sampleWorkflowText).mockImplementation(async (_token, text) => `filled: ${text}`)
  vi.mocked(api.nextWorkflowNumber).mockImplementation(async (_token, format) => {
    if (!format.includes('{number')) throw new CodedApiError('WORKFLOW_INVALID_NUMBER_FORMAT', 'bad')
    return `next: ${format}`
  })
})

describe('WorkflowsSection', () => {
  it('lists the workflows with their terms; the default cannot be deleted', async () => {
    renderAt('/settings/workflows')

    const standard = await screen.findByTestId('workflow-wf-1')
    expect(standard).toHaveTextContent('Standard')
    expect(standard).toHaveTextContent('Default')
    expect(standard).toHaveTextContent('14 days to pay')
    expect(within(standard).queryByRole('button', { name: 'Delete Standard' })).not.toBeInTheDocument()
    expect(screen.getByTestId('workflow-wf-2')).toHaveTextContent('30 days to pay')
    expect(standard).toHaveTextContent('Numbers {year}-{number:4}')
  })

  it('makes another workflow the default', async () => {
    vi.mocked(api.setDefaultWorkflow).mockResolvedValue(workflow('wf-2', 'Trade', { is_default: true }))
    renderAt('/settings/workflows')

    await userEvent.click(await screen.findByRole('button', { name: 'Make Trade the default' }))

    expect(api.setDefaultWorkflow).toHaveBeenCalledWith('tok', 'wf-2')
    await waitFor(() => expect(api.listWorkflows).toHaveBeenCalledTimes(2))
  })

  it('deletes a workflow after asking', async () => {
    vi.mocked(api.deleteWorkflow).mockResolvedValue(null)
    renderAt('/settings/workflows')

    await userEvent.click(await screen.findByRole('button', { name: 'Delete Trade' }))
    await acceptConfirm()

    expect(api.deleteWorkflow).toHaveBeenCalledWith('tok', 'wf-2')
  })

  it('makes a workflow: name, term and a text of its own in one language, the others standard', async () => {
    vi.mocked(api.createWorkflow).mockResolvedValue(workflow('wf-3', 'Wholesale'))
    renderAt('/settings/workflows/new')

    await userEvent.type(await screen.findByLabelText('Name'), 'Wholesale')
    await userEvent.clear(screen.getByLabelText('Payment term (days)'))
    await userEvent.type(screen.getByLabelText('Payment term (days)'), '45')
    await userEvent.click(within(screen.getByRole('region', { name: 'Payment text' })).getByRole('tab', { name: 'Dutch' }))
    const text = screen.getByLabelText('Payment text in Dutch')
    expect(text).toHaveValue(standardTexts.nl)
    await userEvent.clear(text)
    await userEvent.type(text, 'Betaal binnen 45 dagen, kenmerk ')
    await userEvent.selectOptions(screen.getByLabelText('Insert'), 'payment_reference')
    expect(text).toHaveValue('Betaal binnen 45 dagen, kenmerk {payment_reference}')
    await waitFor(() => expect(screen.getByTestId('workflow-sample')).toHaveTextContent('filled: Betaal binnen 45 dagen, kenmerk {payment_reference}'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createWorkflow).toHaveBeenCalledWith('tok', {
      name: 'Wholesale', payment_term_days: 45, number_format: '{year}-{number:4}', payment_texts: { nl: 'Betaal binnen 45 dagen, kenmerk {payment_reference}' },
      reminders: { on: false, first_after_days: 7, repeat_days: 14, max: 3 }, reminder_subjects: {}, reminder_texts: {},
      email_subjects: {}, email_texts: {}, paid_payment_texts: {}, paid_email_subjects: {}, paid_email_texts: {},
      quotes: { signing: false, link_days: 30, shop_signs_first: false, auto_order: false, order_warehouse_id: null },
      quote_email_subjects: {}, quote_email_texts: {},
    }))
    expect(await screen.findByRole('heading', { name: 'Workflows' })).toBeInTheDocument()
  })

  it('numbers by a format of its own, showing the next number it would give', async () => {
    vi.mocked(api.updateWorkflow).mockResolvedValue(workflow('wf-2', 'Trade'))
    renderAt('/settings/workflows/wf-2')

    const format = await screen.findByLabelText('Number format')
    expect(format).toHaveValue('{year}-{number:4}')
    await waitFor(() => expect(screen.getByTestId('workflow-next-number')).toHaveTextContent('next: {year}-{number:4}'))

    await userEvent.clear(format)
    await userEvent.type(format, 'T{{year}/')
    await waitFor(() => expect(screen.getByTestId('workflow-next-number'))
      .toHaveTextContent('A number format has {number} (or {number:4} for four digits) once'))
    expect(format).toHaveAttribute('aria-invalid', 'true')

    await userEvent.click(screen.getByRole('button', { name: '{number:4}' }))
    expect(format).toHaveValue('T{year}/{number:4}')
    await waitFor(() => expect(screen.getByTestId('workflow-next-number')).toHaveTextContent('next: T{year}/{number:4}'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-2', expect.objectContaining({ number_format: 'T{year}/{number:4}' })))
  })

  it('sends reminders by itself on a schedule, with an email of its own in one language', async () => {
    vi.mocked(api.updateWorkflow).mockResolvedValue(workflow('wf-2', 'Trade'))
    renderAt('/settings/workflows/wf-2')

    await userEvent.click(await screen.findByLabelText('Send payment reminders for late invoices by themselves'))
    const first = screen.getByLabelText('First reminder, days after the due date')
    await userEvent.clear(first)
    await userEvent.type(first, '3')
    const reminders = within(screen.getByRole('region', { name: 'Payment reminders' }))
    await userEvent.click(reminders.getByRole('tab', { name: 'Dutch' }))
    const subject = reminders.getByLabelText('Subject')
    expect(subject).toHaveValue(standardSubjects.nl)
    const body = reminders.getByLabelText('Text')
    await userEvent.clear(body)
    await userEvent.type(body, 'Al ')
    await userEvent.selectOptions(screen.getByLabelText('Insert in the email'), 'days_overdue')
    expect(body).toHaveValue('Al {days_overdue}')
    await waitFor(() => expect(screen.getByTestId('workflow-reminder-sample')).toHaveTextContent('filled: Al {days_overdue}'))
    expect(api.sampleWorkflowText).toHaveBeenCalledWith('tok', 'Al {days_overdue}', 'nl', 'reminder')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-2', expect.objectContaining({
      reminders: { on: true, first_after_days: 3, repeat_days: 14, max: 3 }, reminder_subjects: {}, reminder_texts: { nl: 'Al {days_overdue}' },
    })))
  })

  it('changes the invoice email in one language, the others standard', async () => {
    vi.mocked(api.updateWorkflow).mockResolvedValue(workflow('wf-2', 'Trade'))
    renderAt('/settings/workflows/wf-2')

    const email = within(await screen.findByRole('region', { name: 'Invoice email' }))
    await userEvent.click(email.getByRole('tab', { name: 'Dutch' }))
    const subject = email.getByLabelText('Subject')
    await userEvent.clear(subject)
    await userEvent.type(subject, 'Factuur ')
    await userEvent.selectOptions(email.getByLabelText('Insert in the invoice email'), 'invoice_number')
    expect(subject).toHaveValue('Factuur {invoice_number}')
    await waitFor(() => expect(email.getByTestId('workflow-email-sample-subject')).toHaveTextContent('filled: Factuur {invoice_number}'))
    expect(api.sampleWorkflowText).toHaveBeenCalledWith('tok', 'Factuur {invoice_number}', 'nl', 'payment')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-2', expect.objectContaining({
      email_subjects: { nl: 'Factuur {invoice_number}' }, email_texts: {},
    })))
  })

  it('has its own texts for paid invoices: payment text and email', async () => {
    vi.mocked(api.listWorkflows).mockResolvedValue([
      workflow('wf-1', 'Standard', { is_default: true, standard_paid_payment_texts: standardPaidTexts,
        standard_paid_email_subjects: standardPaidSubjects, standard_paid_email_texts: standardPaidEmailTexts }),
      workflow('wf-2', 'Trade', { paid_payment_texts: { en: 'Paid already.' } }),
    ])
    vi.mocked(api.updateWorkflow).mockResolvedValue(workflow('wf-2', 'Trade'))
    renderAt('/settings/workflows/wf-2')

    const payment = within(await screen.findByRole('region', { name: 'Payment text' }))
    expect(screen.getByLabelText('Payment text in English')).toHaveValue(standardTexts.en)
    await userEvent.click(payment.getByRole('tab', { name: 'Paid' }))
    const paidText = screen.getByLabelText('Paid payment text in English')
    expect(paidText).toHaveValue('Paid already.')
    await userEvent.click(payment.getByRole('tab', { name: 'Dutch' }))
    expect(screen.getByLabelText('Paid payment text in Dutch')).toHaveValue(standardPaidTexts.nl)
    await userEvent.clear(screen.getByLabelText('Paid payment text in Dutch'))
    await userEvent.type(screen.getByLabelText('Paid payment text in Dutch'), 'Betaald, dank je.')

    const email = within(screen.getByRole('region', { name: 'Invoice email' }))
    await userEvent.click(email.getByRole('tab', { name: 'Paid' }))
    await userEvent.click(email.getByRole('tab', { name: 'Dutch' }))
    const subject = email.getByLabelText('Subject')
    expect(subject).toHaveValue(standardPaidSubjects.nl)
    await userEvent.clear(subject)
    await userEvent.type(subject, 'Betaalde factuur')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateWorkflow).toHaveBeenCalledWith('tok', 'wf-2', expect.objectContaining({
      payment_texts: {}, paid_payment_texts: { en: 'Paid already.', nl: 'Betaald, dank je.' },
      email_subjects: {}, email_texts: {}, paid_email_subjects: { nl: 'Betaalde factuur' }, paid_email_texts: {},
    })))
  })

  it('does not save a reminder schedule out of bounds', async () => {
    renderAt('/settings/workflows/wf-2')

    const max = await screen.findByLabelText('Reminders in all')
    await userEvent.clear(max)
    await userEvent.type(max, '11')
    expect(max).toHaveAttribute('aria-invalid', 'true')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(api.updateWorkflow).not.toHaveBeenCalled()
  })

  it('warns about a name in braces that is no value, and shows what the server refuses', async () => {
    vi.mocked(api.updateWorkflow).mockRejectedValue(new CodedApiError('WORKFLOW_NAME_TAKEN', 'taken'))
    renderAt('/settings/workflows/wf-2')

    const text = await screen.findByLabelText('Payment text in English')
    await userEvent.clear(text)
    await userEvent.type(text, 'Pay {{amont}')
    expect(screen.getByRole('alert')).toHaveTextContent('Not a value that can be filled in: {amont}')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Another workflow already has this name.')).toBeInTheDocument()
  })
})
