// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { MarkPaidDialog } from '../MarkPaidDialog'
import { CodedApiError } from '../../../api/codedApiError'
import { payout } from './fixtures'

vi.mock('../../courierApi')
import * as api from '../../courierApi'

beforeEach(() => vi.resetAllMocks())

function renderDialog() {
  const onDone = vi.fn()
  const onClose = vi.fn()
  render(<MarkPaidDialog token="tok" payout={payout()} today="2026-12-14" onDone={onDone} onClose={onClose} />)
  return { onDone, onClose }
}

describe('MarkPaidDialog', () => {
  it('marks the payment paid today by default, with the invoice and note', async () => {
    vi.mocked(api.markPayoutPaid).mockResolvedValue(payout({ status: 'paid' }))
    const { onDone } = renderDialog()
    expect(screen.getByLabelText('Paid on')).toHaveValue('2026-12-14')
    await userEvent.type(screen.getByLabelText('Their invoice number'), 'INV-12')
    await userEvent.type(screen.getByLabelText('Note'), 'bank')
    await userEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('Marked paid.'))
    expect(api.markPayoutPaid).toHaveBeenCalledWith('tok', 'p-1', { paid_on: '2026-12-14', invoice_reference: 'INV-12', note: 'bank' })
    expect(api.uploadPayoutFile).not.toHaveBeenCalled()
  })

  it('attaches the chosen proof after marking it paid', async () => {
    vi.mocked(api.markPayoutPaid).mockResolvedValue(payout({ status: 'paid' }))
    vi.mocked(api.uploadPayoutFile).mockResolvedValue({ id: 'f-1' } as never)
    const { onDone } = renderDialog()
    const file = new File(['%PDF'], 'proof.pdf', { type: 'application/pdf' })
    await userEvent.upload(screen.getByLabelText('Proof of payment (PDF or picture, optional)'), file)
    await userEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(api.uploadPayoutFile).toHaveBeenCalledWith('tok', 'p-1', file))
    expect(onDone).toHaveBeenCalledWith('Marked paid.')
  })

  it('still closes when only the proof fails, saying why', async () => {
    vi.mocked(api.markPayoutPaid).mockResolvedValue(payout({ status: 'paid' }))
    vi.mocked(api.uploadPayoutFile).mockRejectedValue(new CodedApiError('DELIVERY_PAYOUT_FILE_TYPE', 'type'))
    const { onDone } = renderDialog()
    await userEvent.upload(screen.getByLabelText('Proof of payment (PDF or picture, optional)'), new File(['x'], 'a.pdf', { type: 'application/pdf' }))
    await userEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))
    await waitFor(() => expect(onDone).toHaveBeenCalledWith(expect.stringMatching(/^Marked paid, but the proof couldn't be attached: .+PDF/)))
  })

  it('shows why marking it paid failed and stays open', async () => {
    vi.mocked(api.markPayoutPaid).mockRejectedValue(new CodedApiError('DELIVERY_PAYOUT_NOT_OPEN', 'not open'))
    const { onDone } = renderDialog()
    await userEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Only a payment still to pay can be marked paid.')
    expect(onDone).not.toHaveBeenCalled()
  })

  it('needs the day it was paid', async () => {
    renderDialog()
    await userEvent.clear(screen.getByLabelText('Paid on'))
    expect(screen.getByRole('button', { name: 'Mark as paid' })).toBeDisabled()
  })
})
