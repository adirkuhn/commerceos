// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { bankAccount, bankTransaction } from './fixtures'

vi.mock('../api', () => ({
  listAccounts: vi.fn(), listPayables: vi.fn(), listBatches: vi.fn(), checkBatch: vi.fn(), createBatch: vi.fn(),
  deleteBatch: vi.fn(), exportBatch: vi.fn(), matchBatch: vi.fn(), getRevolutPayOptions: vi.fn(), sendBatchToRevolut: vi.fn(),
  getMatches: vi.fn(), getSuggestions: vi.fn(), linkTransaction: vi.fn(), unlinkPayment: vi.fn(), unlinkAllocation: vi.fn(),
  getPayout: vi.fn(), createTransaction: vi.fn(),
}))
vi.mock('../../newsletter/download', () => ({ downloadBlob: vi.fn() }))
vi.mock('../../bookkeeping/api', () => ({ listLedgerAccounts: vi.fn(() => Promise.resolve([])) }))
vi.mock('../../invoices/api', () => ({ listInvoices: vi.fn(() => Promise.resolve([])) }))
vi.mock('../../incoming/api', () => ({ listIncoming: vi.fn(() => Promise.resolve([])) }))
import * as api from '../api'
import { downloadBlob } from '../../newsletter/download'
import { CodedApiError } from '../../api/codedApiError'
import { SupplierPayments } from '../SupplierPayments'
import { MatchPanel } from '../MatchPanel'
import type { Payee, PaymentBatch, Suggestions } from '../types'

function payee(over: Partial<Payee> = {}): Payee {
  return {
    document_id: 'doc-1', reference: 'INV-1', supplier_name: 'Beispiel GmbH', iban: 'NL20INGB0001234567', bic: '', open_minor: 6050,
    currency: 'EUR', due_date: '2026-12-10', in_open_batch: false, open_batch: null, problem: '', ...over,
  }
}

function batch(over: Partial<PaymentBatch> = {}): PaymentBatch {
  return {
    id: 'b-1', account_id: 'acc-1', method: 'sepa_file', execution_date: '2026-12-05', status: 'exported', exported_at: '2026-12-04T09:00:00Z',
    total_minor: 9050, open_minor: 9050, created_at: '2026-12-04T09:00:00Z',
    items: [
      { id: 'i-1', document_id: 'doc-1', amount_minor: 6050, paid_minor: 0, creditor_name: 'Beispiel GmbH', creditor_iban: 'NL20INGB0001234567', creditor_bic: '', remittance: 'INV-1', creditor_reference: '' },
      { id: 'i-2', document_id: 'doc-2', amount_minor: 3000, paid_minor: 0, creditor_name: 'Beispiel GmbH', creditor_iban: 'NL20INGB0001234567', creditor_bic: '', remittance: '', creditor_reference: 'RF18539007547034' },
    ],
    ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
  vi.mocked(api.listBatches).mockResolvedValue([])
  vi.mocked(api.getRevolutPayOptions).mockResolvedValue({ offered: false, default_account_id: '', account_ids: [] })
})

describe('SupplierPayments through Revolut', () => {
  const revolutAccount = bankAccount({ id: 'acc-rev', name: 'Revolut EUR', iban: '' })

  it('puts picked documents in a Revolut payment draft from the default account', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount(), revolutAccount])
    vi.mocked(api.getRevolutPayOptions).mockResolvedValue({ offered: true, default_account_id: 'acc-rev', account_ids: ['acc-rev'] })
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    vi.mocked(api.checkBatch).mockResolvedValue([])
    vi.mocked(api.createBatch).mockResolvedValue(batch({ method: 'revolut_draft' }))
    renderAt(<SupplierPayments token="t" pick={['doc-1']} onBack={vi.fn()} />, '/bank/payments')

    const dialog = await screen.findByRole('dialog', { name: 'New payment batch' })
    await userEvent.click(await within(dialog).findByRole('radio', { name: 'Revolut payment draft' }))
    const account = within(dialog).getByLabelText('Pay from')
    expect(account).toHaveValue('acc-rev')
    expect(within(account).getAllByRole('option')).toHaveLength(1)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Put in Revolut' }))

    await waitFor(() => expect(api.createBatch).toHaveBeenCalledWith('t', expect.objectContaining({ method: 'revolut_draft', account_id: 'acc-rev' })))
    expect(api.checkBatch).toHaveBeenCalledWith('t', expect.objectContaining({ method: 'revolut_draft' }))
  })

  it('names the supplier Revolut refused, and keeps the dialog open', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([revolutAccount])
    vi.mocked(api.getRevolutPayOptions).mockResolvedValue({ offered: true, default_account_id: 'acc-rev', account_ids: ['acc-rev'] })
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    vi.mocked(api.checkBatch).mockResolvedValue([])
    vi.mocked(api.createBatch).mockRejectedValue(new CodedApiError('BANK_BATCH_REVOLUT_COUNTERPARTY', 'refused', 'Beispiel GmbH'))
    renderAt(<SupplierPayments token="t" pick={['doc-1']} onBack={vi.fn()} />, '/bank/payments')

    const dialog = await screen.findByRole('dialog')
    await userEvent.click(await within(dialog).findByRole('radio', { name: 'Revolut payment draft' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Put in Revolut' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent("Revolut refused a supplier as a counterparty. Check the supplier's name, IBAN and BIC. (Beispiel GmbH)")
  })

  it('offers no Revolut draft when the shop does not pay through Revolut', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    renderAt(<SupplierPayments token="t" pick={['doc-1']} onBack={vi.fn()} />, '/bank/payments')
    const dialog = await screen.findByRole('dialog')
    await waitFor(() => expect(api.getRevolutPayOptions).toHaveBeenCalled())
    expect(within(dialog).queryByRole('radio')).not.toBeInTheDocument()
  })

  it('shows a Revolut batch as waiting in Revolut, without a file, and sends an unconfirmed one again', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee({ in_open_batch: true, problem: 'BANK_BATCH_IN_OTHER_BATCH',
      open_batch: { batch_id: 'b-1', method: 'revolut_draft', execution_date: '2026-12-05', sent: true } })])
    vi.mocked(api.listBatches).mockResolvedValue([
      batch({ method: 'revolut_draft' }),
      batch({ id: 'b-2', method: 'revolut_draft', status: 'draft', exported_at: null, execution_date: '2026-12-06' }),
    ])
    vi.mocked(api.sendBatchToRevolut).mockResolvedValue(batch({ id: 'b-2', method: 'revolut_draft' }))
    renderAt(<SupplierPayments token="t" onBack={vi.fn()} />, '/bank/payments')

    expect(await screen.findByText('In Revolut draft')).toBeInTheDocument()
    expect(screen.getByText('Not in Revolut yet')).toBeInTheDocument()
    expect(screen.getByText(/^In a Revolut payment draft for/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Download file' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Send to Revolut again' }))
    await waitFor(() => expect(api.sendBatchToRevolut).toHaveBeenCalledWith('t', 'b-2'))
  })
})

describe('SupplierPayments', () => {
  it('pays picked documents in a batch from a bank account', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee(), payee({ document_id: 'doc-2', reference: 'INV-2', open_minor: 3000 }),
      payee({ document_id: 'doc-3', reference: 'INV-3', iban: '', problem: 'BANK_BATCH_SUPPLIER_IBAN' })])
    vi.mocked(api.checkBatch).mockResolvedValue([])
    vi.mocked(api.createBatch).mockResolvedValue(batch())
    renderAt(<SupplierPayments token="t" onBack={vi.fn()} />, '/bank/payments')

    expect(await screen.findByText('The supplier has no valid IBAN. Add it to the supplier first.')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Select INV-3' })).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select INV-1' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select INV-2' }))
    await userEvent.click(screen.getByRole('button', { name: 'Pay 2 documents' }))

    const dialog = screen.getByRole('dialog', { name: 'New payment batch' })
    const amount = within(dialog).getByLabelText('Amount for INV-2')
    await userEvent.clear(amount)
    await userEvent.type(amount, '20,00')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Make batch' }))

    await waitFor(() => expect(api.createBatch).toHaveBeenCalledWith('t', expect.objectContaining({
      account_id: 'acc-1',
      items: [{ document_id: 'doc-1', amount_minor: 6050 }, { document_id: 'doc-2', amount_minor: 2000 }],
    })))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('shows why a document cannot be paid before making the batch', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    vi.mocked(api.checkBatch).mockResolvedValue([{ document_id: 'doc-1', code: 'BANK_BATCH_IN_OTHER_BATCH', message: '' }])
    renderAt(<SupplierPayments token="t" pick={['doc-1']} onBack={vi.fn()} />, '/bank/payments')

    const dialog = await screen.findByRole('dialog', { name: 'New payment batch' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Make batch' }))

    expect(await within(dialog).findByText('This document is already in a payment batch that is not paid yet.')).toBeInTheDocument()
    expect(api.createBatch).not.toHaveBeenCalled()
  })

  it('refuses more than what is open', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    renderAt(<SupplierPayments token="t" pick={['doc-1']} onBack={vi.fn()} />, '/bank/payments')

    const dialog = await screen.findByRole('dialog')
    const amount = within(dialog).getByLabelText('Amount for INV-1')
    await userEvent.clear(amount)
    await userEvent.type(amount, '70')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Make batch' }))

    expect(await within(dialog).findByText('The amount is more than zero and at most what is still to pay.')).toBeInTheDocument()
    expect(api.checkBatch).not.toHaveBeenCalled()
  })

  it('lists batches, downloads the file and deletes an unpaid one', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([])
    vi.mocked(api.listBatches).mockResolvedValue([batch({ status: 'draft', exported_at: null })])
    vi.mocked(api.exportBatch).mockResolvedValue({ blob: new Blob(['<Document/>']), name: 'payments-2026-12-05.xml' })
    vi.mocked(api.deleteBatch).mockResolvedValue()
    renderAt(<SupplierPayments token="t" onBack={vi.fn()} />, '/bank/payments')

    expect(await screen.findByText('Not downloaded')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /Payment batch of/ }))
    expect(screen.getAllByText('RF18539007547034').length).toBeGreaterThan(0)

    await userEvent.click(screen.getByRole('button', { name: 'Download file' }))
    await waitFor(() => expect(downloadBlob).toHaveBeenCalledWith(expect.any(Blob), 'payments-2026-12-05.xml'))

    await userEvent.click(screen.getByRole('button', { name: 'Delete batch' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete batch' }))
    await waitFor(() => expect(api.deleteBatch).toHaveBeenCalledWith('t', 'b-1'))
  })

  it('keeps a batch with matched payments', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([])
    const b = batch({ status: 'done', open_minor: 0 })
    b.items = b.items.map(it => ({ ...it, paid_minor: it.amount_minor }))
    vi.mocked(api.listBatches).mockResolvedValue([b])
    renderAt(<SupplierPayments token="t" onBack={vi.fn()} />, '/bank/payments')

    expect(await screen.findByText('Paid')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete batch' })).toBeDisabled()
  })
})

describe('MatchPanel with batches and refunds', () => {
  const out = bankTransaction({ id: 'tx-9', amount_minor: -9050, description: 'SEPA batch' })
  const none: Suggestions = { documents: [], categories: [], rule: null, providers: [], batches: [] }

  it('matches a whole batch with one debit', async () => {
    vi.mocked(api.getMatches).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    vi.mocked(api.getSuggestions).mockResolvedValue({ ...none, batches: [batch()] })
    vi.mocked(api.matchBatch).mockResolvedValue({ transaction: { ...out, linked_minor: -9050, state: 'matched' }, payments: [], allocations: [] })
    renderAt(<MatchPanel token="t" transactionId="tx-9" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    expect(await screen.findByText(/2 payments still open/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Match whole batch' }))
    await waitFor(() => expect(api.matchBatch).toHaveBeenCalledWith('t', 'tx-9', 'b-1'))
  })

  it('marks a refund and a batch reason', async () => {
    vi.mocked(api.getMatches).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    vi.mocked(api.getSuggestions).mockResolvedValue({
      ...none,
      documents: [
        { kind: 'invoice', id: 'inv-1', number: '2026-0042', reference: '', open_minor: 2500, currency: 'EUR', due_date: null,
          party_name: 'Jan Voorbeeld', score: 55, best: false, reasons: ['number'], refund: true, batch_id: null },
        { kind: 'incoming', id: 'doc-2', number: '', reference: 'INV-2', open_minor: 3000, currency: 'EUR', due_date: null,
          party_name: 'Beispiel GmbH', score: 70, best: false, reasons: ['batch', 'iban'], refund: false, batch_id: 'b-1' },
      ],
    })
    renderAt(<MatchPanel token="t" transactionId="tx-9" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    expect(await screen.findByText('refund')).toBeInTheDocument()
    expect(screen.getByText('in a payment batch')).toBeInTheDocument()
  })
})
