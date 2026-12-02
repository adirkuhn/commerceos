// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, within, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import type { PriceListQuery, PriceListRow } from '../../pricelist/types'

vi.mock('../../moneybird/MoneybirdDocumentCard', () => ({ MoneybirdDocumentCard: () => null }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(async () => [
  { id: 'vat-21', key: 'sales_high', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0, is_default: true },
]) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ tenant_id: 't', default_currency: 'EUR', prices_include_tax: true })) }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', address: {} })) }))
vi.mock('../../customers/api', () => ({ getCustomer: vi.fn(async () => ({ id: 'c-1', billing: {} })), listShippingAddresses: vi.fn(async () => []) }))
vi.mock('../../inventory/api', () => ({ listWarehouses: vi.fn(async () => [{ id: 'wh-1', name: 'Amsterdam' }]) }))
vi.mock('../../oms/api', () => ({ listSalesOrders: vi.fn(async () => ({ salesOrders: [], total: 0 })) }))
vi.mock('../../pricelist/api', () => ({ listPriceList: vi.fn(), setAutomaticCostPrice: vi.fn() }))
vi.mock('../../newsletter/download', () => ({ downloadBlob: vi.fn() }))
// The editor saves itself as a draft; these tests are about the sheet.
const saved = (id: string, input: { lines: object[] }) => ({ ...input, id, number: null, reference: null, customer: null,
  lines: input.lines.map(l => ({ product_id: '', sku_id: '', ...l, line_total_minor_units: 0 })), line_count: input.lines.length, total_minor_units: 0, created_at: '', updated_at: '' })
vi.mock('../quotesApi', async importOriginal => ({
  ...await importOriginal<object>(),
  quotePdf: vi.fn(),
  listQuoteSends: vi.fn(async () => []),
  quoteEmail: vi.fn(async () => ({ to: ['jan@example.com'], subject: 'Quote Q-0001 from Example Shop B.V.', body: 'Dear Jan,', language: 'en' })),
  sendQuote: vi.fn(async () => ({ id: 's-1', method: 'email', scheduled_for: null, sent_at: '2026-12-02T10:00:00Z', cancelled_at: null, waiting: false, created_at: '2026-12-02T10:00:00Z' })),
  finaliseQuote: vi.fn(async (_t: string, id: string) => ({ ...saved(id, { lines: [] }), number: 1, reference: 'Q-0001' })),
  deleteQuote: vi.fn(async () => undefined),
  listQuotes: vi.fn(async () => ({ quotes: [], total: 0 })),
  createQuote: vi.fn(async (_t: string, input: { lines: object[] }) => saved('q-new', input)),
  updateQuote: vi.fn(async (_t: string, id: string, input: { lines: object[] }) => saved(id, input)),
}))
vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
import * as api from '../../pricelist/api'
import { downloadBlob } from '../../newsletter/download'
import * as quotesApi from '../quotesApi'
import Quotes from '../../pages/Quotes'

const P1 = '0b0e7e8e-0000-4000-8000-000000000001'
const P2 = '0b0e7e8e-0000-4000-8000-000000000002'

// Prices include 21% VAT: 1210 incl. = 1000 excl.; cost 500, target 50%.
const feijao: PriceListRow = {
  product_id: P1, product_name: 'Feijão', variant_name: '1kg', sku_id: 's-fei', sku_code: 'FEI-1', unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: 1210, sale_price_minor_units: 968, cost_price_minor_units: 500,
  available_quantity: 40, earliest_expiry: '2026-12-01', tax_rate_basis_points: 2100, target_markup_basis_points: 5000,
}
const farofa: PriceListRow = {
  product_id: P2, product_name: 'Farofa', variant_name: '', sku_id: 's-far', sku_code: 'FAR-1', unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: 605, sale_price_minor_units: null, cost_price_minor_units: null,
  available_quantity: 5, earliest_expiry: null, tax_rate_basis_points: 2100, target_markup_basis_points: 5000,
}
const ALL = [feijao, farofa]

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listPriceList).mockImplementation(async (_t: string, q: PriceListQuery) => {
    const rows = q.productIds ? ALL.filter(r => q.productIds!.includes(r.product_id))
      : ALL.filter(r => !q.search || r.product_name.toLowerCase().includes(q.search.toLowerCase()))
    return { rows, total: rows.length, pricesIncludeTax: true }
  })
})

// jsdom's Blob has no arrayBuffer().
function readBytes(blob: Blob): Promise<Uint8Array> {
  return new Promise(resolve => {
    const reader = new FileReader()
    reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer))
    reader.readAsArrayBuffer(blob)
  })
}

let location = ''
function LocationProbe() {
  location = useLocation().search
  return null
}

function renderPage(url: string) {
  return render(<MemoryRouter initialEntries={[url]}><Quotes /><LocationProbe /></MemoryRouter>)
}

describe('quote editor', () => {
  it('draws the quote as a sheet: sender, who it is for, its details, lines and summary; margin and actions beside it', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.2`)

    const sheet = screen.getByRole('article', { name: 'Quote' })
    expect(within(sheet).getByText('Quote for')).toBeInTheDocument()
    expect(within(sheet).getByText('Given when made final')).toBeInTheDocument()
    expect(await within(sheet).findByText('Example Shop B.V.')).toBeInTheDocument()
    expect(within(sheet).getByRole('textbox', { name: 'Reference' })).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Valid until')).toBeInTheDocument()
    expect(within(sheet).getByRole('checkbox', { name: 'Prices include VAT' })).toBeChecked()
    await within(sheet).findByTestId('quote-line-s-fei')
    expect(within(sheet).getByTestId('quote-total')).toHaveTextContent('€19.36')
    const rail = screen.getByRole('complementary')
    expect(within(rail).getByTestId('quote-profit')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Download' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'More' })).toBeInTheDocument()
    expect(within(sheet).queryByTestId('quote-profit')).not.toBeInTheDocument()
  })

  it('shows each line like an invoice line: the VAT rate in its own column beside the price', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.2`)

    const line = await screen.findByTestId('quote-line-s-fei')
    expect(within(line).getByTestId('quote-line-vat-s-fei')).toHaveTextContent('21%')
    const header = screen.getByTestId('lines-header')
    expect(within(header).getByText('VAT')).toBeInTheDocument()
  })

  it('adds a searched product at the discounted price and totals the quote', async () => {
    renderPage('/quotes/new?discount=10')

    fireEvent.change(screen.getByRole('textbox', { name: /search products/i }), { target: { value: 'fei' } })
    fireEvent.click(await screen.findByRole('button', { name: /add feijão FEI-1/i }))

    const line = await screen.findByTestId('quote-line-s-fei')
    // 10% off the 9.68 sale price.
    expect(within(line).getByRole('textbox', { name: 'Unit price FEI-1' })).toHaveValue('8.71')
    expect(within(line).getByText(/^expires/)).toHaveTextContent('2026')

    fireEvent.change(within(line).getByRole('spinbutton', { name: 'Qty FEI-1' }), { target: { value: '100' } })

    await waitFor(() => expect(screen.getByTestId('quote-total')).toHaveTextContent('€871.00'))
    // 8.71 incl. = 7.20 excl. -> 2.20 profit a unit.
    expect(screen.getByTestId('quote-profit')).toHaveTextContent('€220.00')
    expect(location).toContain(`lines=${P1}.s-fei.100`)
  })

  it('reloads the quote from the URL and flags a typed price under the target', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.10.700,${P2}.s-far.8`)

    const line = await screen.findByTestId('quote-line-s-fei')
    expect(api.listPriceList).toHaveBeenCalledWith('tok', expect.objectContaining({ productIds: [P1, P2] }))
    expect(line).toHaveClass('bg-danger/10')
    expect(within(line).getByRole('button', { name: 'Back to the discounted price' })).toBeInTheDocument()

    const farofaLine = screen.getByTestId('quote-line-s-far')
    expect(within(farofaLine).getByText('5 in stock')).toHaveAttribute('title', 'Only 5 available')
    // 10 x 7.00 + 8 x 6.05; profit only from the line with a cost.
    expect(screen.getByTestId('quote-total')).toHaveTextContent('€118.40')
    expect(screen.getByTestId('quote-profit')).toHaveTextContent('*')
  })

  it('typing a price over the discounted one, then resetting it', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.1`)
    const input = await screen.findByRole('textbox', { name: 'Unit price FEI-1' })

    fireEvent.change(input, { target: { value: '11,50' } })
    fireEvent.blur(input)
    await waitFor(() => expect(location).toContain(`${P1}.s-fei.1.1150`))

    fireEvent.click(screen.getByRole('button', { name: 'Back to the discounted price' }))
    await waitFor(() => expect(location).not.toContain('.1150'))
  })

  it('opens the quote PDF in a new tab, saving it first, keeping the editor', async () => {
    const tab = { location: { href: '' }, close: vi.fn() }
    const open = vi.spyOn(window, 'open').mockReturnValue(tab as never)
    URL.createObjectURL = vi.fn(() => 'blob:quote')
    vi.mocked(quotesApi.quotePdf).mockResolvedValue(new Blob(['%PDF']))
    renderPage(`/quotes/new?lines=${P1}.s-fei.3.999`)
    await screen.findByTestId('quote-line-s-fei')

    fireEvent.click(screen.getByRole('button', { name: 'Download' }))
    fireEvent.click(screen.getByRole('menuitem', { name: /PDF \(draft\)/ }))

    expect(open).toHaveBeenCalledWith('', '_blank')
    await waitFor(() => expect(tab.location.href).toBe('blob:quote'))
    expect(quotesApi.createQuote).toHaveBeenCalled()
    expect(quotesApi.quotePdf).toHaveBeenCalledWith('tok', 'q-new')
    expect(screen.getByTestId('quote-line-s-fei')).toBeInTheDocument()
    open.mockRestore()
  })

  it('exports sku, product, quantity, unit price, line total and the order total', async () => {
    Object.defineProperty(navigator, 'language', { value: 'en-US', configurable: true })
    renderPage(`/quotes/new?lines=${P1}.s-fei.3.999`)
    await screen.findByTestId('quote-line-s-fei')

    fireEvent.click(screen.getByRole('button', { name: 'Download' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'CSV file' }))

    expect(downloadBlob).toHaveBeenCalledTimes(1)
    const [blob, fileName] = vi.mocked(downloadBlob).mock.calls[0]
    expect(fileName).toMatch(/^quote-\d{4}-\d{2}-\d{2}\.csv$/)
    const bytes = await readBytes(blob)
    expect([...bytes.slice(0, 3)]).toEqual([0xef, 0xbb, 0xbf])
    expect(new TextDecoder().decode(bytes.slice(3))).toBe('SKU,Product,Quantity,Unit price,Line total\r\nFEI-1,Feijão — 1kg,3,9.99,29.97\r\n,,,Order total,29.97\r\n')
  })

  it('sending a draft asks first, makes it final, then opens the send form with the standard email', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.3.999`)
    await screen.findByTestId('quote-line-s-fei')

    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    fireEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Make final and continue' }))

    const form = await screen.findByRole('dialog', { name: 'Send quote Q-0001' })
    await waitFor(() => expect(within(form).getByLabelText('Subject')).toHaveValue('Quote Q-0001 from Example Shop B.V.'))
    expect(quotesApi.finaliseQuote).toHaveBeenCalledWith('tok', 'q-new')
    expect(within(form).getByRole('textbox', { name: 'Email address 1' })).toHaveValue('jan@example.com')
    fireEvent.click(within(form).getByRole('button', { name: 'Add an address' }))
    fireEvent.change(within(form).getByRole('textbox', { name: 'Email address 2' }), { target: { value: 'piet@example.com' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Send now' }))

    await waitFor(() => expect(quotesApi.sendQuote).toHaveBeenCalledWith('tok', 'q-new', expect.objectContaining({
      method: 'email', recipients: ['jan@example.com', 'piet@example.com'], subject: 'Quote Q-0001 from Example Shop B.V.', scheduled_for: null,
    })))
    expect(await screen.findByText('Sent', { selector: '[role="status"]' })).toBeInTheDocument()
  })

  it('a draft is not made final when the shop says no', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.3.999`)
    await screen.findByTestId('quote-line-s-fei')

    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    fireEvent.click(screen.getByRole('menuitem', { name: /Mark as sent/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(quotesApi.finaliseQuote).not.toHaveBeenCalled()
  })

  it('deletes a draft from More, after asking', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.3.999`)
    await screen.findByTestId('quote-line-s-fei')
    await waitFor(() => expect(quotesApi.createQuote).toHaveBeenCalled())

    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete draft' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete draft' }))

    await waitFor(() => expect(quotesApi.deleteQuote).toHaveBeenCalledWith('tok', 'q-new'))
    await waitFor(() => expect(screen.queryByTestId('quote-line-s-fei')).not.toBeInTheDocument())
  })
})
