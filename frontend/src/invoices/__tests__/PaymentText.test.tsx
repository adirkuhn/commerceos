// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../api', () => ({ invoicePayment: vi.fn(), previewInvoicePayment: vi.fn() }))
vi.mock('../../workflows/api', () => ({ setWorkflowPaymentText: vi.fn(), listWorkflows: vi.fn() }))
import userEvent from '@testing-library/user-event'
import * as api from '../api'
import * as workflowApi from '../../workflows/api'
import { PaymentText } from '../PaymentText'
import type { DraftInput, InvoicePayment } from '../types'

// A payment as read, not to be changed in place unless said otherwise.
const paid = (p: Partial<InvoicePayment> & Pick<InvoicePayment, 'text' | 'reference' | 'provisional' | 'workflow_id' | 'workflow_name'>): InvoicePayment =>
  ({ language: 'en', template: '', editable: false, says_paid: false, ...p })

const renderText = (version = 'v1', id: string | null = 'inv-1') =>
  render(<MemoryRouter><PaymentText token="tok" invoiceId={id} version={version} /></MemoryRouter>)

beforeEach(() => vi.clearAllMocks())

describe('PaymentText', () => {
  it('shows the invoice payment text as printed, with a way to its workflow', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue(paid({ text: 'Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.', reference: 'RF3120260001', provisional: false, workflow_id: 'wf-2', workflow_name: 'Trade' }))
    renderText()

    expect(await screen.findByTestId('payment-text')).toHaveTextContent('Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.')
    expect(screen.getByRole('link', { name: 'Edit in workflow Trade' })).toHaveAttribute('href', '/settings/workflows/wf-2')
    expect(screen.queryByText(/final when the invoice is issued/)).not.toBeInTheDocument()
  })

  it('fills in an invoice being made as typed, saying the reference is not final yet', async () => {
    vi.mocked(api.previewInvoicePayment).mockResolvedValue(paid({ text: 'Pay by 11-12-2026, mentioning RF63 2026 0007.', reference: 'RF6320260007', provisional: true, workflow_id: null, workflow_name: 'Standard' }))
    const draft: DraftInput = { customer_id: null, bill_to: null, reference: '', currency: 'EUR', prices_include_tax: false, language: 'en', issue_date: null, payment_term_days: null, workflow_id: null, notes: '', layout_id: null, lines: [] }
    const { rerender } = render(<MemoryRouter><PaymentText token="tok" draft={draft} /></MemoryRouter>)

    expect(await screen.findByTestId('payment-text')).toHaveTextContent('mentioning RF63 2026 0007.')
    expect(screen.getByText('The number and payment reference are final when the invoice is issued.')).toBeInTheDocument()
    expect(api.previewInvoicePayment).toHaveBeenCalledWith('tok', draft)
    expect(api.invoicePayment).not.toHaveBeenCalled()

    rerender(<MemoryRouter><PaymentText token="tok" draft={null} /></MemoryRouter>)
    expect(screen.getByTestId('payment-text')).toBeInTheDocument()
    rerender(<MemoryRouter><PaymentText token="tok" draft={{ ...draft, language: 'nl' }} /></MemoryRouter>)
    await waitFor(() => expect(api.previewInvoicePayment).toHaveBeenCalledTimes(2))
  })

  it('reads it again after a save, and links to the list for the standard workflow', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue(paid({ text: 'Pay.', reference: '', provisional: false, workflow_id: null, workflow_name: 'Standard' }))
    const { rerender } = renderText('v1')
    expect(await screen.findByRole('link', { name: 'Edit in workflow Standard' })).toHaveAttribute('href', '/settings/workflows')

    rerender(<MemoryRouter><PaymentText token="tok" invoiceId="inv-1" version="v2" /></MemoryRouter>)
    await waitFor(() => expect(api.invoicePayment).toHaveBeenCalledTimes(2))
  })

  describe('changed in place', () => {
    const draftText = paid({
      text: 'Betaal € 12,10 voor 11-12-2026 o.v.v. RF63 2026 0007.', reference: 'RF6320260007', provisional: true,
      workflow_id: 'wf-2', workflow_name: 'Trade', language: 'nl', template: 'Betaal {amount} voor {due_date} o.v.v. {payment_reference}.', editable: true,
    })

    it('opens the workflow text with its values in braces, and says where it applies', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValue(draftText)
      renderText()

      await userEvent.click(await screen.findByRole('button', { name: 'Change the payment text' }))

      const area = screen.getByRole('textbox', { name: 'Payment text in Dutch' })
      expect(area).toHaveValue('Betaal {amount} voor {due_date} o.v.v. {payment_reference}.')
      expect(area).toHaveFocus()
      expect(screen.getByText('Changes it for every invoice in Dutch that follows workflow Trade.')).toBeInTheDocument()
    })

    it('inserts a value, saves it to the workflow and shows it filled in', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValueOnce(draftText)
        .mockResolvedValueOnce({ ...draftText, text: 'Betaal € 12,10. Vragen? Mail Example Shop.', template: 'Betaal {amount}. Vragen? Mail {company}.' })
      vi.mocked(workflowApi.setWorkflowPaymentText).mockResolvedValue({} as never)
      renderText()
      await userEvent.click(await screen.findByRole('button', { name: 'Change the payment text' }))
      const area = screen.getByRole('textbox', { name: 'Payment text in Dutch' })

      await userEvent.clear(area)
      await userEvent.type(area, 'Betaal {{amount}. Vragen? Mail ')
      await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Insert' }), 'company')
      await userEvent.type(area, '.')
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))

      expect(workflowApi.setWorkflowPaymentText).toHaveBeenCalledWith('tok', 'wf-2', 'nl', 'Betaal {amount}. Vragen? Mail {company}.')
      expect(await screen.findByTestId('payment-text')).toHaveTextContent('Betaal € 12,10. Vragen? Mail Example Shop.')
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
      await waitFor(() => expect(screen.getByRole('button', { name: 'Change the payment text' })).toHaveFocus())
    })

    it('stores the standard workflow first when the shop never did', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValue({ ...draftText, workflow_id: null, workflow_name: 'Standard' })
      vi.mocked(workflowApi.listWorkflows).mockResolvedValue([{ id: 'wf-std', is_default: true } as never])
      vi.mocked(workflowApi.setWorkflowPaymentText).mockResolvedValue({} as never)
      renderText()
      await userEvent.click(await screen.findByRole('button', { name: 'Change the payment text' }))
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))

      await waitFor(() => expect(workflowApi.setWorkflowPaymentText).toHaveBeenCalledWith('tok', 'wf-std', 'nl', draftText.template))
    })

    it('names an unknown value and keeps the text when the server refuses it', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValue(draftText)
      vi.mocked(workflowApi.setWorkflowPaymentText).mockRejectedValue(Object.assign(new Error('bad'), { code: 'WORKFLOW_UNKNOWN_PLACEHOLDER' }))
      renderText()
      await userEvent.click(await screen.findByRole('button', { name: 'Change the payment text' }))
      const area = screen.getByRole('textbox', { name: 'Payment text in Dutch' })
      await userEvent.type(area, ' {{bedrag}')

      expect(screen.getByText('Not a value that can be filled in: {bedrag}')).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))

      expect(await screen.findByRole('alert')).toBeInTheDocument()
      expect(area).toHaveValue(`${draftText.template} {bedrag}`)
    })

    it('cancels with the button or Escape, leaving the workflow alone', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValue(draftText)
      renderText()
      await userEvent.click(await screen.findByRole('button', { name: 'Change the payment text' }))
      await userEvent.type(screen.getByRole('textbox'), ' extra')
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument()

      screen.getByRole('button', { name: 'Change the payment text' }).focus()
      await userEvent.keyboard('{Enter}')
      expect(screen.getByRole('textbox')).toHaveValue(draftText.template)
      await userEvent.keyboard('{Escape}')
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
      await waitFor(() => expect(screen.getByRole('button', { name: 'Change the payment text' })).toHaveFocus())
      expect(workflowApi.setWorkflowPaymentText).not.toHaveBeenCalled()
    })

    it('leaves an issued invoice as it is', async () => {
      vi.mocked(api.invoicePayment).mockResolvedValue({ ...draftText, provisional: false, editable: false })
      renderText()

      expect(await screen.findByTestId('payment-text')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Change the payment text' })).not.toBeInTheDocument()
    })
  })

  it('shows nothing before the invoice is saved, or when it asks for nothing', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue(paid({ text: '', reference: '', provisional: false, workflow_id: null, workflow_name: 'Standard' }))
    const { container } = renderText('v1', null)
    expect(api.invoicePayment).not.toHaveBeenCalled()
    expect(container).toBeEmptyDOMElement()
  })
})
