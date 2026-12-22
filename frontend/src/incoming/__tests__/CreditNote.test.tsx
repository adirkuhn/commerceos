// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'

vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../fx/hooks/useShopCurrencies', () => ({ useShopCurrencies: () => ['EUR'] }))
vi.mock('../api', () => ({
  getIncoming: vi.fn(), updateIncoming: vi.fn(), bookIncoming: vi.fn(), setIncomingExchangeRate: vi.fn(), reopenIncoming: vi.fn(), deleteIncoming: vi.fn(),
  listIncomingDuplicates: vi.fn(), listIncomingDocumentDuplicates: vi.fn(async () => []), mergeIncomingDocuments: vi.fn(), fetchIncomingThumbnail: vi.fn(async () => null), addIncomingFile: vi.fn(), deleteIncomingFile: vi.fn(), fetchIncomingFile: vi.fn(),
  recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn(), readIncomingAgain: vi.fn(), supplierFromReading: vi.fn(), supplierHints: vi.fn(), supplierSuggestions: vi.fn(async () => []),
  listIncomingDeliveries: vi.fn(async () => []), setIncomingDelivery: vi.fn(), listIncoming: vi.fn(), createIncoming: vi.fn(), bulkIncoming: vi.fn(),
}))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(), listLedgerAccounts: vi.fn(), getLineUsage: vi.fn(), createVatCode: vi.fn() }))
vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(), getSupplier: vi.fn() }))
vi.mock('../../journal/api', () => ({ listEntries: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })) }))
import * as api from '../api'
import * as bookkeeping from '../../bookkeeping/api'
import * as suppliers from '../../suppliers/api'
import { IncomingDocumentPage } from '../IncomingDocumentPage'
import { IncomingList } from '../IncomingList'
import { toInput } from '../types'

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDuplicates).mockResolvedValue([])
  vi.mocked(api.fetchIncomingFile).mockResolvedValue({ blob: new Blob(['%PDF'], { type: 'application/pdf' }), name: null })
  vi.mocked(bookkeeping.listVatCodes).mockResolvedValue([
    { id: 'p21', key: '', name: '21% purchase', kind: 'purchase', rate_basis_points: 2100, boxes: [], active: true, position: 0, is_default: false },
  ])
  vi.mocked(bookkeeping.listLedgerAccounts).mockResolvedValue([])
  vi.mocked(suppliers.listSuppliers).mockResolvedValue([])
  globalThis.URL.createObjectURL = vi.fn(() => 'blob:x')
  globalThis.URL.revokeObjectURL = vi.fn()
})

const credit = (over = {}) => incomingDoc({ kind: 'credit_note', reference: 'NC-1', corrects_reference: 'FAC FRA1/4685', ...over })

function page() {
  return renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={vi.fn()} />, '/incoming/doc-1')
}

describe('credit notes', () => {
  it('offers credit note as a kind and asks for the invoice it corrects', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc())
    vi.mocked(api.updateIncoming).mockImplementation(async (_t, _id, input) => credit({ kind: input.kind ?? 'credit_note', corrects_reference: input.corrects_reference ?? '' }))
    page()

    const kind = await screen.findByLabelText('Kind')
    expect(within(kind).getByRole('option', { name: 'Credit note' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Corrects invoice')).not.toBeInTheDocument()
    await userEvent.selectOptions(kind, 'credit_note')
    const corrects = await screen.findByLabelText('Corrects invoice')
    await userEvent.type(corrects, 'FAC 9')

    await waitFor(() => expect(api.updateIncoming).toHaveBeenCalled(), { timeout: 2000 })
    const calls = vi.mocked(api.updateIncoming).mock.calls
    expect(calls[calls.length - 1][2]).toMatchObject({ kind: 'credit_note', corrects_reference: 'FAC 9' })
  })

  it('shows a credit note with its badge, totals as printed and money to get back', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(credit({ status: 'booked', settlement: { paid_minor: 0, balance_minor: -2420, state: 'open' } }))
    page()

    expect(await screen.findByTestId('incoming-credit-note')).toHaveTextContent('Credit note')
    expect(screen.getByLabelText('Corrects invoice')).toHaveValue('FAC FRA1/4685')
    expect(screen.getByTestId('incoming-gross')).toHaveTextContent('€24.20')
    expect(screen.getByText('Total to get back')).toBeInTheDocument()
    expect(screen.getByTestId('incoming-balance')).toHaveTextContent('€24.20')
    expect(screen.getByText('Left to receive')).toBeInTheDocument()
    expect(screen.getByTestId('incoming-state')).toHaveTextContent('To receive')
  })

  it('records money received as a negative payment, typed in positive', async () => {
    const booked = credit({ status: 'booked', settlement: { paid_minor: 0, balance_minor: -2420, state: 'open' } })
    vi.mocked(api.getIncoming).mockResolvedValue(booked)
    vi.mocked(api.recordIncomingPayment).mockResolvedValue({ ...booked, payments: [{ id: 'p1', paid_on: '2026-03-05', amount_minor: -2420, note: '', bank_transaction_id: null, bank_link: '' }],
      settlement: { paid_minor: -2420, balance_minor: 0, state: 'paid' } })
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Record money received' }))
    expect(screen.getByLabelText('Amount')).toHaveValue('24.20')
    await userEvent.click(screen.getByRole('button', { name: 'Record' }))
    await waitFor(() => expect(api.recordIncomingPayment).toHaveBeenCalledWith('t', 'doc-1', expect.objectContaining({ amount_minor: -2420 })))
    expect(await screen.findByTestId('incoming-state')).toHaveTextContent('Received')
  })

  it('lists credit notes, filters them and never puts one in a payment batch', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([
      credit({ status: 'booked', settlement: { paid_minor: -2500, balance_minor: 80, state: 'overpaid' } }),
    ])
    renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')

    const row = (await screen.findByRole('button', { name: 'NC-1' })).closest('tr')!
    expect(within(row).getByText('Credit')).toBeInTheDocument()
    expect(within(row).getByText('€24.20')).toBeInTheDocument()
    await userEvent.click(within(row).getByRole('checkbox'))
    expect(screen.getByRole('button', { name: 'Pay (0)' })).toBeDisabled()

    await userEvent.click(within(screen.getByRole('group', { name: 'Show' })).getByRole('button', { name: 'Credit notes' }))
    await waitFor(() => expect(api.listIncoming).toHaveBeenLastCalledWith('t', { kind: 'credit_note', q: undefined }))
  })

  it('saves the invoice it corrects only on a credit note', () => {
    expect(toInput(credit()).corrects_reference).toBe('FAC FRA1/4685')
  })
})
