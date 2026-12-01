// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../api', () => ({ invoicePayment: vi.fn() }))
import * as api from '../api'
import { PaymentText } from '../PaymentText'

const renderText = (version = 'v1', id: string | null = 'inv-1') =>
  render(<MemoryRouter><PaymentText token="tok" invoiceId={id} version={version} /></MemoryRouter>)

beforeEach(() => vi.clearAllMocks())

describe('PaymentText', () => {
  it('shows the invoice payment text as printed, with a way to its workflow', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: 'Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.', reference: 'RF3120260001', workflow_id: 'wf-2', workflow_name: 'Trade' })
    renderText()

    expect(await screen.findByTestId('payment-text')).toHaveTextContent('Please pay €12.10 by 11-12-2026, mentioning RF31 2026 0001.')
    expect(screen.getByRole('link', { name: 'Edit in workflow Trade' })).toHaveAttribute('href', '/settings/workflows/wf-2')
  })

  it('reads it again after a save, and links to the list for the standard workflow', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: 'Pay.', reference: '', workflow_id: null, workflow_name: 'Standard' })
    const { rerender } = renderText('v1')
    expect(await screen.findByRole('link', { name: 'Edit in workflow Standard' })).toHaveAttribute('href', '/settings/workflows')

    rerender(<MemoryRouter><PaymentText token="tok" invoiceId="inv-1" version="v2" /></MemoryRouter>)
    await waitFor(() => expect(api.invoicePayment).toHaveBeenCalledTimes(2))
  })

  it('shows nothing before the invoice is saved, or when it asks for nothing', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValue({ text: '', reference: '', workflow_id: null, workflow_name: 'Standard' })
    const { container } = renderText('v1', null)
    expect(api.invoicePayment).not.toHaveBeenCalled()
    expect(container).toBeEmptyDOMElement()
  })
})
