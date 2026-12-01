// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../api', () => ({ invoicePayment: vi.fn(), previewInvoicePayment: vi.fn() }))
import * as api from '../api'
import { PaymentText } from '../PaymentText'
import type { DraftInput } from '../types'

const renderText = (version = 'v1', id: string | null = 'inv-1') =>
  render(<MemoryRouter><PaymentText token="tok" invoiceId={id} version={version} /></MemoryRouter>)

beforeEach(() => vi.clearAllMocks())

describe('PaymentText', () => {
  it('shows the invoice payment text as printed, with a way to its workflow', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: 'Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.', reference: 'RF3120260001', provisional: false, workflow_id: 'wf-2', workflow_name: 'Trade' })
    renderText()

    expect(await screen.findByTestId('payment-text')).toHaveTextContent('Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.')
    expect(screen.getByRole('link', { name: 'Edit in workflow Trade' })).toHaveAttribute('href', '/settings/workflows/wf-2')
    expect(screen.queryByText(/final when the invoice is issued/)).not.toBeInTheDocument()
  })

  it('fills in an invoice being made as typed, saying the reference is not final yet', async () => {
    vi.mocked(api.previewInvoicePayment).mockResolvedValue({ text: 'Pay by 11-12-2026, mentioning RF63 2026 0007.', reference: 'RF6320260007', provisional: true, workflow_id: null, workflow_name: 'Standard' })
    const draft: DraftInput = { customer_id: null, reference: '', currency: 'EUR', prices_include_tax: false, language: 'en', issue_date: null, payment_term_days: null, workflow_id: null, notes: '', layout_id: null, lines: [] }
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
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: 'Pay.', reference: '', provisional: false, workflow_id: null, workflow_name: 'Standard' })
    const { rerender } = renderText('v1')
    expect(await screen.findByRole('link', { name: 'Edit in workflow Standard' })).toHaveAttribute('href', '/settings/workflows')

    rerender(<MemoryRouter><PaymentText token="tok" invoiceId="inv-1" version="v2" /></MemoryRouter>)
    await waitFor(() => expect(api.invoicePayment).toHaveBeenCalledTimes(2))
  })

  it('shows nothing before the invoice is saved, or when it asks for nothing', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: '', reference: '', provisional: false, workflow_id: null, workflow_name: 'Standard' })
    const { container } = renderText('v1', null)
    expect(api.invoicePayment).not.toHaveBeenCalled()
    expect(container).toBeEmptyDOMElement()
  })
})
