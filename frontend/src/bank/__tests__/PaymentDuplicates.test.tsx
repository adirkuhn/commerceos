// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import bankSpec from '../../../../backend/api/bank/openapi.yaml?raw'
import { renderAt } from '../../test/renderAt'
import type { PaymentDuplicateDocument, PaymentDuplicatePair, PaymentDuplicatePayment } from '../types'

vi.mock('../api', () => ({ listPaymentDuplicates: vi.fn(), mergePaymentDuplicates: vi.fn() }))
import * as api from '../api'
import { PaidTwice, PaymentDuplicates } from '../PaymentDuplicates'

const doc: PaymentDuplicateDocument = { kind: 'invoice', id: 'inv-1', number: '2026-0001', party: 'Example Shop B.V.', currency: 'EUR', owed_minor: 1210, paid_minor: 2420 }
const pay = (over: Partial<PaymentDuplicatePayment>): PaymentDuplicatePayment => ({
  id: 'p', paid_on: '2026-11-20', amount_minor: 1210, bank_transaction_id: null, booked_on_account: false,
  source: 'manual', sources: [], created_at: '2026-11-20T10:00:00Z', ...over,
})
const pair: PaymentDuplicatePair = {
  document: doc,
  keep: pay({ id: 'keep-1', bank_transaction_id: 'tx-1', source: 'bank' }),
  drop: pay({ id: 'drop-1', paid_on: '2026-11-21', source: 'bookkeeping_import', sources: ['bookkeeping_import'] }),
  reason: 'bank_and_recorded',
}

beforeEach(() => vi.clearAllMocks())

describe('PaymentDuplicates', () => {
  it('lists the payments recorded twice and merges after the confirm', async () => {
    vi.mocked(api.listPaymentDuplicates).mockResolvedValue([pair])
    vi.mocked(api.mergePaymentDuplicates).mockResolvedValue(undefined)
    const onMerged = vi.fn()
    renderAt(<PaymentDuplicates token="t" onMerged={onMerged} />, '/bank')

    expect(await screen.findByText('Possible duplicate payments (1)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    const row = screen.getByTestId('duplicate-pair')
    expect(within(row).getByText('Bank and recorded')).toBeInTheDocument()
    expect(within(row).getByText('Recorded by').closest('tr')).toHaveTextContent('bookkeeping import')
    for (const link of within(row).getAllByRole('link', { name: /2026-0001/ })) expect(link).toHaveAttribute('href', '/invoices/inv-1')

    await userEvent.click(within(row).getByRole('button', { name: 'Merge' }))
    expect(api.mergePaymentDuplicates).not.toHaveBeenCalled()
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergePaymentDuplicates).toHaveBeenCalledWith('t', 'invoice', 'inv-1', 'keep-1', 'drop-1'))
    expect(onMerged).toHaveBeenCalled()
  })

  it('shows nothing without pairs', async () => {
    vi.mocked(api.listPaymentDuplicates).mockResolvedValue([])
    renderAt(<PaymentDuplicates token="t" />, '/bank')
    await waitFor(() => expect(api.listPaymentDuplicates).toHaveBeenCalled())
    expect(screen.queryByText(/Possible duplicate payments/)).not.toBeInTheDocument()
  })

  it('the payment type has exactly the fields the spec requires', () => {
    const fields: Record<keyof PaymentDuplicatePayment, boolean> = {
      id: true, paid_on: true, amount_minor: true, bank_transaction_id: false, booked_on_account: true, source: true, sources: true, created_at: true,
    }
    const block = bankSpec.replace(/\r\n/g, '\n').split('\n    BankPaymentDuplicatePayment:\n')[1] ?? ''
    const required = (/\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)?.[1] ?? '').split(',').map(s => s.trim()).sort()
    expect(Object.entries(fields).filter(([, r]) => r).map(([k]) => k).sort()).toEqual(required)
  })
})

describe('PaidTwice', () => {
  it('asks "Paid twice?" on the document and removes the copy after the confirm', async () => {
    vi.mocked(api.listPaymentDuplicates).mockResolvedValue([pair])
    vi.mocked(api.mergePaymentDuplicates).mockResolvedValue(undefined)
    const onMerged = vi.fn()
    renderAt(<PaidTwice token="t" kind="invoice" documentId="inv-1" onMerged={onMerged} />, '/invoices/inv-1')

    expect(await screen.findByText('Paid twice?')).toBeInTheDocument()
    expect(api.listPaymentDuplicates).toHaveBeenCalledWith('t', { kind: 'invoice', documentId: 'inv-1' })
    await userEvent.click(screen.getByRole('button', { name: 'Merge' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergePaymentDuplicates).toHaveBeenCalledWith('t', 'invoice', 'inv-1', 'keep-1', 'drop-1'))
    expect(onMerged).toHaveBeenCalled()
  })

  it('shows why a merge is refused', async () => {
    vi.mocked(api.listPaymentDuplicates).mockResolvedValue([pair])
    vi.mocked(api.mergePaymentDuplicates).mockRejectedValue(new Error('booked in a closed year'))
    renderAt(<PaidTwice token="t" kind="invoice" documentId="inv-1" onMerged={vi.fn()} />, '/invoices/inv-1')
    await userEvent.click(await screen.findByRole('button', { name: 'Merge' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('booked in a closed year')
  })
})
