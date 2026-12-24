// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'
import type { IncomingReading } from '../types'
import { CodedApiError } from '../../api/codedApiError'

vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../fx/hooks/useShopCurrencies', () => ({ useShopCurrencies: () => ['EUR'] }))
vi.mock('../api', () => ({
  getIncoming: vi.fn(), updateIncoming: vi.fn(), bookIncoming: vi.fn(), reopenIncoming: vi.fn(), deleteIncoming: vi.fn(),
  listIncomingDuplicates: vi.fn(), listIncomingDocumentDuplicates: vi.fn(async () => []), mergeIncomingDocuments: vi.fn(), fetchIncomingThumbnail: vi.fn(async () => null), addIncomingFile: vi.fn(), deleteIncomingFile: vi.fn(), fetchIncomingFile: vi.fn(),
  recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn(), readIncomingAgain: vi.fn(), supplierFromReading: vi.fn(), supplierHints: vi.fn(), supplierSuggestions: vi.fn(async () => []),
}))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(), listLedgerAccounts: vi.fn(), getLineUsage: vi.fn(), createVatCode: vi.fn() }))
vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(), getSupplier: vi.fn() }))
import * as api from '../api'
import * as bookkeeping from '../../bookkeeping/api'
import * as suppliers from '../../suppliers/api'
import { IncomingDocumentPage } from '../IncomingDocumentPage'

const reading = (over: Partial<IncomingReading> = {}): IncomingReading => ({
  status: 'done', source: 'ocr', error_code: '', marks: {}, origins: {}, line_origins: [], touched: [], supplier: {}, ai_reads: 0, ai_reads_max: 3, ...over,
})

const empty = (r: IncomingReading) => incomingDoc({ supplier_id: null, supplier_name: '', reference: '', document_date: null, due_date: null, lines: [], reading: r })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDuplicates).mockResolvedValue([])
  vi.mocked(api.fetchIncomingFile).mockResolvedValue({ blob: new Blob(['%PDF'], { type: 'application/pdf' }), name: null })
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

  it('says how often the AI read the document, and past the cap reads again with the rules only', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ source: 'ai', ai_reads: 1 }) }))
    const { unmount } = page()
    expect(await screen.findByText('AI reading used 1 of 3 for this document')).toBeInTheDocument()
    expect(screen.getByTestId('incoming-read-again')).toBeEnabled()
    unmount()

    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ source: 'ai', ai_reads: 3 }) }))
    vi.mocked(api.readIncomingAgain).mockResolvedValue(reading({ status: 'pending', ai_reads: 3 }))
    page()
    const note = 'AI reading used 3 of 3 for this document — reading again uses the rules only'
    expect(await screen.findByText(note)).toBeInTheDocument()
    const again = screen.getByTestId('incoming-read-again')
    expect(again).toBeEnabled()
    expect(again).toHaveAccessibleDescription(note)
    await userEvent.click(again)
    await waitFor(() => expect(api.readIncomingAgain).toHaveBeenCalledWith('t', 'doc-1'))
  })

  it('says nothing of AI reads when the AI never read the document', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading() }))
    page()
    expect(await screen.findByTestId('incoming-read-again')).toBeEnabled()
    expect(screen.queryByText(/AI reading used/)).not.toBeInTheDocument()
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

  it('suggests the supplier here of the same name and uses it only when picked', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(empty(reading({ supplier: { name: 'Harbour Paper B.V.', vat_number: 'NL123456782B01' } })))
    vi.mocked(api.supplierSuggestions).mockResolvedValue([{ id: 'sup-po', name: 'Harbour Paper' }])
    vi.mocked(api.supplierFromReading).mockResolvedValue(incomingDoc({ supplier_id: 'sup-po', reading: reading() }))
    page()

    const suggestion = await screen.findByTestId('incoming-reading-suggestion')
    expect(api.supplierSuggestions).toHaveBeenCalledWith('t', 'doc-1')
    expect(suggestion).toHaveTextContent('Same name as existing supplier Harbour Paper. Use it?')
    expect(within(suggestion).getByRole('link', { name: 'Harbour Paper' })).toHaveAttribute('href', '/suppliers/sup-po')
    expect(api.supplierFromReading).not.toHaveBeenCalled()
    // Making a new one stays the default, beside it.
    expect(screen.getByRole('button', { name: 'Make supplier' })).toBeInTheDocument()

    await userEvent.click(within(suggestion).getByRole('button', { name: 'Use Harbour Paper' }))
    expect(api.supplierFromReading).toHaveBeenCalledWith('t', 'doc-1', 'sup-po')
    await waitFor(() => expect(screen.queryByTestId('incoming-reading-sender')).not.toBeInTheDocument())
  })

  it('makes a new supplier when the suggestion is passed over', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(empty(reading({ supplier: { name: 'Harbour Paper B.V.' } })))
    vi.mocked(api.supplierSuggestions).mockResolvedValue([{ id: 'sup-po', name: 'Harbour Paper' }])
    vi.mocked(api.supplierFromReading).mockResolvedValue(incomingDoc({ supplier_id: 'sup-new', reading: reading() }))
    page()

    await screen.findByTestId('incoming-reading-suggestion')
    await userEvent.click(screen.getByRole('button', { name: 'Make supplier' }))
    expect(api.supplierFromReading).toHaveBeenCalledWith('t', 'doc-1')
  })

  it('shows why a suggested supplier could not be used', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(empty(reading({ supplier: { name: 'Harbour Paper B.V.' } })))
    vi.mocked(api.supplierSuggestions).mockResolvedValue([{ id: 'sup-po', name: 'Harbour Paper' }])
    vi.mocked(api.supplierFromReading).mockRejectedValue(new CodedApiError('INCOMING_SUPPLIER_NOT_SUGGESTED', 'x'))
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Use Harbour Paper' }))
    expect(await screen.findByText('That supplier is not one suggested for the sender on the file. Pick a suggestion or make a new supplier.')).toBeInTheDocument()
  })

  it('asks for no suggestion once the draft has a supplier', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ supplier: { name: 'Harbour Paper B.V.' } }) }))
    page()
    await screen.findByLabelText("Supplier's number")
    expect(api.supplierSuggestions).not.toHaveBeenCalled()
  })

  it('shows the lines it read as read, not in the editor the empty draft opened with', async () => {
    vi.mocked(api.getIncoming)
      .mockResolvedValueOnce(empty(reading({ status: 'pending' })))
      .mockResolvedValue(incomingDoc({ reading: reading() }))
    page()

    expect(await screen.findByTestId('incoming-lines-editor')).toBeInTheDocument()
    const details = await screen.findByTestId('incoming-details', {}, { timeout: 4000 })
    expect(details).toHaveTextContent('Paper')
    expect(screen.queryByTestId('incoming-lines-editor')).not.toBeInTheDocument()
  })

  it('warns when the lines do not add up to the total on the file', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ read_total_minor: 9999 }) }))
    page()
    expect(await screen.findByTestId('incoming-reading-total')).toHaveTextContent('€99.99')
  })

  it('fills empty categories and the due date from the supplier picked', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ supplier_id: null, due_date: null,
      lines: [{ id: 'l1', description: 'Diesel 40 L', quantity_milli: 1000, unit_price_minor: 5000, unit_price: '50.00', vat_code_id: null, vat_rate_basis_points: 0, ledger_account_id: null, amount_minor: 5000 }] }))
    vi.mocked(api.updateIncoming).mockImplementation(async () => incomingDoc())
    vi.mocked(api.supplierHints).mockResolvedValue({ payment_term_days: 30, lines: [{ description_key: 'diesel', ledger_account_id: 'acc-fuel', vat_code_id: 'p21' }] })
    page()

    await userEvent.click(await screen.findByRole('combobox', { name: 'Supplier' }))
    await userEvent.click(screen.getByRole('option', { name: 'Beispiel GmbH' }))

    await waitFor(() => expect(screen.getByLabelText('Due date')).toHaveValue('2026-03-31'))
    expect(api.supplierHints).toHaveBeenCalledWith('t', 'sup-1', 'purchase_invoice')
    expect(document.querySelectorAll('[data-mark="memory"]').length).toBe(2)
  })

  const by = (over = {}) => ({ source: 'ocr' as const, reason: '' as const, matched: [], words: [], ...over })

  it('says next to each field where its value came from and why', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({
      source: 'ai',
      marks: { kind: 'read', supplier: 'read', reference: 'unsure', document_date: 'read', due_date: 'memory', prices_include_tax: 'read' },
      origins: {
        kind: by({ reason: 'words', words: ['Kassabon', 'Pin'] }), supplier: by({ reason: 'supplier_match', matched: ['vat_number', 'zipcode'] }),
        reference: by(), document_date: by({ source: 'ai' }), due_date: by({ source: '', reason: 'payment_term' }), prices_include_tax: by({ reason: 'totals' }),
      },
      supplier: { vat_number: 'NL001234560B01', zipcode: '1234 AB' },
    }) }))
    page()

    expect(await screen.findByRole('img', { name: "Found by VAT number 'NL001234560B01' and postcode '1234 AB'." })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: "We told the type by words in the attachment: 'Kassabon' and 'Pin'." })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Read from the attachment (scan), but not sure: check it.' })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Filled in from the attachment (read by the AI connection).' })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: "Filled in from this supplier's payment term." })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: 'Told by the amounts: what the lines add up to.' })).toBeInTheDocument()
    expect(screen.getByText('Filled in 6 fields from the scan and AI connection.')).toBeInTheDocument()
    expect(screen.getByLabelText('Date')).toHaveValue('2026-03-01')
  })

  it('marks the lines the AI read and links what came from an earlier document', async () => {
    const l = incomingDoc().lines[0]
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({
      lines: [{ ...l, ledger_account_id: 'acc-fuel' }, { ...l, id: 'l2', description: 'Ink', ledger_account_id: 'acc-fuel' }],
      reading: reading({ marks: { lines: 'unsure', line_categories: 'memory' }, line_origins: [
        { source: 'ai', category: 'earlier', vat: '', document_id: 'doc-0' }, { source: 'ai', category: 'supplier', vat: '' },
      ] }),
    }))
    vi.mocked(api.updateIncoming).mockImplementation(async () => incomingDoc())
    page()

    const byAI = 'Read from the attachment (read by the AI connection), but not sure: check it.'
    expect(await screen.findAllByRole('img', { name: byAI })).toHaveLength(2)
    expect(screen.getByRole('link', { name: 'Filled in from an earlier document of this supplier.' })).toHaveAttribute('href', '/incoming/doc-0')
    expect(screen.getByRole('img', { name: "Filled in with this supplier's default category." })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Change lines' }))
    await userEvent.type(screen.getByLabelText('Description 1'), 'X')
    expect(screen.getAllByRole('img', { name: byAI })).toHaveLength(1)
    expect(screen.queryByRole('link', { name: 'Filled in from an earlier document of this supplier.' })).not.toBeInTheDocument()
  })

  it('shows an older reading without its details', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ marks: { reference: 'read', lines: 'read' } }) }))
    page()
    expect(await screen.findAllByRole('img', { name: 'Filled in from the attachment.' })).toHaveLength(2)
    expect(screen.getByTestId('incoming-lines-marks')).toHaveTextContent('Lines')
  })
})
