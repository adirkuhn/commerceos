// @vitest-environment jsdom
import { CodedApiError } from '../../api/codedApiError'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'

vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../fx/hooks/useShopCurrencies', () => ({ useShopCurrencies: () => ['EUR', 'USD'] }))
vi.mock('../api', () => ({
  getIncoming: vi.fn(), updateIncoming: vi.fn(), bookIncoming: vi.fn(), setIncomingExchangeRate: vi.fn(), reopenIncoming: vi.fn(), deleteIncoming: vi.fn(),
  listIncomingDuplicates: vi.fn(), listIncomingDocumentDuplicates: vi.fn(async () => []), mergeIncomingDocuments: vi.fn(), fetchIncomingThumbnail: vi.fn(async () => null), addIncomingFile: vi.fn(), deleteIncomingFile: vi.fn(), fetchIncomingFile: vi.fn(),
  recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn(), readIncomingAgain: vi.fn(), supplierFromReading: vi.fn(), supplierHints: vi.fn(), supplierSuggestions: vi.fn(async () => []),
  listIncomingDeliveries: vi.fn(async () => []), setIncomingDelivery: vi.fn(),
}))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(), listLedgerAccounts: vi.fn(), getLineUsage: vi.fn(), createVatCode: vi.fn() }))
vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(), getSupplier: vi.fn() }))
vi.mock('../../bank/api', async orig => ({ ...(await orig<typeof import('../../bank/api')>()), listPayables: vi.fn(async () => []) }))
vi.mock('../../journal/api', () => ({ listEntries: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })) }))
import * as api from '../api'
import * as bookkeeping from '../../bookkeeping/api'
import * as suppliers from '../../suppliers/api'
import { IncomingDocumentPage } from '../IncomingDocumentPage'

const code = (id: string, kind: 'sales' | 'purchase', rate: number) => ({ id, key: '', name: `${rate / 100}% ${kind}`, kind, rate_basis_points: rate, boxes: [], active: true, position: 0, is_default: false })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDuplicates).mockResolvedValue([])
  vi.mocked(api.fetchIncomingFile).mockResolvedValue({ blob: new Blob(['%PDF'], { type: 'application/pdf' }), name: null })
  vi.mocked(bookkeeping.listVatCodes).mockResolvedValue([code('p21', 'purchase', 2100), code('s21', 'sales', 2100)])
  vi.mocked(bookkeeping.listLedgerAccounts).mockResolvedValue([
    { id: 'acc-cost', code: '4100', name: 'Office', type: 'expenses', taxonomy: '', role: '', archived: false },
    { id: 'acc-rev', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  ])
  vi.mocked(suppliers.listSuppliers).mockResolvedValue([])
  globalThis.URL.createObjectURL = vi.fn(() => 'blob:x')
  globalThis.URL.revokeObjectURL = vi.fn()
})

function page() {
  return renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={vi.fn()} />, '/incoming/doc-1')
}

describe('IncomingDocumentPage', () => {
  it('saves a draft as it is typed in, with totals worked out on the page', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc())
    vi.mocked(api.updateIncoming).mockImplementation(async (_t, _id, input) => incomingDoc({ reference: input.reference }))
    page()

    const ref = await screen.findByLabelText("Supplier's number")
    await userEvent.clear(ref)
    await userEvent.type(ref, 'F-18')
    await userEvent.click(screen.getByRole('button', { name: 'Change lines' }))
    await userEvent.clear(screen.getByLabelText('Price 1'))
    await userEvent.type(screen.getByLabelText('Price 1'), '20')

    expect(screen.getByTestId('incoming-gross')).toHaveTextContent('€48.40')
    await waitFor(() => expect(api.updateIncoming).toHaveBeenCalled(), { timeout: 2000 })
    const input = vi.mocked(api.updateIncoming).mock.calls[vi.mocked(api.updateIncoming).mock.calls.length - 1][2]
    expect(input.reference).toBe('F-18')
    expect(input.lines[0]).toMatchObject({ quantity_milli: 2000, unit_price_minor: 2000, vat_code_id: 'p21' })
    expect(await screen.findByText('Saved')).toBeInTheDocument()
  })

  it('offers only cost categories', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc())
    page()
    await userEvent.click(await screen.findByRole('button', { name: 'Change lines' }))
    await userEvent.click(await screen.findByRole('combobox', { name: 'Category 1' }))
    expect(screen.getByRole('option', { name: '4100 Office' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: '8000 Sales' })).not.toBeInTheDocument()
  })

  const withCategory = () => incomingDoc({ lines: incomingDoc().lines.map(l => ({ ...l, ledger_account_id: 'acc-cost' })) })

  it('shows the lines as they read and opens them to change on a click', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(withCategory())
    page()
    const details = await screen.findByTestId('incoming-details')
    await waitFor(() => expect(details).toHaveTextContent('Office'))
    expect(screen.queryByLabelText('Price 1')).not.toBeInTheDocument()

    await userEvent.click(details)
    expect(screen.getByLabelText('Price 1')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(screen.queryByLabelText('Price 1')).not.toBeInTheDocument()
  })

  it('picks the currency from the shop’s currencies', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ lines: [] }))
    vi.mocked(api.updateIncoming).mockImplementation(async (_t, _id, input) => incomingDoc({ lines: [], currency: input.currency }))
    page()
    const select = await screen.findByLabelText('Currency')
    expect([...(select as HTMLSelectElement).options].map(o => o.value)).toEqual(['EUR', 'USD'])
    await userEvent.selectOptions(select, 'USD')
    await waitFor(() => expect(api.updateIncoming).toHaveBeenCalled())
    const input = vi.mocked(api.updateIncoming).mock.calls[vi.mocked(api.updateIncoming).mock.calls.length - 1][2]
    expect(input.currency).toBe('USD')
  })

  it('keeps a document’s currency the shop has no rate for among the choices', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ lines: [], currency: 'GBP' }))
    page()
    const select = await screen.findByLabelText('Currency')
    expect([...(select as HTMLSelectElement).options].map(o => o.value)).toEqual(['EUR', 'GBP', 'USD'])
    expect(select).toHaveValue('GBP')
  })

  it('opens a draft without lines with its lines editor', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ lines: [] }))
    page()
    expect(await screen.findByTestId('incoming-lines-editor')).toBeInTheDocument()
  })

  it('reads a draft file again even when it was never read', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ reading: null }))
    vi.mocked(api.readIncomingAgain).mockResolvedValue({ status: 'pending', marks: {}, touched: [], supplier: {}, line_origins: [], origins: {} } as never)
    page()
    await userEvent.click(await screen.findByRole('button', { name: 'Read again' }))
    expect(api.readIncomingAgain).toHaveBeenCalledWith('t', 'doc-1')
  })

  it('shows what a Dutch category means in the reader\'s language', async () => {
    vi.mocked(bookkeeping.listLedgerAccounts).mockResolvedValue([
      { id: 'acc-cost', code: '4100', name: 'Kantoorbenodigdheden', type: 'expenses', taxonomy: 'WBedKanKan', role: '', archived: false },
    ])
    vi.mocked(api.getIncoming).mockResolvedValue(withCategory())
    page()
    await waitFor(() => expect(screen.getByTestId('incoming-details')).toHaveTextContent('Kantoorbenodigdheden'))
    expect(screen.getByTestId('incoming-details')).toHaveTextContent('Office supplies')

    await userEvent.click(screen.getByRole('button', { name: 'Change lines' }))
    expect(screen.getByTestId('incoming-category-hint')).toHaveTextContent('Office supplies')
    await userEvent.click(screen.getByRole('combobox', { name: 'Category 1' }))
    await userEvent.type(screen.getByRole('searchbox', { name: 'Find a category' }), 'office')
    expect(screen.getByRole('option', { name: /4100 Kantoorbenodigdheden/ })).toHaveTextContent('Office supplies')
  })

  it('books, then takes a payment', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc())
    const booked = incomingDoc({ status: 'booked', settlement: { paid_minor: 0, balance_minor: 2420, state: 'open' } })
    vi.mocked(api.bookIncoming).mockResolvedValue(booked)
    vi.mocked(api.recordIncomingPayment).mockResolvedValue({ ...booked, payments: [{ id: 'p1', paid_on: '2026-03-05', amount_minor: 2420, note: '', bank_transaction_id: null, bank_link: '' }], settlement: { paid_minor: 2420, balance_minor: 0, state: 'paid' } })
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Book' }))
    expect(await screen.findByText('Booked documents are fixed. Unbook one to change it.')).toBeInTheDocument()
    expect(screen.getByLabelText("Supplier's number")).toBeDisabled()

    await userEvent.click(screen.getByRole('button', { name: 'Record a payment' }))
    expect(screen.getByLabelText('Amount')).toHaveValue('24.20')
    await userEvent.click(screen.getByRole('button', { name: 'Record' }))
    await waitFor(() => expect(api.recordIncomingPayment).toHaveBeenCalledWith('t', 'doc-1', expect.objectContaining({ amount_minor: 2420 })))
    expect(await screen.findByText('Paid')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Unbook' })).toBeDisabled()
  })

  it('unbooks a booked document, saying its entry is reversed, and shows why when the books refuse', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ status: 'booked' }))
    vi.mocked(api.reopenIncoming).mockRejectedValueOnce(new CodedApiError('INCOMING_UNBOOK_LOCKED', 'locked'))
      .mockResolvedValueOnce(incomingDoc())
    page()

    expect(await screen.findByRole('button', { name: 'Unbook' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: /^Delete (draft|document)$/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Unbook' }))
    let dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Its entry in the books is reversed')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Unbook' }))
    await waitFor(() => expect(api.reopenIncoming).toHaveBeenCalledWith('t', 'doc-1'))
    expect(await screen.findByText(/Book a correction instead/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Unbook' }))
    dialog = await screen.findByRole('alertdialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Unbook' }))
    expect(await screen.findByRole('button', { name: 'Delete draft' })).toBeInTheDocument()
  })

  it('offers no delete for a booked document with payments, and no unbook either', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ status: 'booked',
      payments: [{ id: 'p1', paid_on: '2026-03-05', amount_minor: 2420, note: '', bank_transaction_id: null, bank_link: '' }] }))
    page()
    expect(await screen.findByRole('button', { name: 'Unbook' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: /^Delete (draft|document)$/ })).not.toBeInTheDocument()
  })

  it('books a document in another currency at a rate typed in, or says where to add one', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc({ currency: 'USD', exchange_rate: null, gross_in_shop_currency: null }))
    vi.mocked(api.bookIncoming).mockRejectedValueOnce(new CodedApiError('EXCHANGE_RATE_NOT_FOUND', 'no rate'))
    vi.mocked(api.setIncomingExchangeRate).mockResolvedValue(incomingDoc({ currency: 'USD', exchange_rate: '1.1', gross_in_shop_currency: 2200 }))
    page()

    expect(await screen.findByText('Takes the exchange rate of its date when booked.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Book' }))
    expect(await screen.findByRole('link', { name: /Add one under Settings/ })).toHaveAttribute('href', '/settings/exchange-rates')

    await userEvent.type(screen.getByRole('textbox', { name: 'Exchange rate' }), '1.1')
    await userEvent.click(screen.getByRole('button', { name: 'Save rate' }))
    await waitFor(() => expect(api.setIncomingExchangeRate).toHaveBeenCalledWith('t', 'doc-1', '1.1'))
    expect(await screen.findByText('1 EUR = 1.1 USD')).toBeInTheDocument()
  })

  it('warns of a possible duplicate with a link to it', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(incomingDoc())
    vi.mocked(api.listIncomingDuplicates).mockResolvedValue([{ id: 'doc-0', kind: 'purchase_invoice', status: 'booked', reference: 'F-2026-17', supplier_name: 'Beispiel GmbH', document_date: '2026-03-01', currency: 'EUR', gross_minor: 2420, reasons: ['same_file'] }])
    const onOpen = vi.fn()
    renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={onOpen} />, '/incoming/doc-1')

    const notice = await screen.findByTestId('incoming-duplicates')
    expect(notice).toHaveTextContent('This may be a document you already have')
    await userEvent.click(screen.getByRole('button', { name: /same file/ }))
    expect(onOpen).toHaveBeenCalledWith('doc-0')
  })
})
