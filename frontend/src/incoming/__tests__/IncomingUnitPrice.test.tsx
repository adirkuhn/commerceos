// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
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

const receipt = () => incomingDoc({ kind: 'receipt', supplier_id: null, supplier_name: undefined, prices_include_tax: true })

function page() {
  return renderAt(<IncomingDocumentPage token="t" id="doc-1" onBack={vi.fn()} onOpen={vi.fn()} />, '/incoming/doc-1')
}

describe('IncomingDocumentPage: a unit price with 3 or 4 decimals', () => {
  it('adds up 40.25 x 1.879 incl. 21% VAT as the receipt and saves the exact price', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(receipt())
    vi.mocked(api.updateIncoming).mockImplementation(async () => receipt())
    page()

    await userEvent.click(await screen.findByRole('button', { name: 'Change lines' }))
    await userEvent.clear(screen.getByLabelText('Qty 1'))
    await userEvent.type(screen.getByLabelText('Qty 1'), '40.25')
    await userEvent.clear(screen.getByLabelText('Price 1'))
    await userEvent.type(screen.getByLabelText('Price 1'), '1,879')

    expect(screen.getByLabelText('Price 1')).not.toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByTestId('incoming-gross')).toHaveTextContent('€75.63')
    expect(screen.getByTestId('incoming-vat-2100')).toHaveTextContent('€13.13')
    expect(screen.getByTestId('incoming-net')).toHaveTextContent('€62.50')
    await waitFor(() => expect(api.updateIncoming).toHaveBeenCalled(), { timeout: 2000 })
    const calls = vi.mocked(api.updateIncoming).mock.calls
    expect(calls[calls.length - 1][2].lines[0]).toMatchObject({ quantity_milli: 40250, unit_price_minor: 188, unit_price: '1.879' })
  })

  it('shows a saved exact price as typed', async () => {
    const d = receipt()
    vi.mocked(api.getIncoming).mockResolvedValue({ ...d, lines: [{ ...d.lines[0], quantity_milli: 40250, unit_price_minor: 188, unit_price: '1.879', amount_minor: 7563 }] })
    page()
    await userEvent.click(await screen.findByRole('button', { name: 'Change lines' }))
    expect(screen.getByLabelText('Price 1')).toHaveValue('1.879')
  })

  it('marks a price with more than 4 decimals and does not save it', async () => {
    vi.mocked(api.getIncoming).mockResolvedValue(receipt())
    page()
    await userEvent.click(await screen.findByRole('button', { name: 'Change lines' }))
    await userEvent.clear(screen.getByLabelText('Price 1'))
    await userEvent.type(screen.getByLabelText('Price 1'), '1.87999')
    expect(screen.getByLabelText('Price 1')).toHaveAttribute('aria-invalid', 'true')
    await new Promise(r => setTimeout(r, 1200))
    expect(api.updateIncoming).not.toHaveBeenCalled()
  })
})
