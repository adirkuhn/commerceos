// @vitest-environment jsdom
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { PayoutView } from '../PayoutView'
import { payout } from './fixtures'
import type { Courier, Payout } from '../../courierTypes'
import { forgetSummaries } from '../../../entities/summaries'

vi.mock('../../courierApi')
vi.mock('../../../documents/pdf', () => ({ openFileLink: vi.fn() }))
import { openFileLink } from '../../../documents/pdf'
// The pages are only reached with the deliveries module on.
vi.mock('../../../modules/ModulesProvider', async importOriginal => ({
  ...await importOriginal<typeof import('../../../modules/ModulesProvider')>(), useModules: () => ({ isOn: () => true }),
}))
import * as api from '../../courierApi'

beforeEach(() => {
  vi.resetAllMocks()
  forgetSummaries()
  localStorage.setItem('commerceos.amounts', 'visible')
})

function renderView(p: Payout, canEdit = true) {
  vi.mocked(api.getPayout).mockResolvedValue(p)
  render(<MemoryRouter><PayoutView token="tok" courierId="c-1" payoutId={p.id} canEdit={canEdit} /></MemoryRouter>)
}

describe('PayoutView', () => {
  it('shows the payment: status, period, totals and its shipments', async () => {
    renderView(payout({ note: 'december run' }))
    const rows = await screen.findAllByTestId('payout-line')
    expect(screen.getByTestId('payout-status')).toHaveTextContent('To pay')
    expect(screen.getByText('december run')).toBeInTheDocument()
    expect(screen.getByLabelText('Totals')).toHaveTextContent(/13[.,]31/)
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByRole('link', { name: '#1001' })).toHaveAttribute('href', '/sales-orders/so-1')
    expect(within(rows[0]).getByRole('link', { name: 'Ana Silva' })).toHaveAttribute('href', '/customers/cu-1')
    expect(within(rows[1]).queryByRole('link', { name: 'Guest' })).not.toBeInTheDocument()
    expect(rows[1]).toHaveTextContent('Guest')
    expect(screen.getByRole('link', { name: 'Jan' })).toHaveAttribute('href', '/couriers/c-1')
  })

  it("shows the courier's card on its name", async () => {
    vi.mocked(api.getCourier).mockResolvedValue({ id: 'c-1', name: 'Jan', kind: 'company', email: '', phone: '', currency_code: 'EUR',
      vat_rate_basis_points: 0, default_rate: { fixed_minor: 500, per_km_minor: 0 }, method_rates: [], active: true, created_at: '', updated_at: '' } as Courier)
    renderView(payout())
    const back = await screen.findByRole('link', { name: 'Jan' })
    act(() => back.focus())
    const card = await screen.findByRole('dialog', { name: 'Jan' }, { timeout: 2000 })
    expect(card).toHaveTextContent('Company')
  })

  it('marks it paid from its page', async () => {
    renderView(payout())
    await userEvent.click(await screen.findByRole('button', { name: 'Mark as paid' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('Mark payment as paid')
  })

  it('voids it after asking, and reads it again', async () => {
    renderView(payout({ status: 'paid', paid_on: '2026-12-20', invoice_reference: 'INV-1' }))
    expect(await screen.findByText('INV-1')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark as paid' })).not.toBeInTheDocument()
    vi.mocked(api.voidPayout).mockResolvedValue(payout({ status: 'voided' }))
    await userEvent.click(screen.getByRole('button', { name: 'Void' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Void' }))
    await waitFor(() => expect(api.voidPayout).toHaveBeenCalledWith('tok', 'p-1'))
    await waitFor(() => expect(api.getPayout).toHaveBeenCalledTimes(2))
  })

  it('attaches, opens and removes proofs of payment', async () => {
    const file = { id: 'f-1', file_name: 'transfer.pdf', content_type: 'application/pdf', size_bytes: 2048, uploaded_at: '2026-12-20T10:00:00Z' }
    renderView(payout({ files: [file] }))
    vi.mocked(openFileLink).mockResolvedValue()
    await userEvent.click(await screen.findByRole('button', { name: 'transfer.pdf' }))
    expect(openFileLink).toHaveBeenCalledWith('tok', '/deliveries/payouts/p-1/files/f-1', 'transfer.pdf')
    expect(screen.queryByRole('link', { name: /transfer\.pdf/ })).not.toBeInTheDocument()

    vi.mocked(api.uploadPayoutFile).mockResolvedValue(file)
    const proof = new File(['%PDF'], 'more.pdf', { type: 'application/pdf' })
    await userEvent.upload(screen.getByLabelText('Attach proof'), proof)
    await waitFor(() => expect(api.uploadPayoutFile).toHaveBeenCalledWith('tok', 'p-1', proof))

    vi.mocked(api.removePayoutFile).mockResolvedValue(undefined)
    await userEvent.click(screen.getByRole('button', { name: 'Remove transfer.pdf' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(api.removePayoutFile).toHaveBeenCalledWith('tok', 'p-1', 'f-1'))
  })

  it('shows why a proof could not be opened', async () => {
    const file = { id: 'f-1', file_name: 'transfer.pdf', content_type: 'application/pdf', size_bytes: 2048, uploaded_at: '2026-12-20T10:00:00Z' }
    renderView(payout({ files: [file] }))
    vi.mocked(openFileLink).mockRejectedValue(new Error('down'))
    await userEvent.click(await screen.findByRole('button', { name: 'transfer.pdf' }))
    expect(await screen.findByRole('alert')).not.toBeEmptyDOMElement()
  })

  it('shows a voided payment without actions', async () => {
    renderView(payout({ status: 'voided', voided_at: '2026-12-21T10:00:00Z' }))
    expect(await screen.findByTestId('payout-status')).toHaveTextContent('Voided')
    expect(screen.queryByRole('button', { name: 'Void' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Attach proof')).not.toBeInTheDocument()
  })

  it('lets a reader look only', async () => {
    renderView(payout(), false)
    await screen.findAllByTestId('payout-line')
    expect(screen.queryByRole('button', { name: 'Mark as paid' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Void' })).not.toBeInTheDocument()
  })

  it('says when the payment could not be read', async () => {
    vi.mocked(api.getPayout).mockRejectedValue(new Error('down'))
    render(<MemoryRouter><PayoutView token="tok" courierId="c-1" payoutId="p-1" canEdit /></MemoryRouter>)
    expect(await screen.findByRole('alert')).toHaveTextContent('down')
  })
})
