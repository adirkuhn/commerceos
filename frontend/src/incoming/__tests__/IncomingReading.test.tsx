// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'
import type { IncomingReading } from '../types'

vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../api', () => ({
  getIncoming: vi.fn(), updateIncoming: vi.fn(), bookIncoming: vi.fn(), reopenIncoming: vi.fn(), deleteIncoming: vi.fn(),
  listIncomingDuplicates: vi.fn(), addIncomingFile: vi.fn(), deleteIncomingFile: vi.fn(), fetchIncomingFile: vi.fn(),
  recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn(), readIncomingAgain: vi.fn(), supplierFromReading: vi.fn(), supplierHints: vi.fn(),
}))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(), listLedgerAccounts: vi.fn(), getLineUsage: vi.fn(), createVatCode: vi.fn() }))
vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(), getSupplier: vi.fn() }))
import * as api from '../api'
import * as bookkeeping from '../../bookkeeping/api'
import * as suppliers from '../../suppliers/api'
import { IncomingDocumentPage } from '../IncomingDocumentPage'

const reading = (over: Partial<IncomingReading> = {}): IncomingReading => ({
  status: 'done', source: 'ocr', error_code: '', marks: {}, touched: [], supplier: {}, ...over,
})

const empty = (r: IncomingReading) => incomingDoc({ supplier_id: null, supplier_name: '', reference: '', document_date: null, due_date: null, lines: [], reading: r })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDuplicates).mockResolvedValue([])
  vi.mocked(api.fetchIncomingFile).mockResolvedValue(new Blob(['%PDF'], { type: 'application/pdf' }))
  vi.mocked(bookkeeping.listVatCodes).mockResolvedValue([{ id: 'p21', key: '', name: '21%', kind: 'purchase', rate_basis_points: 2100, boxes: [], active: true, position: 0, is_default: false }])
  vi.mocked(bookkeeping.listLedgerAccounts).mockResolvedValue([{ id: 'acc-fuel', code: '4200', name: 'Fuel', type: 'expenses', taxonomy: '', role: '', archived: false }])
  vi.mocked(suppliers.listSuppliers).mockResolvedValue([
    { id: 'sup-1', tenant_id: 't', name: 'Beispiel GmbH', email: '', phone: '', country: 'DE', status: 'active', notes: '', created_at: '', updated_at: '' },
  ])
  globalThis.URL.createObjectURL = vi.fn(() => 'blob:x')
  globalThis.URL.revokeObjectURL = vi.fn()
})

function page() {
  return renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={vi.fn()} />, '/incoming/doc-1')
}

describe('reading a document', () => {
  it('shows it is reading, then fills the form in, keeping what the user typed', async () => {
    vi.mocked(api.getIncoming)
      .mockResolvedValueOnce(empty(reading({ status: 'pending' })))
      .mockResolvedValue(incomingDoc({ reference: 'F-17', notes: '', reading: reading({ marks: { reference: 'read', document_date: 'unsure', supplier: 'read' } }) }))
    vi.mocked(api.updateIncoming).mockImplementation(async (_t, _id, input) => empty(reading({ status: 'pending' })) && { ...empty(reading({ status: 'pending' })), notes: input.notes })
    page()

    expect(await screen.findByText('Reading the file…')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Notes'), 'mine')

    expect(await screen.findByText('Filled in 3 fields from the scan.', {}, { timeout: 4000 })).toBeInTheDocument()
    expect(screen.getByLabelText("Supplier's number")).toHaveValue('F-17')
    expect(screen.getByLabelText('Notes')).toHaveValue('mine')
    expect(document.querySelectorAll('[data-mark="read"]').length).toBeGreaterThanOrEqual(2)
    expect(document.querySelector('[data-mark="unsure"]')).not.toBeNull()
  })

  it('drops a field mark once the user changes the field', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ marks: { reference: 'unsure' } }) }))
    vi.mocked(api.updateIncoming).mockImplementation(async () => incomingDoc())
    page()
    await screen.findByLabelText("Supplier's number")
    expect(document.querySelector('[data-mark="unsure"]')).not.toBeNull()
    await userEvent.type(screen.getByLabelText("Supplier's number"), 'X')
    expect(document.querySelector('[data-mark="unsure"]')).toBeNull()
  })

  it('says why a file could not be read and reads it again', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ status: 'unreadable', error_code: 'NEEDS_OCR' }) }))
    vi.mocked(api.readIncomingAgain).mockResolvedValue(reading({ status: 'pending' }))
    page()

    expect(await screen.findByText('This is a scan or photo; reading it needs the OCR service.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Read again' }))
    expect(api.readIncomingAgain).toHaveBeenCalledWith('t', 'doc-1')
    expect(await screen.findByText('Reading the file…')).toBeInTheDocument()
  })

  it('offers to make a supplier of the sender it read', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(empty(reading({ supplier: { name: 'Voorbeeld B.V.', iban: 'NL91ABNA0417164300' } })))
    vi.mocked(api.supplierFromReading).mockResolvedValue(incomingDoc({ supplier_id: 'sup-new', reading: reading() }))
    page()

    const sender = await screen.findByTestId('incoming-reading-sender')
    expect(sender).toHaveTextContent('Voorbeeld B.V.')
    expect(sender).toHaveTextContent('NL91ABNA0417164300')
    await userEvent.click(screen.getByRole('button', { name: 'Make supplier' }))
    expect(api.supplierFromReading).toHaveBeenCalledWith('t', 'doc-1')
    await waitFor(() => expect(screen.queryByTestId('incoming-reading-sender')).not.toBeInTheDocument())
  })

  it('warns when the lines do not add up to the total on the file', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ read_total_minor: 9999 }) }))
    page()
    expect(await screen.findByTestId('incoming-reading-total')).toHaveTextContent('€99.99')
  })

  it('fills empty categories and the due date from the supplier picked', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ supplier_id: null, due_date: null,
      lines: [{ id: 'l1', description: 'Diesel 40 L', quantity_milli: 1000, unit_price_minor: 5000, vat_code_id: null, vat_rate_basis_points: 0, ledger_account_id: null, amount_minor: 5000 }] }))
    vi.mocked(api.updateIncoming).mockImplementation(async () => incomingDoc())
    vi.mocked(api.supplierHints).mockResolvedValue({ payment_term_days: 30, lines: [{ description_key: 'diesel', ledger_account_id: 'acc-fuel', vat_code_id: 'p21' }] })
    page()

    await userEvent.click(await screen.findByRole('combobox', { name: 'Supplier' }))
    await userEvent.click(screen.getByRole('option', { name: 'Beispiel GmbH' }))

    await waitFor(() => expect(screen.getByLabelText('Due date')).toHaveValue('2026-03-31'))
    expect(api.supplierHints).toHaveBeenCalledWith('t', 'sup-1', 'purchase_invoice')
    expect(document.querySelectorAll('[data-mark="memory"]').length).toBe(2)
  })
})
