// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'
import type { IncomingReading, LineChoice } from '../types'

vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../fx/hooks/useShopCurrencies', () => ({ useShopCurrencies: () => ['EUR'] }))
vi.mock('../api', () => ({
  getIncoming: vi.fn(), updateIncoming: vi.fn(), bookIncoming: vi.fn(), reopenIncoming: vi.fn(), deleteIncoming: vi.fn(),
  listIncomingDuplicates: vi.fn(), listIncomingDocumentDuplicates: vi.fn(async () => []), mergeIncomingDocuments: vi.fn(), fetchIncomingThumbnail: vi.fn(async () => null), addIncomingFile: vi.fn(), deleteIncomingFile: vi.fn(), fetchIncomingFile: vi.fn(),
  recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn(), readIncomingAgain: vi.fn(), supplierFromReading: vi.fn(), supplierHints: vi.fn(), supplierSuggestions: vi.fn(async () => []),
  chooseReadLines: vi.fn(),
}))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(), listLedgerAccounts: vi.fn(), getLineUsage: vi.fn(), createVatCode: vi.fn() }))
vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(), getSupplier: vi.fn() }))
vi.mock('../../bank/api', async orig => ({ ...(await orig<typeof import('../../bank/api')>()), listPayables: vi.fn(async () => []) }))
vi.mock('../../journal/api', () => ({ listEntries: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })) }))
import * as api from '../api'
import * as bookkeeping from '../../bookkeeping/api'
import * as suppliers from '../../suppliers/api'
import { IncomingDocumentPage } from '../IncomingDocumentPage'

const long = 'Printer paper A4 80 grams, white, 5 reams per box, delivered to the warehouse at the back door '.repeat(3).trim()

const choice: LineChoice = {
  lines: [
    { description: long, quantity_milli: 2000, unit_price_minor: 1210, unit_price: '12.10', vat_code_id: 'p21', vat_rate_basis_points: 2100, ledger_account_id: null, amount_minor: 2420 },
    { description: 'Ink', quantity_milli: 1000, unit_price_minor: 500, unit_price: '5.00', vat_code_id: 'p21', vat_rate_basis_points: 2100, ledger_account_id: null, amount_minor: 500 },
  ],
  prices_include_tax: true,
  totals: { net_minor: 2413, vat_minor: 507, gross_minor: 2920, by_rate: [{ rate_basis_points: 2100, net_minor: 2413, vat_minor: 507 }] },
}

const reading = (over: Partial<IncomingReading> = {}): IncomingReading => ({
  status: 'done', source: 'ocr', error_code: '', marks: {}, origins: {}, line_origins: [], touched: ['lines'], supplier: {}, ai_reads: 0, ai_reads_max: 3, ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDuplicates).mockResolvedValue([])
  vi.mocked(api.fetchIncomingFile).mockResolvedValue({ blob: new Blob(['%PDF'], { type: 'application/pdf' }), name: null })
  vi.mocked(bookkeeping.listVatCodes).mockResolvedValue([{ id: 'p21', key: '', name: '21%', kind: 'purchase', rate_basis_points: 2100, boxes: [], active: true, position: 0, is_default: false }])
  vi.mocked(bookkeeping.listLedgerAccounts).mockResolvedValue([])
  vi.mocked(suppliers.listSuppliers).mockResolvedValue([])
  globalThis.URL.createObjectURL = vi.fn(() => 'blob:x')
  globalThis.URL.revokeObjectURL = vi.fn()
})

function page() {
  return renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={vi.fn()} />, '/incoming/doc-1')
}

describe('choosing between the lines and a new reading', () => {
  it('shows both side by side, with their totals', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ line_choice: choice }) }))
    page()

    const panel = await screen.findByTestId('incoming-line-choice')
    expect(within(panel).getByText('The new reading found other lines')).toBeInTheDocument()
    expect(screen.getByTestId('incoming-reading-choice')).toHaveTextContent('choose below which to keep')
    const mine = within(panel).getByRole('region', { name: 'Your lines' })
    const read = within(panel).getByRole('region', { name: 'New reading' })
    expect(within(mine).getByText('Paper')).toBeInTheDocument()
    expect(within(mine).getByTestId('incoming-line-choice-total')).toHaveTextContent('24.20')
    expect(within(read).getByText('Ink')).toBeInTheDocument()
    expect(within(read).getByTestId('incoming-line-choice-total')).toHaveTextContent('29.20')
    const desc = within(read).getByText(long)
    expect(desc).toHaveClass('line-clamp-2')
    expect(desc).toHaveAttribute('title', long)
  })

  it('takes the new reading', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ line_choice: choice }) }))
    vi.mocked(api.chooseReadLines).mockResolvedValue(incomingDoc({
      lines: [{ id: 'l2', description: 'Ink', quantity_milli: 1000, unit_price_minor: 500, unit_price: '5.00', vat_code_id: 'p21', vat_rate_basis_points: 2100, ledger_account_id: null, amount_minor: 500 }],
      reading: reading({ touched: [] }),
    }))
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Use the new reading' }))

    expect(api.chooseReadLines).toHaveBeenCalledWith('t', 'doc-1', 'reading')
    await waitFor(() => expect(screen.queryByTestId('incoming-line-choice')).not.toBeInTheDocument())
    expect(within(screen.getByTestId('incoming-details')).getByText('Ink')).toBeInTheDocument()
  })

  it('keeps the lines', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ line_choice: choice }) }))
    vi.mocked(api.chooseReadLines).mockResolvedValue(incomingDoc({ reading: reading() }))
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Keep my lines' }))

    expect(api.chooseReadLines).toHaveBeenCalledWith('t', 'doc-1', 'mine')
    await waitFor(() => expect(screen.queryByTestId('incoming-line-choice')).not.toBeInTheDocument())
    expect(within(screen.getByTestId('incoming-details')).getByText('Paper')).toBeInTheDocument()
  })

  it('says why the choice could not be made', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading({ line_choice: choice }) }))
    vi.mocked(api.chooseReadLines).mockRejectedValue(CodedApiError.fromEnvelope({ code: 'INCOMING_NO_LINE_CHOICE', message: 'x' }, 409))
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Keep my lines' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(/no new reading of the lines/i)
  })

  it('is not there without a choice', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: reading() }))
    page()
    await screen.findByTestId('incoming-details')
    expect(screen.queryByTestId('incoming-line-choice')).not.toBeInTheDocument()
  })

  it('is not there on a booked document', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ status: 'booked', reading: reading({ line_choice: choice }) }))
    page()
    await screen.findByTestId('incoming-details')
    expect(screen.queryByTestId('incoming-line-choice')).not.toBeInTheDocument()
  })
})
