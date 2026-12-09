// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, within, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import type { PriceListQuery, PriceListRow } from '../../pricelist/types'
import type { QuoteInput, SavedQuote } from '../types'

vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(async () => [
  { id: 'vat-21', key: 'sales_high', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0, is_default: true },
]) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ tenant_id: 't', default_currency: 'EUR', prices_include_tax: true })) }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', address: {} })) }))
vi.mock('../../customers/api', () => ({
  getCustomer: vi.fn(async () => ({ id: 'c-1', first_name: 'Ana', last_name: 'Souza', billing: { address_1: 'Hoofdstraat 1', postcode: '1234 AB', city: 'Utrecht' } })),
  listShippingAddresses: vi.fn(async () => []),
}))
vi.mock('../../inventory/api', () => ({ listWarehouses: vi.fn(async () => [{ id: 'wh-1', name: 'Amsterdam' }]) }))
vi.mock('../../oms/api', () => ({ listSalesOrders: vi.fn(async () => ({ salesOrders: [], total: 0 })) }))
vi.mock('../../pricelist/api', () => ({ listPriceList: vi.fn(), setAutomaticCostPrice: vi.fn() }))
vi.mock('../quotesApi', () => ({
  listQuotes: vi.fn(), getQuote: vi.fn(), createQuote: vi.fn(), updateQuote: vi.fn(), deleteQuote: vi.fn(), finaliseQuote: vi.fn(),
  checkQuoteStock: vi.fn(), convertQuote: vi.fn(), listQuoteSends: vi.fn(async () => []), bulkQuotes: vi.fn(), bulkQuotePdfs: vi.fn(),
  quoteAnswering: vi.fn(async () => ({ status: 'final', signing: false, shop_signs_first: false, link_expires_at: null, answer: null, answered_at: null, shop_signer: null, customer_signer: null, reject_reason: '' })),
}))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn(async () => ({
  products: [], suppliers: [], sales_orders: [], customers: [{ id: 'c-1', first_name: 'Ana', last_name: 'Souza', email: 'ana@sabor.nl' }],
})) }))
vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
import * as api from '../../pricelist/api'
import * as quotesApi from '../quotesApi'
import * as omsApi from '../../oms/api'
import Quotes from '../../pages/Quotes'

const P1 = '0b0e7e8e-0000-4000-8000-000000000001'
const feijao: PriceListRow = {
  product_id: P1, product_name: 'Feijão', variant_name: '', sku_id: 's-fei', sku_code: 'FEI-1', unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: 1000, sale_price_minor_units: null, cost_price_minor_units: 400,
  available_quantity: 40, earliest_expiry: null, tax_rate_basis_points: 0, target_markup_basis_points: 0,
}

// A tiny in-memory backend for the quote endpoints.
let store: Record<string, SavedQuote>
let nextNumber: number
function toSaved(id: string, number: number | null, input: QuoteInput): SavedQuote {
  const lines = input.lines.map(l => ({ product_id: '', sku_id: '', ...l, line_total_minor_units: l.quantity * l.unit_price_minor_units }))
  return {
    id, number, reference: number === null ? null : `Q-${String(number).padStart(4, '0')}`, reference_text: input.reference_text, layout_id: input.layout_id ?? null,
    quote_date: input.quote_date ?? '2026-10-23', valid_until: input.valid_until, prices_include_tax: input.prices_include_tax,
    customer: input.customer_id ? { id: input.customer_id, name: 'Ana Souza', email: '' } : null, currency_code: input.currency_code ?? '',
    discount_basis_points: input.discount_basis_points, line_count: lines.length,
    total_minor_units: lines.reduce((s, l) => s + l.line_total_minor_units, 0), sent_at: null, status: 'final', created_at: '2026-10-23T10:00:00Z', updated_at: '2026-10-23T10:00:00Z', lines,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  store = {}
  nextNumber = 1
  vi.mocked(api.listPriceList).mockImplementation(async (_t: string, q: PriceListQuery) => {
    const rows = [feijao].filter(r => (q.productIds ? q.productIds.includes(r.product_id) : true))
    return { rows, total: rows.length, pricesIncludeTax: false }
  })
  let nextId = 1
  vi.mocked(quotesApi.createQuote).mockImplementation(async (_t, input) => {
    const q = toSaved(`q-${nextId++}`, null, input)
    store[q.id] = q
    return q
  })
  vi.mocked(quotesApi.finaliseQuote).mockImplementation(async (_t, id) => {
    store[id] = { ...store[id], number: nextNumber, reference: `Q-${String(nextNumber).padStart(4, '0')}` }
    nextNumber++
    return store[id]
  })
  vi.mocked(quotesApi.updateQuote).mockImplementation(async (_t, id, input) => {
    store[id] = toSaved(id, store[id].number, input)
    return store[id]
  })
  vi.mocked(quotesApi.getQuote).mockImplementation(async (_t, id) => {
    if (!store[id]) throw new Error('quote not found')
    return store[id]
  })
  vi.mocked(quotesApi.listQuotes).mockImplementation(async () => ({ quotes: Object.values(store), total: Object.keys(store).length }))
  vi.mocked(quotesApi.deleteQuote).mockImplementation(async (_t, id) => { delete store[id] })
})

let search = ''
function LocationProbe() {
  const l = useLocation()
  search = decodeURIComponent(l.pathname + l.search)
  return null
}

function renderPage(url: string) {
  return render(<MemoryRouter initialEntries={[url]}><Quotes /><LocationProbe /></MemoryRouter>)
}

const SAVED = { timeout: 3000 }

describe('saving a quote', () => {
  it('saves a new quote as a draft by itself, then makes it final under a number', async () => {
    renderPage(`/quotes/new?discount=20&lines=${P1}.s-fei.10`)
    await screen.findByTestId('quote-line-s-fei')
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()

    fireEvent.change(screen.getByRole('textbox', { name: 'Reference' }), { target: { value: 'Restaurant Sabor' } })
    fireEvent.change(screen.getByLabelText('Date'), { target: { value: '2026-11-02' } })
    fireEvent.change(screen.getByLabelText('Valid until'), { target: { value: '2026-11-30' } })

    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'), SAVED)
    expect(quotesApi.createQuote).toHaveBeenCalledTimes(1)
    expect(quotesApi.createQuote).toHaveBeenCalledWith('tok', {
      reference_text: 'Restaurant Sabor', customer_id: null, quote_date: '2026-11-02', valid_until: '2026-11-30', prices_include_tax: false,
      discount_basis_points: 2000, currency_code: 'EUR', layout_id: null,
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 10, unit_price_minor_units: 800 }],
    })
    await waitFor(() => expect(search).toMatch(/^\/quotes\/q-1\?/))
    expect(search).toContain(`lines=${P1}.s-fei.10.800`)
    expect(screen.getByRole('heading', { name: /Draft quote/ })).toBeInTheDocument()
    expect(screen.queryByTestId('quote-reference')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Make final' }))

    await waitFor(() => expect(screen.getByTestId('quote-reference')).toHaveTextContent('Q-0001'))
    expect(quotesApi.finaliseQuote).toHaveBeenCalledWith('tok', 'q-1')
    expect(screen.queryByRole('button', { name: 'Make final' })).not.toBeInTheDocument()
  })

  it('waits for a free line to be complete, then saves it after the product lines', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.1`)
    await screen.findByTestId('quote-line-s-fei')
    await waitFor(() => expect(quotesApi.createQuote).toHaveBeenCalledTimes(1), SAVED)

    fireEvent.click(screen.getByRole('button', { name: 'Add free line' }))
    expect(await screen.findByText(/a free line needs a description/)).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Free line 1'), { target: { value: 'Installation' } })
    const price = screen.getByLabelText('Price of free line 1')
    fireEvent.change(price, { target: { value: '50' } })
    fireEvent.blur(price)

    await waitFor(() => expect(quotesApi.updateQuote).toHaveBeenCalled(), SAVED)
    const calls = vi.mocked(quotesApi.updateQuote).mock.calls
    const lines = calls[calls.length - 1][2].lines
    expect(lines).toHaveLength(2)
    expect(lines[1]).toEqual({ description: 'Installation', vat_code_id: 'vat-21', quantity: 1, unit_price_minor_units: 5000 })
  })

  it('saves the quote for a picked customer and lists it as a draft', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.1`)
    await screen.findByTestId('quote-line-s-fei')
    fireEvent.change(screen.getByRole('textbox', { name: 'Reference' }), { target: { value: 'Sabor' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Customer' }), { target: { value: 'ana' } })
    fireEvent.click(await screen.findByRole('button', { name: /Ana Souza/ }))

    await waitFor(() => expect(store['q-1']?.customer?.id).toBe('c-1'), SAVED)
    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'), SAVED)
    fireEvent.click(screen.getByRole('button', { name: 'All quotes' }))
    const row = await screen.findByTestId('saved-quote-q-1')
    expect(row).toHaveTextContent('Ana Souza')
    expect(row).toHaveTextContent('Draft')
  })

  it('saves changes over the open quote, or copies it as a new draft', async () => {
    store['q-1'] = toSaved('q-1', 1, { reference_text: 'Sabor', valid_until: null, quote_date: null, customer_id: null, layout_id: null, prices_include_tax: true, discount_basis_points: 0, currency_code: 'EUR',
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 10, unit_price_minor_units: 950 }] })
    renderPage(`/quotes/q-1?lines=${P1}.s-fei.10.950`)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Reference' })).toHaveValue('Sabor'))
    const line = await screen.findByTestId('quote-line-s-fei')
    // The saved price differs from today's price, so today's is shown next to it.
    expect(within(line).getByText('Now')).toBeInTheDocument()

    fireEvent.change(within(line).getByRole('spinbutton', { name: 'Qty FEI-1' }), { target: { value: '12' } })
    await waitFor(() => expect(quotesApi.updateQuote).toHaveBeenCalledWith('tok', 'q-1', expect.objectContaining({
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 12, unit_price_minor_units: 950 }],
    })), SAVED)
    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Saved'))
    expect(quotesApi.createQuote).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Copy as new draft' }))
    await waitFor(() => expect(search).toMatch(/^\/quotes\/q-1\b/))
    await waitFor(() => expect(quotesApi.createQuote).toHaveBeenCalledTimes(1))
    expect(screen.queryByTestId('quote-reference')).not.toBeInTheDocument()
  })

  it('opening a saved quote saves nothing', async () => {
    store['q-1'] = toSaved('q-1', 1, { reference_text: 'Sabor', valid_until: null, quote_date: null, customer_id: null, layout_id: null, prices_include_tax: true, discount_basis_points: 1000, currency_code: 'EUR',
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 4, unit_price_minor_units: 950 }] })
    renderPage('/quotes/q-1')

    const line = await screen.findByTestId('quote-line-s-fei')
    expect(within(line).getByRole('spinbutton', { name: 'Qty FEI-1' })).toHaveValue(4)
    expect(search).toContain('discount=10')
    await new Promise(r => setTimeout(r, 1200))
    expect(quotesApi.updateQuote).not.toHaveBeenCalled()
    expect(quotesApi.createQuote).not.toHaveBeenCalled()
  })

  it('New quote empties the editor', async () => {
    store['q-1'] = toSaved('q-1', 1, { reference_text: 'Sabor', valid_until: null, quote_date: null, customer_id: null, layout_id: null, prices_include_tax: true, discount_basis_points: 0, currency_code: 'EUR', lines: [] })
    renderPage(`/quotes/q-1?lines=${P1}.s-fei.10.950`)
    await screen.findByTestId('quote-reference')

    fireEvent.click(screen.getByRole('button', { name: 'New quote' }))

    await waitFor(() => expect(screen.queryByTestId('quote-reference')).not.toBeInTheDocument())
    expect(screen.getByRole('textbox', { name: 'Reference' })).toHaveValue('')
    await waitFor(() => expect(search).toMatch(/^\/quotes\/new/))
    expect(search).not.toContain('lines=')
  })

  it('shows a failed save', async () => {
    vi.mocked(quotesApi.createQuote).mockRejectedValue(new Error('boom'))
    renderPage(`/quotes/new?lines=${P1}.s-fei.1`)
    await screen.findByTestId('quote-line-s-fei')
    fireEvent.change(screen.getByRole('textbox', { name: 'Reference' }), { target: { value: 'x' } })

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Not saved'), SAVED)
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })
})

describe('saved quotes tab', () => {
  beforeEach(() => {
    store['q-1'] = toSaved('q-1', 1, { reference_text: 'Restaurant Sabor', valid_until: null, quote_date: null, customer_id: null, layout_id: null, prices_include_tax: true, discount_basis_points: 1500, currency_code: 'EUR',
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 10, unit_price_minor_units: 850 }] })
  })

  it('lists quotes and opens one in the editor at its saved prices', async () => {
    renderPage('/quotes')
    const row = await screen.findByTestId('saved-quote-Q-0001')
    expect(row).toHaveTextContent('Restaurant Sabor')
    expect(row).toHaveTextContent('€85.00')
    expect(row).toHaveTextContent('15%')

    fireEvent.click(within(row).getByRole('button', { name: 'Open Q-0001' }))

    const line = await screen.findByTestId('quote-line-s-fei')
    expect(within(line).getByRole('textbox', { name: 'Unit price FEI-1' })).toHaveValue('8.50')
    expect(screen.getByRole('spinbutton', { name: 'Discount' })).toHaveValue(15)
    expect(search).toMatch(/^\/quotes\/q-1/)
  })

  it('deletes after confirming', async () => {
    renderPage('/quotes')
    const row = await screen.findByTestId('saved-quote-Q-0001')

    fireEvent.click(within(row).getByRole('button', { name: 'Delete Q-0001' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete quote' }))

    expect(await screen.findByText('No saved quotes yet.')).toBeInTheDocument()
    expect(quotesApi.deleteQuote).toHaveBeenCalledWith('tok', 'q-1')
  })

  it('cancelling the confirm keeps the quote', async () => {
    renderPage('/quotes')
    fireEvent.click(within(await screen.findByTestId('saved-quote-Q-0001')).getByRole('button', { name: 'Delete Q-0001' }))
    fireEvent.click(await screen.findByRole('button', { name: /cancel/i }))

    await waitFor(() => expect(screen.queryByRole('button', { name: 'Delete quote' })).not.toBeInTheDocument())
    expect(quotesApi.deleteQuote).not.toHaveBeenCalled()
  })
})

describe('creating a sales order from a quote', () => {
  beforeEach(() => {
    store['q-1'] = toSaved('q-1', 1, { reference_text: 'Sabor', valid_until: null, quote_date: null, customer_id: null, layout_id: null, prices_include_tax: true, discount_basis_points: 0, currency_code: 'EUR',
      lines: [{ product_id: P1, sku_id: 's-fei', quantity: 50, unit_price_minor_units: 950 }] })
  })

  it('makes a draft final first', async () => {
    store['q-1'] = { ...store['q-1'], number: null, reference: null }
    vi.mocked(quotesApi.checkQuoteStock).mockResolvedValue({ has_shortfall: false, lines: [] })
    renderPage(`/quotes/q-1?lines=${P1}.s-fei.50.950`)
    expect(await screen.findByText('Making an order makes the quote final first.')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Create sales order' })).toBeEnabled())

    fireEvent.click(screen.getByRole('button', { name: 'Create sales order' }))

    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(quotesApi.finaliseQuote).toHaveBeenCalledWith('tok', 'q-1')
    expect(screen.getByTestId('quote-reference')).toHaveTextContent('Q-0001')
  })

  it('shows earlier orders and sends a short order to Stock issues', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [{ id: 'so-0', number: 'B2B-0', external_order_id: 'x' } as never], total: 1 })
    vi.mocked(quotesApi.checkQuoteStock).mockResolvedValue({ has_shortfall: true, lines: [{ product_id: P1, sku_id: 's-fei', quantity: 50, available: 40, short: 10 }] })
    vi.mocked(quotesApi.convertQuote).mockResolvedValue({ sales_order_id: 'so-1', number: '', needs_stock_review: true })
    renderPage(`/quotes/q-1?lines=${P1}.s-fei.50.950`)
    expect(await screen.findByTestId('quote-orders')).toHaveTextContent('B2B-0')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Create sales order' })).toBeEnabled())

    fireEvent.click(screen.getByRole('button', { name: 'Create sales order' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create sales order' }))
    fireEvent.click(await within(dialog).findByRole('button', { name: 'Create another order' }))
    fireEvent.click(await within(dialog).findByRole('button', { name: 'Yes, create a new order' }))
    expect(await within(dialog).findByText('Feijão')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create anyway' }))

    await waitFor(() => expect(search).toBe('/stock-issues'))
    expect(quotesApi.convertQuote).toHaveBeenCalledWith('tok', 'q-1', { warehouse_id: 'wh-1', number: undefined })
  })
})

describe('a new quote, saved, then opened again from the list', () => {
  it('opens as saved', async () => {
    renderPage(`/quotes/new?lines=${P1}.s-fei.3`)
    await screen.findByTestId('quote-line-s-fei')
    fireEvent.change(screen.getByRole('textbox', { name: 'Reference' }), { target: { value: 'Sabor' } })
    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'), SAVED)

    fireEvent.click(screen.getByRole('button', { name: 'All quotes' }))
    const row = await screen.findByTestId('saved-quote-q-1')
    fireEvent.click(within(row).getByRole('button', { name: 'Open Draft Sabor' }))

    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Reference' })).toHaveValue('Sabor'))
    expect(within(await screen.findByTestId('quote-line-s-fei')).getByRole('spinbutton', { name: 'Qty FEI-1' })).toHaveValue(3)
  })
})
