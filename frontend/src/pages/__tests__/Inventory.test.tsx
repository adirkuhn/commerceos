// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import i18next from 'i18next'
import Inventory from '../Inventory'
import { renderAt } from '../../test/renderAt'
import { act } from 'react'
import type { Product, ProductDetail } from '../../pms/types'
import type { Warehouse, Batch, StockLevel, StockMovement, ExpiredBatchReview } from '../../inventory/types'
import type { TenantSettings } from '../../settings/types'
import { DateFormatProvider } from '../../format/DateFormatProvider'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../pms/api', () => ({
  listProducts: vi.fn(),
  getProduct: vi.fn(),
  updateSKU: vi.fn(),
  packWeightPortions: vi.fn(),
}))

vi.mock('../../inventory/api', () => ({
  fetchDiscardPhoto: vi.fn(),
  listWarehouses: vi.fn(),
  listBatches: vi.fn(),
  createBatch: vi.fn(),
  updateBatch: vi.fn(),
  deleteBatch: vi.fn(),
  getSKUStockLevel: vi.fn(),
  recordStockMovement: vi.fn(),
  listStockMovements: vi.fn(),
  recordRecount: vi.fn(),
  transferStock: vi.fn(),
  splitCaseIntoUnits: vi.fn(),
  portionFromBulk: vi.fn(),
  markDamagedOrLost: vi.fn(),
  listPendingExpiredBatches: vi.fn(),
  writeOffExpiredBatch: vi.fn(),
  extendBatchExpiry: vi.fn(),
  dismissExpiredBatch: vi.fn(),
  listBatchMovements: vi.fn(),
  listExpiringBatches: vi.fn(),
  discardBatch: vi.fn(),
  listDiscards: vi.fn(),
}))

// Only the tenant date format / timezone lookup is stubbed; the rest of
// the settings API stays real for anything else that imports it.
vi.mock('../../inventory/closeToExpiry/api')

vi.mock('../../settings/api', async importOriginal => ({
  ...await importOriginal<typeof import('../../settings/api')>(),
  getTenantSettings: vi.fn(),
}))

import * as pmsApi from '../../pms/api'
import * as inventoryApi from '../../inventory/api'
import * as closeToExpiryApi from '../../inventory/closeToExpiry/api'
import * as settingsApi from '../../settings/api'

const product: Product = {
  id: 'prod-1', tenant_id: 't1', name: 'Widget', slug: 'widget',
  description: '', status: 'active', has_variants: false, tags: [], created_at: '', updated_at: '',
}

const sku = {
  id: 'sku-1', tenant_id: 't1', variant_id: 'var-1', sku_code: 'WIDGET-1',
  barcode: '', price_minor_units: 1000, currency_code: 'USD', is_virtual: false,
  // Non-default sentinel -- the price-edit regression test proves this
  // round-trips through an update instead of getting silently reset, since
  // UpdateSKU is a full replace, not a patch. (Deliberately not unit_type:
  // 'kilo' here -- that would also change how other tests in this file
  // render quantity, since they share this fixture.)
  tracks_expiry: true,
  status: 'active' as const, created_at: '', updated_at: '',
}

const detail: ProductDetail = {
  product,
  variants: [{ id: 'var-1', tenant_id: 't1', product_id: 'prod-1', name: 'Default', position: 0, created_at: '', updated_at: '', skus: [sku] }],
}

const warehouse: Warehouse = {
  id: 'wh-1', tenant_id: 't1', name: 'Main DC',
  address1: '', address2: '', city: '', province: '', zip: '', country: '', phone: '', active: true,
  created_at: '', updated_at: '',
}

const batch: Batch = {
  id: 'batch-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1',
  lot_number: 'LOT-1', expiry_date: null, received_at: '2026-01-01T00:00:00Z',
  created_at: '', updated_at: '',
  // Non-zero: a zero-stock batch is hidden by default in the table (see
  // the "Hide zero-stock batches" describe block), which most tests in
  // this file aren't testing for, so the shared fixture needs stock.
  quantity: 10, is_general_ledger: false,
}

const level: StockLevel = { sku_id: 'sku-1', total: 10, syncable: 10 }

beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
  vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [product], total: 1 })
  vi.mocked(pmsApi.getProduct).mockResolvedValue(detail)
  vi.mocked(inventoryApi.listWarehouses).mockResolvedValue([warehouse])
  vi.mocked(inventoryApi.listBatches).mockResolvedValue([batch])
  vi.mocked(inventoryApi.getSKUStockLevel).mockResolvedValue(level)
  vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([])
  vi.mocked(inventoryApi.listExpiringBatches).mockResolvedValue([])
  vi.mocked(inventoryApi.listDiscards).mockResolvedValue({ discards: [], total: 0 })
})

describe('Inventory page', () => {
  it('lists products from the real API', async () => {
    renderAt(<Inventory />, '/inventory')
    expect(await screen.findByText('Widget')).toBeInTheDocument()
  })

  it('renders its texts in pt-BR', async () => {
    await i18next.changeLanguage('pt-BR')
    try {
      renderAt(<Inventory />, '/inventory')
      expect(await screen.findByText('Widget')).toBeInTheDocument()
      expect(screen.getByPlaceholderText('Buscar produto...')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Estoque baixo' })).toBeInTheDocument()
    } finally {
      await i18next.changeLanguage('en')
    }
  })

  it('shows price, sale price, and total stock in the collapsed product row', async () => {
    renderAt(<Inventory />, '/inventory')

    expect(await screen.findByText('Widget')).toBeInTheDocument()
    expect(await screen.findByText('$10.00')).toBeInTheDocument()
    expect(await screen.findByText('10')).toBeInTheDocument()
    // No sale price on this fixture -- shown as a dash, not blank.
    expect(screen.getAllByText('—').length).toBeGreaterThan(0)
  })

  it('shows the product thumbnail image when one is set', async () => {
    vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [{ ...product, image_url: 'https://example.com/widget.jpg' }], total: 1 })
    const { container } = renderAt(<Inventory />, '/inventory')

    await screen.findByText('Widget')
    expect(container.querySelector('img')).toHaveAttribute('src', 'https://example.com/widget.jpg')
  })

  it('shows a placeholder icon when the product has no image', async () => {
    const { container } = renderAt(<Inventory />, '/inventory')

    await screen.findByText('Widget')
    expect(container.querySelector('img')).not.toBeInTheDocument()
  })

  // The bug this replaces: Low/Out filtered one page of all products in
  // the browser, so page 1 showed only the few low ones that happened to be
  // on it. The server now filters, counts and paginates.
  it('Low stock and Out of stock ask the server, and every product it returns is shown', async () => {
    const lowProducts: Product[] = Array.from({ length: 20 }, (_, i) => ({ ...product, id: `low-${i}`, name: `Low ${i}`, slug: `low-${i}` }))
    vi.mocked(pmsApi.listProducts).mockImplementation(async (_token, params) => {
      if (params?.stock === 'low') return { products: lowProducts, total: 37 }
      if (params?.stock === 'out') return { products: [{ ...product, id: 'empty', name: 'Empty Widget' }], total: 1 }
      return { products: [product], total: 1 }
    })
    // The rows still load their own stock -- even a total above the low
    // line must not hide a row the server returned.
    vi.mocked(inventoryApi.getSKUStockLevel).mockResolvedValue({ sku_id: 'sku-1', total: 50, syncable: 50 })

    const user = userEvent.setup()
    const { router } = renderAt(<Inventory />, '/inventory', '/inventory?page=3')
    await screen.findByText('Widget')

    await user.click(screen.getByRole('button', { name: 'Low stock' }))
    expect(await screen.findByText('Low 19')).toBeInTheDocument()
    expect(screen.getAllByText(/^Low \d+$/)).toHaveLength(20)
    expect(screen.getByText('37 products')).toBeInTheDocument()
    expect(pmsApi.listProducts).toHaveBeenLastCalledWith('test-token', expect.objectContaining({ stock: 'low', page: 1 }))
    expect(router.state.location.search).toBe('?stock=low')

    await user.click(screen.getByRole('button', { name: 'Out of stock' }))
    expect(await screen.findByText('Empty Widget')).toBeInTheDocument()
    expect(screen.queryByText('Low 0')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'All' }))
    expect(await screen.findByText('Widget')).toBeInTheDocument()
    expect(pmsApi.listProducts).toHaveBeenLastCalledWith('test-token', expect.objectContaining({ stock: undefined }))
  })

  it('colours the stock total against the product\'s own low stock line, else the shop\'s', async () => {
    vi.mocked(settingsApi.getTenantSettings).mockResolvedValue({ low_stock_threshold: 5 } as TenantSettings)
    const ownLine: Product = { ...product, id: 'prod-own', name: 'Own line', low_stock_threshold: 100 }
    vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [product, ownLine], total: 2 })
    vi.mocked(pmsApi.getProduct).mockImplementation(async (_token, id) => (id === 'prod-own'
      ? { product: ownLine, variants: [{ ...detail.variants[0], skus: [{ ...sku, id: 'sku-own' }] }] }
      : detail))
    vi.mocked(inventoryApi.getSKUStockLevel).mockImplementation(async (_token, skuId) => ({ sku_id: skuId, total: 50, syncable: 50 }))

    renderAt(<Inventory />, '/inventory')

    const ownRow = (await screen.findByText('Own line')).closest('tr') as HTMLElement
    const shopRow = screen.getByText('Widget').closest('tr') as HTMLElement
    await waitFor(() => expect(within(ownRow).getByText('50')).toHaveClass('text-warning'))
    expect(within(shopRow).getByText('50')).not.toHaveClass('text-warning')
  })
  it('expanding a product loads its SKUs, stock level, and batches', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')

    await user.click(await screen.findByText('Widget'))

    expect(await screen.findByText('WIDGET-1')).toBeInTheDocument()
    expect(await screen.findByText('LOT-1')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByTestId('stock-level')).toHaveTextContent('Total: 10')
    })
  })

  it('opens a product from the keyboard through its labelled toggle', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')

    const toggle = await screen.findByRole('button', { name: 'Show lots for Widget' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    toggle.focus()
    await user.keyboard('{Enter}')

    expect(await screen.findByText('LOT-1')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Show lots for Widget' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('keeps a row expanded across a remount (page refresh)', async () => {
    const user = userEvent.setup()
    const { router, unmount } = renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    // A refresh reloads the same URL -- the expanded row is part of it.
    const url = router.state.location.pathname + router.state.location.search
    unmount()
    renderAt(<Inventory />, '/inventory', url)

    expect(await screen.findByText('WIDGET-1')).toBeInTheDocument()
  })

  it('collapses again after the user explicitly re-collapses it, even across a remount', async () => {
    const user = userEvent.setup()
    const { unmount } = renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')
    await user.click(screen.getByText('Widget'))
    expect(screen.queryByText('WIDGET-1')).not.toBeInTheDocument()

    unmount()
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')

    expect(screen.queryByText('WIDGET-1')).not.toBeInTheDocument()
  })

  it('shows the item count per batch', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([{ ...batch, quantity: 82 }])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    const row = (await screen.findByText('LOT-1')).closest('tr')!
    expect(within(row).getByText('82')).toBeInTheDocument()
  })

  it('hides a zero-stock batch by default and shows it after clicking Show', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: 'batch-empty', lot_number: 'LOT-EMPTY', quantity: 0 },
      { ...batch, id: 'batch-2', lot_number: 'LOT-2', quantity: 5 },
    ])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-2')

    expect(screen.queryByText('LOT-EMPTY')).not.toBeInTheDocument()
    const toggle = screen.getByRole('button', { name: 'Show 1 zero-stock batch' })

    await user.click(toggle)

    expect(await screen.findByText('LOT-EMPTY')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Hide zero-stock batches' })).toBeInTheDocument()
  })

  it('shows a newly created batch immediately -- a fresh batch always starts at zero stock, so it must not be swallowed by the zero-stock filter', async () => {
    const newBatch: Batch = { ...batch, id: 'batch-new', lot_number: 'LOT-NEW', quantity: 0 }
    vi.mocked(inventoryApi.createBatch).mockResolvedValue(newBatch)
    vi.mocked(inventoryApi.listBatches).mockResolvedValueOnce([batch]).mockResolvedValue([batch, newBatch])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByRole('button', { name: '+ New batch' }))
    const dialog = await screen.findByText('New batch')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/lot number/i), 'LOT-NEW')
    await user.click(within(modal).getByRole('button', { name: /save/i }))

    expect(await screen.findByText('LOT-NEW')).toBeInTheDocument()
  })

  it('the general ledger row is never hidden even at zero quantity', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: '', lot_number: '', is_general_ledger: true, quantity: 0 },
    ])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))

    expect(await screen.findByText('General ledger')).toBeInTheDocument()
    expect(screen.queryByText(/zero-stock/)).not.toBeInTheDocument()
  })

  it('shows a general ledger row first, ahead of real batches, with no edit/delete actions', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: '', lot_number: '', is_general_ledger: true, quantity: 0 },
      { ...batch, quantity: 82 },
    ])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await screen.findByText('General ledger')
    const qtyHeader = screen.getByText('Qty')
    const batchTable = qtyHeader.closest('table')!
    const rows = within(batchTable).getAllByRole('row').slice(1) // drop header row
    expect(rows).toHaveLength(2)
    expect(rows[0].textContent).toContain('General ledger')
    expect(rows[1].textContent).toContain('LOT-1')
    expect(within(rows[0]).queryByLabelText(/Edit batch/)).not.toBeInTheDocument()
    expect(within(rows[0]).queryByLabelText(/Delete batch/)).not.toBeInTheDocument()
  })

  it('surfaces an insufficient-stock error instead of failing silently', async () => {
    vi.mocked(inventoryApi.recordStockMovement).mockRejectedValue(new Error('insufficient stock for this batch/ledger'))

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /adjust/i }))
    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    expect(await within(modal).findByText('insufficient stock for this batch/ledger')).toBeInTheDocument()
  })

  it('recording a stock adjustment calls the API with the signed delta and refreshes the level', async () => {
    const movement: StockMovement = {
      id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
      type: 'receipt', quantity_delta: 5, reason: '', occurred_at: '', created_at: '',
    }
    vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue(movement)
    vi.mocked(inventoryApi.getSKUStockLevel).mockResolvedValueOnce(level).mockResolvedValue({ sku_id: 'sku-1', total: 15, syncable: 15 })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /adjust/i }))
    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!

    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    await waitFor(() => {
      expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', type: 'receipt', quantity_delta: 5,
      }))
    })
  })

  it("updates the collapsed product row's total after a stock adjustment, without a page reload", async () => {
    const movement: StockMovement = {
      id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
      type: 'receipt', quantity_delta: 5, reason: '', occurred_at: '', created_at: '',
    }
    vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue(movement)
    vi.mocked(inventoryApi.getSKUStockLevel).mockResolvedValueOnce(level).mockResolvedValue({ sku_id: 'sku-1', total: 15, syncable: 15 })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    const productRow = (await screen.findByText('Widget')).closest('tr')!
    await waitFor(() => expect(within(productRow).getByText('10')).toBeInTheDocument())

    await user.click(within(productRow).getByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /adjust/i }))
    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    await waitFor(() => expect(within(productRow).getByText('15')).toBeInTheDocument())
  })

  it('surfaces an API error when creating a movement fails', async () => {
    vi.mocked(inventoryApi.recordStockMovement).mockRejectedValue(new Error('quantity_delta must be positive for receipt'))

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /adjust/i }))
    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    expect(await within(modal).findByText('quantity_delta must be positive for receipt')).toBeInTheDocument()
  })

  it('editing price sends the full existing SKU fields plus the new price/sale_price, and refreshes', async () => {
    vi.mocked(pmsApi.updateSKU).mockResolvedValue({ ...sku, price_minor_units: 1200, sale_price_minor_units: 900 })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /^Price$/ }))
    const dialog = await screen.findByText('Edit price')
    const modal = dialog.closest('div')!.parentElement!

    const priceInput = within(modal).getByLabelText(/^Regular price/)
    await user.clear(priceInput)
    await user.type(priceInput, '12')
    await user.type(within(modal).getByLabelText(/sale price/i), '9')
    await user.click(within(modal).getByRole('button', { name: /save/i }))

    await waitFor(() => {
      expect(pmsApi.updateSKU).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        price_minor_units: 1200, sale_price_minor_units: 900, currency_code: 'USD', status: 'active',
        // A field the price sheet itself never edits -- must still
        // round-trip unchanged, not silently reset to its zero-value default.
        tracks_expiry: true,
      }))
    })
    await waitFor(() => expect(pmsApi.getProduct).toHaveBeenCalledTimes(2))
  })

  it('surfaces an API error when updating price fails', async () => {
    vi.mocked(pmsApi.updateSKU).mockRejectedValue(new Error('sale price cannot exceed regular price'))

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /^Price$/ }))
    const dialog = await screen.findByText('Edit price')
    const modal = dialog.closest('div')!.parentElement!
    await user.click(within(modal).getByRole('button', { name: /save/i }))

    expect(await within(modal).findByText('sale price cannot exceed regular price')).toBeInTheDocument()
  })

  it('does not show a Split case action for an ordinary SKU', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    expect(screen.queryByRole('button', { name: /Split case/i })).not.toBeInTheDocument()
  })

  it('splits case stock into units for a SKU configured as a case of another product', async () => {
    const caseSku = { ...sku, case_of_sku_id: 'sku-unit-1', units_per_case: 36 }
    const caseDetail: ProductDetail = {
      product,
      variants: [{ ...detail.variants[0], skus: [caseSku] }],
    }
    vi.mocked(pmsApi.getProduct).mockResolvedValue(caseDetail)
    vi.mocked(inventoryApi.splitCaseIntoUnits).mockResolvedValue({
      case_out: { id: 'mv-out', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_out', quantity_delta: -2, reason: '', occurred_at: '', created_at: '' },
      unit_in: { id: 'mv-in', tenant_id: 't1', sku_id: 'sku-unit-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_in', quantity_delta: 72, reason: '', occurred_at: '', created_at: '' },
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /Split case/i }))
    const dialog = await screen.findByText('Split case into units')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/cases to split/i), '2')
    await user.click(within(modal).getByRole('button', { name: /^Split$/ }))

    await waitFor(() => {
      expect(inventoryApi.splitCaseIntoUnits).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', cases_to_split: 2,
      }))
    })
  })

  it('does not show an Add item from weight pool action for an ordinary SKU', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    expect(screen.queryByRole('button', { name: /Add item from weight pool/i })).not.toBeInTheDocument()
  })

  it('portions a sellable item off a bulk SKU\'s weight pool, defaulting the weight from the SKU', async () => {
    const portionedSku = { ...sku, portioned_from_sku_id: 'sku-bulk-1', weight_grams: 378 }
    const portionedDetail: ProductDetail = {
      product,
      variants: [{ ...detail.variants[0], skus: [portionedSku] }],
    }
    vi.mocked(pmsApi.getProduct).mockResolvedValue(portionedDetail)
    vi.mocked(inventoryApi.portionFromBulk).mockResolvedValue({
      bulk_out: { id: 'mv-out', tenant_id: 't1', sku_id: 'sku-bulk-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_out', quantity_delta: -378, reason: '', occurred_at: '', created_at: '' },
      unit_in: { id: 'mv-in', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_in', quantity_delta: 1, reason: '', occurred_at: '', created_at: '' },
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /Add item from weight pool/i }))
    const dialog = await screen.findByRole('dialog', { name: 'Add item from weight pool' })
    const modal = dialog.closest('div')!.parentElement!
    await user.click(within(modal).getByRole('button', { name: /^Add item$/ }))

    await waitFor(() => {
      expect(inventoryApi.portionFromBulk).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', weight_grams: undefined,
      }))
    })
  })

  it('portions with an explicit scale-reading weight overriding the nominal weight', async () => {
    const portionedSku = { ...sku, portioned_from_sku_id: 'sku-bulk-1', weight_grams: 400 }
    const portionedDetail: ProductDetail = {
      product,
      variants: [{ ...detail.variants[0], skus: [portionedSku] }],
    }
    vi.mocked(pmsApi.getProduct).mockResolvedValue(portionedDetail)
    vi.mocked(inventoryApi.portionFromBulk).mockResolvedValue({
      bulk_out: { id: 'mv-out', tenant_id: 't1', sku_id: 'sku-bulk-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_out', quantity_delta: -412, reason: '', occurred_at: '', created_at: '' },
      unit_in: { id: 'mv-in', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null, type: 'split_in', quantity_delta: 1, reason: '', occurred_at: '', created_at: '' },
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /Add item from weight pool/i }))
    const dialog = await screen.findByRole('dialog', { name: 'Add item from weight pool' })
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/actual weight/i), '412')
    await user.click(within(modal).getByRole('button', { name: /^Add item$/ }))

    await waitFor(() => {
      expect(inventoryApi.portionFromBulk).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', weight_grams: 412,
      }))
    })
  })

  // Regression test for a real bug: the batch picker used to be sourced
  // from the currently-viewed (target) SKU's own batches instead of the
  // BULK pool's -- since a freshly portioned SKU typically has none of its
  // own, batch-linked portioning never actually worked through this UI,
  // only "General ledger" was ever selectable.
  it('sources the batch picker from the BULK sku\'s own batches, not the target sku\'s', async () => {
    const portionedSku = { ...sku, portioned_from_sku_id: 'sku-bulk-1', weight_grams: 378 }
    const portionedDetail: ProductDetail = {
      product,
      variants: [{ ...detail.variants[0], skus: [portionedSku] }],
    }
    vi.mocked(pmsApi.getProduct).mockResolvedValue(portionedDetail)
    const bulkLot: Batch = { ...batch, id: 'batch-bulk-lot', sku_id: 'sku-bulk-1', lot_number: 'BULK-LOT-9' }
    vi.mocked(inventoryApi.listBatches).mockImplementation(async (_token, skuId) =>
      skuId === 'sku-bulk-1' ? [bulkLot] : [batch],
    )

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /Add item from weight pool/i }))
    const dialog = await screen.findByRole('dialog', { name: 'Add item from weight pool' })
    const modal = dialog.closest('div')!.parentElement!

    await waitFor(() => expect(inventoryApi.listBatches).toHaveBeenCalledWith('test-token', 'sku-bulk-1'))
    expect(within(modal).getByRole('option', { name: /BULK-LOT-9/ })).toBeInTheDocument()
    expect(within(modal).queryByRole('option', { name: /^LOT-1/ })).not.toBeInTheDocument()
  })

  it('opens the movement history page for a SKU and can navigate back', async () => {
    const movement: StockMovement = {
      id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1',
      type: 'receipt', quantity_delta: 22, reason: 'woocommerce import', occurred_at: '2026-08-03T17:07:18Z', created_at: '2026-08-03T17:07:18Z',
    }
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([movement])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    await user.click(screen.getByRole('button', { name: /^History$/ }))

    expect(await screen.findByText('Movement History')).toBeInTheDocument()
    expect(inventoryApi.listStockMovements).toHaveBeenCalledWith('test-token', 'sku-1')
    expect(await screen.findByText('Receipt')).toBeInTheDocument()
    expect(screen.getByText('LOT-1')).toBeInTheDocument()
    expect(screen.getByText('+22')).toBeInTheDocument()
    expect(screen.getByText('woocommerce import')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Inventory/ }))
    expect(await screen.findByText('Widget')).toBeInTheDocument()
    expect(screen.queryByText('Movement History')).not.toBeInTheDocument()
  })
})

describe('Tenant date format', () => {
  const tenantSettings = (dateFormat: string): TenantSettings => ({
    tenant_id: 't1', default_currency: 'EUR', timezone: 'Europe/Amsterdam', date_format: dateFormat,
    language: 'en', prices_include_tax: true, default_tax_country: 'NL', inventory_sync_rules_enabled: false,
    batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
  })

  async function expandWithExpiringBatch(dateFormat: string) {
    vi.mocked(settingsApi.getTenantSettings).mockResolvedValue(tenantSettings(dateFormat))
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([{ ...batch, expiry_date: '2027-11-26' }])
    const user = userEvent.setup()
    renderAt(<DateFormatProvider token="test-token"><Inventory /></DateFormatProvider>, '/inventory')
    await user.click(await screen.findByText('Widget'))
    expect(await screen.findByText('LOT-1')).toBeInTheDocument()
  }

  it("shows a batch's expiry date in the tenant's DD/MM/YYYY format", async () => {
    await expandWithExpiringBatch('DD/MM/YYYY')

    expect(await screen.findByText('26/11/2027')).toBeInTheDocument()
    expect(screen.queryByText('11/26/2027')).not.toBeInTheDocument()
  })

  it("follows a non-default tenant format once the settings load", async () => {
    await expandWithExpiringBatch('YYYY-MM-DD')

    expect(await screen.findByText('2027-11-26')).toBeInTheDocument()
    expect(settingsApi.getTenantSettings).toHaveBeenCalledWith('test-token')
  })
})

describe('Variant name in the SKU header', () => {
  it('shows the owning variant name next to the SKU code', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))

    const skuHeader = (await screen.findByText('WIDGET-1')).closest('span.font-mono')!
    expect(skuHeader.textContent).toContain('Default')
  })
})

describe('Stock views stay fresh across SKUs', () => {
  it("a case split refreshes the unit product's row total without a page reload", async () => {
    const unitProduct: Product = { ...product, id: 'prod-unit', name: 'Rapadurinha', slug: 'rapadurinha' }
    const unitSku = { ...sku, id: 'sku-unit-1', sku_code: 'RAPA-1', variant_id: 'var-unit' }
    const caseSku = { ...sku, case_of_sku_id: 'sku-unit-1', units_per_case: 36 }
    vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [product, unitProduct], total: 2 })
    vi.mocked(pmsApi.getProduct).mockImplementation(async (_token, id) => id === 'prod-unit'
      ? { product: unitProduct, variants: [{ ...detail.variants[0], id: 'var-unit', product_id: 'prod-unit', skus: [unitSku] }] }
      : { product, variants: [{ ...detail.variants[0], skus: [caseSku] }] })
    let unitTotal = 0
    vi.mocked(inventoryApi.getSKUStockLevel).mockImplementation(async (_token, id) => id === 'sku-unit-1'
      ? { sku_id: id, total: unitTotal, syncable: unitTotal }
      : level)
    vi.mocked(inventoryApi.splitCaseIntoUnits).mockImplementation(async () => {
      unitTotal = 36
      return {
        case_out: { id: 'mv-out', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1', type: 'split_out', quantity_delta: -1, reason: '', occurred_at: '', created_at: '' },
        unit_in: { id: 'mv-in', tenant_id: 't1', sku_id: 'sku-unit-1', warehouse_id: 'wh-1', batch_id: 'unit-batch-1', type: 'split_in', quantity_delta: 36, reason: '', occurred_at: '', created_at: '' },
      }
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    const unitRow = (await screen.findByText('Rapadurinha')).closest('tr')!
    await waitFor(() => expect(within(unitRow).getByText('0')).toBeInTheDocument())

    await user.click(screen.getByText('Widget'))
    await user.click(await screen.findByRole('button', { name: /Split case/i }))
    const dialog = await screen.findByText('Split case into units', { selector: 'h3' })
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/cases to split/i), '1')
    await user.click(within(modal).getByRole('button', { name: /^Split$/ }))

    await waitFor(() => expect(within(unitRow).getByText('36')).toBeInTheDocument())
  })
})

describe('Clicking a batch row opens a scoped action window', () => {
  it('opens a chooser naming the clicked batch, offering Adjust/Recount/Transfer/Damaged-Lost, with a Cancel', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByText('LOT-1'))

    const dialog = await screen.findByText('LOT-1', { selector: 'h3' })
    const modal = dialog.closest('div')!.parentElement!
    expect(within(modal).getByRole('button', { name: /Adjust/ })).toBeInTheDocument()
    expect(within(modal).getByRole('button', { name: 'Recount' })).toBeInTheDocument()
    expect(within(modal).getByRole('button', { name: 'Transfer' })).toBeInTheDocument()
    expect(within(modal).getByRole('button', { name: /Damaged/ })).toBeInTheDocument()

    await user.click(within(modal).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByText('Adjust stock')).not.toBeInTheDocument()
  })

  it('Adjust from a clicked batch row locks warehouse/batch and records the movement against that exact batch', async () => {
    const movement: StockMovement = {
      id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1',
      type: 'receipt', quantity_delta: 5, reason: '', occurred_at: '', created_at: '',
    }
    vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue(movement)

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByText('LOT-1'))
    const chooserTitle = await screen.findByText('LOT-1', { selector: 'h3' })
    const chooser = chooserTitle.closest('div')!.parentElement!
    await user.click(within(chooser).getByRole('button', { name: 'Adjust (add/remove)' }))

    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!
    // Locked from the row click -- no editable warehouse/batch select here.
    expect(within(modal).queryByLabelText(/warehouse/i)).not.toBeInTheDocument()
    expect(within(modal).queryByLabelText(/batch/i)).not.toBeInTheDocument()
    expect(within(modal).getByText('Main DC')).toBeInTheDocument()
    expect(within(modal).getByText('LOT-1')).toBeInTheDocument()

    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    await waitFor(() => {
      expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', batch_id: 'batch-1', type: 'receipt', quantity_delta: 5,
      }))
    })
  })

  it('Adjust from the general ledger row locks to that warehouse with no batch', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: '', lot_number: '', is_general_ledger: true, quantity: 0 },
    ])
    const movement: StockMovement = {
      id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
      type: 'receipt', quantity_delta: 5, reason: '', occurred_at: '', created_at: '',
    }
    vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue(movement)

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('General ledger')

    await user.click(screen.getByText('General ledger'))
    const chooserTitle = await screen.findByText('General ledger', { selector: 'h3' })
    const chooser = chooserTitle.closest('div')!.parentElement!
    await user.click(within(chooser).getByRole('button', { name: 'Adjust (add/remove)' }))

    const dialog = await screen.findByText('Adjust stock')
    const modal = dialog.closest('div')!.parentElement!
    await user.type(within(modal).getByLabelText(/quantity/i), '5')
    await user.click(within(modal).getByRole('button', { name: /record/i }))

    await waitFor(() => {
      expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', batch_id: null, type: 'receipt', quantity_delta: 5,
      }))
    })
  })

  it('Transfer from a clicked batch row locks only the FROM side -- TO stays editable', async () => {
    vi.mocked(inventoryApi.transferStock).mockResolvedValue({
      out: { id: 'mv-2', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1', type: 'transfer_out', quantity_delta: -3, reason: '', occurred_at: '', created_at: '' },
      in: { id: 'mv-3', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null, type: 'transfer_in', quantity_delta: 3, reason: '', occurred_at: '', created_at: '' },
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByText('LOT-1'))
    const chooserTitle = await screen.findByText('LOT-1', { selector: 'h3' })
    const chooser = chooserTitle.closest('div')!.parentElement!
    await user.click(within(chooser).getByRole('button', { name: 'Transfer' }))

    const dialog = await screen.findByText('Transfer stock')
    const modal = dialog.closest('div')!.parentElement!
    expect(within(modal).queryByLabelText(/from warehouse/i)).not.toBeInTheDocument()
    expect(within(modal).queryByLabelText(/from batch/i)).not.toBeInTheDocument()
    expect(within(modal).getByLabelText(/to warehouse/i)).toBeInTheDocument()
    expect(within(modal).getByLabelText(/to batch/i)).toBeInTheDocument()

    await user.type(within(modal).getByLabelText(/quantity/i), '3')
    await user.click(within(modal).getByRole('button', { name: /transfer/i }))

    await waitFor(() => {
      expect(inventoryApi.transferStock).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        from_warehouse_id: 'wh-1', from_batch_id: 'batch-1', quantity: 3,
      }))
    })
  })

  it('does not offer Split into packages for an ordinary SKU', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')

    expect(screen.queryByRole('button', { name: /Split into packages/i })).not.toBeInTheDocument()
  })

  describe('a kilo (weight pool) SKU is counted in kg', () => {
    const kiloSku = { ...sku, unit_type: 'kilo' as const }
    beforeEach(() => {
      vi.mocked(pmsApi.getProduct).mockResolvedValue({ product, variants: [{ ...detail.variants[0], skus: [kiloSku] }] })
    })

    async function openModal(button: RegExp, title: string) {
      const user = userEvent.setup()
      renderAt(<Inventory />, '/inventory')
      await user.click(await screen.findByText('Widget'))
      await screen.findByText('WIDGET-1')
      await user.click(screen.getByRole('button', { name: button }))
      const modal = (await screen.findByText(title, { selector: 'h3' })).closest('div')!.parentElement!
      return { user, modal }
    }

    it('adjust: 50 means 50 kg, sent as 50000 g', async () => {
      vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue({
        id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
        type: 'receipt', quantity_delta: 50000, reason: '', occurred_at: '', created_at: '',
      })
      const { user, modal } = await openModal(/adjust/i, 'Adjust stock')

      expect(within(modal).getByLabelText(/quantity/i).closest('div')).toHaveTextContent('(kg)')
      await user.type(within(modal).getByLabelText(/quantity/i), '50')
      await user.click(within(modal).getByRole('button', { name: /record/i }))

      await waitFor(() => expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        quantity_delta: 50000,
      })))
    })

    it('adjust: half a kilo is 500 g', async () => {
      vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue({
        id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
        type: 'receipt', quantity_delta: 500, reason: '', occurred_at: '', created_at: '',
      })
      const { user, modal } = await openModal(/adjust/i, 'Adjust stock')

      await user.type(within(modal).getByLabelText(/quantity/i), '0.5')
      await user.click(within(modal).getByRole('button', { name: /record/i }))

      await waitFor(() => expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        quantity_delta: 500,
      })))
    })

    it('recount: counted kg sent as grams', async () => {
      vi.mocked(inventoryApi.recordRecount).mockResolvedValue({
        id: 'mv-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: null,
        type: 'adjustment', quantity_delta: 0, reason: '', occurred_at: '', created_at: '',
      })
      const { user, modal } = await openModal(/recount/i, 'Recount stock')

      await user.type(within(modal).getByLabelText(/counted/i), '12.5')
      await user.click(within(modal).getByRole('button', { name: /record|save/i }))

      await waitFor(() => expect(inventoryApi.recordRecount).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        counted_quantity: 12500,
      })))
    })

    it('damaged/lost: kg sent as grams', async () => {
      vi.mocked(inventoryApi.markDamagedOrLost).mockResolvedValue({} as never)
      const { user, modal } = await openModal(/damaged\/lost/i, 'Mark damaged / lost')

      await user.type(within(modal).getByLabelText(/quantity/i), '1.2')
      await user.click(within(modal).getByRole('button', { name: /write off/i }))

      await waitFor(() => expect(inventoryApi.markDamagedOrLost).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        quantity: 1200,
      })))
    })
  })

  describe('Split into packages (scale-sold weight pool)', () => {
    const poolSku = { ...sku, unit_type: 'kilo' as const, pricing_mode: 'per_weight' as const, scale_code: '2994721', price_per_kilo_minor_units: 29990 }

    beforeEach(() => {
      vi.mocked(pmsApi.getProduct).mockResolvedValue({ product, variants: [{ ...detail.variants[0], skus: [poolSku] }] })
      // A weight pool's stock is in grams -- 5 kg left in LOT-1.
      vi.mocked(inventoryApi.listBatches).mockResolvedValue([{ ...batch, quantity: 5000 }])
      vi.mocked(pmsApi.packWeightPortions).mockResolvedValue({ lines: [
        { sku_id: 'sku-380', sku_code: 'WIDGET-1-380G', barcode: 'x', price_minor_units: 11396, currency_code: 'USD', weight_grams: 380, quantity: 2, created: true },
      ] })
    })

    it('packs from the toolbar, then reloads the product once the summary is closed', async () => {
      const user = userEvent.setup()
      renderAt(<Inventory />, '/inventory')
      await user.click(await screen.findByText('Widget'))
      await screen.findByText('WIDGET-1')
      const loadsBefore = vi.mocked(pmsApi.getProduct).mock.calls.length

      await user.click(screen.getByRole('button', { name: /Split into packages/i }))
      const modal = (await screen.findByText('Split into packages', { selector: 'h3' })).closest('div')!.parentElement!
      await within(modal).findByRole('option', { name: /LOT-1/ })
      await user.clear(within(modal).getByLabelText('Packages'))
      await user.type(within(modal).getByLabelText('Packages'), '2')
      await user.type(within(modal).getByLabelText('Weight (g)'), '380{Enter}')
      await user.click(within(modal).getByRole('button', { name: 'Create packages' }))

      await waitFor(() => expect(pmsApi.packWeightPortions).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        lines: [{ weight_grams: 380, quantity: 2 }],
      })))
      const summary = (await screen.findByText('Packages created', { selector: 'h3' })).closest('div')!.parentElement!
      expect(vi.mocked(pmsApi.getProduct).mock.calls.length).toBe(loadsBefore)

      await user.click(within(summary).getAllByRole('button', { name: 'Close' }).slice(-1)[0])
      await waitFor(() => expect(vi.mocked(pmsApi.getProduct).mock.calls.length).toBeGreaterThan(loadsBefore))
    })

    it('is offered in the lot-row chooser, preselecting that lot', async () => {
      const user = userEvent.setup()
      renderAt(<Inventory />, '/inventory')
      await user.click(await screen.findByText('Widget'))
      await user.click(await screen.findByText('LOT-1'))
      const chooser = (await screen.findByText('LOT-1', { selector: 'h3' })).closest('div')!.parentElement!

      await user.click(within(chooser).getByRole('button', { name: 'Split into packages' }))

      const modal = (await screen.findByText('Split into packages', { selector: 'h3' })).closest('div')!.parentElement!
      await within(modal).findByRole('option', { name: /LOT-1/ })
      expect((within(modal).getByLabelText('From lot') as HTMLSelectElement).value).toBe('wh-1|batch-1')
    })
  })

  it('does not offer Split case in the row chooser for an ordinary SKU', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await user.click(await screen.findByText('LOT-1'))

    const chooserTitle = await screen.findByText('LOT-1', { selector: 'h3' })
    const chooser = chooserTitle.closest('div')!.parentElement!
    expect(within(chooser).queryByRole('button', { name: /Split case/ })).not.toBeInTheDocument()
  })

  it('Split case from a clicked batch row of a case SKU locks warehouse/batch and splits from that exact batch', async () => {
    const caseSku = { ...sku, case_of_sku_id: 'sku-unit-1', units_per_case: 36 }
    vi.mocked(pmsApi.getProduct).mockResolvedValue({ product, variants: [{ ...detail.variants[0], skus: [caseSku] }] })
    vi.mocked(inventoryApi.splitCaseIntoUnits).mockResolvedValue({
      case_out: { id: 'mv-out', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1', type: 'split_out', quantity_delta: -1, reason: '', occurred_at: '', created_at: '' },
      unit_in: { id: 'mv-in', tenant_id: 't1', sku_id: 'sku-unit-1', warehouse_id: 'wh-1', batch_id: 'unit-batch-1', type: 'split_in', quantity_delta: 36, reason: '', occurred_at: '', created_at: '' },
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await user.click(await screen.findByText('LOT-1'))
    const chooserTitle = await screen.findByText('LOT-1', { selector: 'h3' })
    const chooser = chooserTitle.closest('div')!.parentElement!
    await user.click(within(chooser).getByRole('button', { name: 'Split case into units' }))

    const dialog = await screen.findByText('Split case into units', { selector: 'h3' })
    const modal = dialog.closest('div')!.parentElement!
    expect(within(modal).queryByLabelText(/warehouse/i)).not.toBeInTheDocument()
    expect(within(modal).queryByLabelText(/batch/i)).not.toBeInTheDocument()
    expect(within(modal).getByText('Main DC')).toBeInTheDocument()
    expect(within(modal).getByText('LOT-1')).toBeInTheDocument()

    await user.type(within(modal).getByLabelText(/cases to split/i), '1')
    await user.click(within(modal).getByRole('button', { name: /^Split$/ }))

    await waitFor(() => {
      expect(inventoryApi.splitCaseIntoUnits).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', batch_id: 'batch-1', cases_to_split: 1,
      }))
    })
  })

  it("the unscoped Split case modal only offers batches in the selected warehouse", async () => {
    const caseSku = { ...sku, case_of_sku_id: 'sku-unit-1', units_per_case: 36 }
    vi.mocked(pmsApi.getProduct).mockResolvedValue({ product, variants: [{ ...detail.variants[0], skus: [caseSku] }] })
    vi.mocked(inventoryApi.listWarehouses).mockResolvedValue([warehouse, { ...warehouse, id: 'wh-2', name: 'Overflow' }])
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([batch, { ...batch, id: 'batch-2', warehouse_id: 'wh-2', lot_number: 'LOT-2' }])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-2')
    await user.click(screen.getByRole('button', { name: /Split case/i }))

    const dialog = await screen.findByText('Split case into units', { selector: 'h3' })
    const modal = dialog.closest('div')!.parentElement!
    const batchSelect = within(modal).getByLabelText(/batch/i)
    expect(within(batchSelect).getByRole('option', { name: 'LOT-1' })).toBeInTheDocument()
    expect(within(batchSelect).queryByRole('option', { name: 'LOT-2' })).not.toBeInTheDocument()

    await user.selectOptions(batchSelect, 'batch-1')
    await user.selectOptions(within(modal).getByLabelText(/warehouse/i), 'wh-2')
    expect(within(batchSelect).getByRole('option', { name: 'LOT-2' })).toBeInTheDocument()
    expect(within(batchSelect).queryByRole('option', { name: 'LOT-1' })).not.toBeInTheDocument()
    expect((batchSelect as HTMLSelectElement).value).toBe('')
  })

  it('clicking a row action icon (History/Edit/Delete) does not open the row chooser', async () => {
    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByLabelText(/Edit batch/))

    expect(await screen.findByText('Edit batch')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Adjust (add/remove)' })).not.toBeInTheDocument()
  })
})

describe('Product-level movement history (account book across all SKUs)', () => {
  it('clicking History on the collapsed product row opens a page without expanding it', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')

    await user.click(screen.getByRole('button', { name: 'View full movement history' }))

    expect(await screen.findByText('Movement History')).toBeInTheDocument()
    expect(screen.queryByText('WIDGET-1')).not.toBeInTheDocument() // row was never expanded
  })

  it('merges movements across every SKU of the product, sorted newest first, with a running balance', async () => {
    const twoSKUDetail: ProductDetail = {
      product,
      variants: [
        { id: 'var-1', tenant_id: 't1', product_id: 'prod-1', name: 'Small', position: 0, created_at: '', updated_at: '', skus: [sku] },
        {
          id: 'var-2', tenant_id: 't1', product_id: 'prod-1', name: 'Large', position: 1, created_at: '', updated_at: '',
          skus: [{ ...sku, id: 'sku-2', sku_code: 'WIDGET-2' }],
        },
      ],
    }
    vi.mocked(pmsApi.getProduct).mockResolvedValue(twoSKUDetail)
    vi.mocked(inventoryApi.listStockMovements).mockImplementation(async (_token, skuId) => {
      if (skuId === 'sku-1') {
        return [
          { id: 'm1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', type: 'receipt', quantity_delta: 10, reason: '', occurred_at: '2026-08-01T00:00:00Z', created_at: '' },
        ]
      }
      return [
        { id: 'm2', tenant_id: 't1', sku_id: 'sku-2', warehouse_id: 'wh-1', type: 'sale', quantity_delta: -3, reason: '', occurred_at: '2026-08-02T00:00:00Z', created_at: '' },
      ]
    })

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')

    await user.click(screen.getByRole('button', { name: 'View full movement history' }))
    await screen.findByText('Movement History')

    const rows = (await screen.findAllByRole('row')).slice(1) // drop header row
    expect(rows).toHaveLength(2)
    // Newest first: the sku-2 sale (Aug 2) comes before the sku-1 receipt (Aug 1).
    expect(rows[0].textContent).toContain('WIDGET-2')
    expect(rows[0].textContent).toContain('-3')
    expect(rows[0].textContent).toContain('7') // running balance: 10 - 3
    expect(rows[1].textContent).toContain('WIDGET-1')
    expect(rows[1].textContent).toContain('+10')
    expect(rows[1].textContent).toContain('10') // running balance after the first (oldest) movement
  })

  it('shows an empty state when the product has no movements', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')
    await user.click(screen.getByRole('button', { name: 'View full movement history' }))

    expect(await screen.findByText('No stock movements recorded for this product yet.')).toBeInTheDocument()
  })

  it('Back returns to the product list', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')
    await user.click(screen.getByRole('button', { name: 'View full movement history' }))
    await screen.findByText('Movement History')

    await user.click(screen.getByRole('button', { name: /Inventory/ }))

    expect(await screen.findByText('Widget')).toBeInTheDocument()
    expect(screen.queryByText('Movement History')).not.toBeInTheDocument()
  })
})

describe('Per-batch movement history', () => {
  it('clicking the history icon on a batch row opens a page scoped to just that batch', async () => {
    const movement: StockMovement = {
      id: 'movement-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1',
      type: 'receipt', quantity_delta: 6, reason: 'restock', occurred_at: '2026-08-01T00:00:00Z', created_at: '',
    }
    vi.mocked(inventoryApi.listBatchMovements).mockResolvedValue([movement])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByRole('button', { name: /View movement history for batch LOT-1/ }))

    expect(await screen.findByText('Batch Movement History')).toBeInTheDocument()
    expect(inventoryApi.listBatchMovements).toHaveBeenCalledWith('test-token', 'batch-1')
    expect(screen.getByText('Receipt')).toBeInTheDocument()
    expect(screen.getByText('+6')).toBeInTheDocument()
    expect(screen.getByText('restock')).toBeInTheDocument()
    // Not the SKU-wide history endpoint -- this is the batch-scoped one.
    expect(inventoryApi.listStockMovements).not.toHaveBeenCalled()
  })

  it('does not show a history button on the general ledger row', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: '', lot_number: '', is_general_ledger: true, quantity: 0 },
    ])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('General ledger')

    expect(screen.queryByLabelText(/View movement history for batch/)).not.toBeInTheDocument()
  })

  it('Back returns to the product list', async () => {
    vi.mocked(inventoryApi.listBatchMovements).mockResolvedValue([])

    const user = userEvent.setup()
    renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('LOT-1')

    await user.click(screen.getByRole('button', { name: /View movement history for batch LOT-1/ }))
    await screen.findByText('Batch Movement History')

    await user.click(screen.getByRole('button', { name: /Inventory/ }))
    expect(await screen.findByText('Widget')).toBeInTheDocument()
    expect(screen.queryByText('Batch Movement History')).not.toBeInTheDocument()
  })
})

describe('Expired batch review queue', () => {
  const expiredBatch: ExpiredBatchReview = {
    batch_id: 'batch-2', sku_id: 'sku-1', sku_code: 'WIDGET-1', product_name: 'Widget',
    warehouse_id: 'wh-1', warehouse_name: 'Main DC', lot_number: 'LOT-2',
    expiry_date: '2026-07-01T00:00:00Z', quantity: 4,
  }

  it('shows no entry button when nothing is pending review', async () => {
    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')

    expect(screen.queryByText(/Expired batches/)).not.toBeInTheDocument()
  })

  it('the Damaged / Lost / Discarded entry is always reachable, even with nothing pending review, and opens straight to the Discarded tab', async () => {
    vi.mocked(inventoryApi.listDiscards).mockResolvedValue({ discards: [], total: 0 })

    renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')
    expect(screen.queryByText(/Expired batches/)).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: /Damaged \/ lost \/ discarded/ }))

    expect(await screen.findByText('Expiry & discards')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Discarded' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows a badge button with the count when batches are pending review, opens the queue on click', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])

    renderAt(<Inventory />, '/inventory')
    const badge = await screen.findByRole('button', { name: /Expired batches \(1\)/ })
    await userEvent.click(badge)

    expect(await screen.findByText('Expiry & discards')).toBeInTheDocument()
    expect(screen.getByText('WIDGET-1')).toBeInTheDocument()
    expect(screen.getByText('LOT-2')).toBeInTheDocument()
  })

  it('Discard opens a modal, Confirm calls the API, and removes the batch from the queue', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches)
      .mockResolvedValueOnce([expiredBatch])
      .mockResolvedValue([])
    vi.mocked(inventoryApi.discardBatch).mockResolvedValue({
      id: 'discard-1', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-2',
      movement_id: 'move-1', type: 'lost', quantity: 4, reason: 'expired', has_photo: false, discarded_by: '',
      discarded_at: '2026-08-17T00:00:00Z', created_at: '2026-08-17T00:00:00Z',
    })

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('LOT-2')

    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    await userEvent.type(await screen.findByLabelText('Reason'), 'expired')
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(inventoryApi.discardBatch).toHaveBeenCalledWith('test-token', 'sku-1', {
      warehouse_id: 'wh-1', batch_id: 'batch-2', quantity: 4, reason: 'expired', photo: undefined,
    }))
    expect(await screen.findByText('No expired batches pending review.')).toBeInTheDocument()
  })

  it('Discard modal Cancel closes without calling the API', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('LOT-2')

    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))

    expect(screen.queryByLabelText('Reason')).not.toBeInTheDocument()
    expect(inventoryApi.discardBatch).not.toHaveBeenCalled()
  })

  it('Extend opens a date field, Confirm calls the API with the chosen date', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches)
      .mockResolvedValueOnce([expiredBatch])
      .mockResolvedValue([])
    vi.mocked(inventoryApi.extendBatchExpiry).mockResolvedValue(null)

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('LOT-2')

    await userEvent.click(screen.getByRole('button', { name: 'Extend' }))
    await userEvent.type(await screen.findByLabelText('New expiry date'), '2026-12-01')
    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(inventoryApi.extendBatchExpiry).toHaveBeenCalledWith('test-token', 'batch-2', { new_expiry_date: '2026-12-01' }))
  })

  it('Dismiss calls the API and removes the batch from the queue without a confirm prompt', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches)
      .mockResolvedValueOnce([expiredBatch])
      .mockResolvedValue([])
    vi.mocked(inventoryApi.dismissExpiredBatch).mockResolvedValue(null)

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('LOT-2')

    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))

    await waitFor(() => expect(inventoryApi.dismissExpiredBatch).toHaveBeenCalledWith('test-token', 'batch-2'))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('shows an error if discard fails', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])
    vi.mocked(inventoryApi.discardBatch).mockRejectedValue(new Error('insufficient stock'))

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('LOT-2')

    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Confirm' }))

    expect(await screen.findByText('insufficient stock')).toBeInTheDocument()
  })

  it('Back returns to the product list', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await screen.findByText('Expiry & discards')

    await userEvent.click(screen.getByRole('button', { name: /Inventory/ }))

    expect(await screen.findByText('Widget')).toBeInTheDocument()
  })

  it('Expiring soon tab lists close-to-expiry batches and can discard one', async () => {
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])
    const window = { window_days: 30, min_days_left: 16, from: '2026-08-31', to: '2026-09-14', open_count: 1, acknowledged_count: 0 }
    vi.mocked(closeToExpiryApi.listCloseToExpiry).mockResolvedValue({
      today: '2026-08-15', window, windows: [window], page: 1, per_page: 50, total: 1,
      items: [{
        batch_id: 'batch-3', sku_id: 'sku-2', sku_code: 'GADGET-1', product_id: 'p-2', product_name: 'Gadget',
        warehouse_id: 'wh-1', warehouse_name: 'Main DC', lot_number: 'LOT-3', image_url: '',
        expiry_date: '2026-09-01', days_left: 17, quantity: 7, price_minor_units: 999, currency_code: 'EUR',
      }],
    })
    vi.mocked(inventoryApi.discardBatch).mockResolvedValue({
      id: 'discard-2', tenant_id: 't1', sku_id: 'sku-2', warehouse_id: 'wh-1', batch_id: 'batch-3',
      movement_id: 'move-2', type: 'lost', quantity: 7, reason: '', has_photo: false, discarded_by: '',
      discarded_at: '2026-08-17T00:00:00Z', created_at: '2026-08-17T00:00:00Z',
    })

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Expiring soon' }))

    expect(await screen.findByText('GADGET-1')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(inventoryApi.discardBatch).toHaveBeenCalledWith('test-token', 'sku-2', {
      warehouse_id: 'wh-1', batch_id: 'batch-3', quantity: 7, reason: '', photo: undefined,
    }))
    await waitFor(() => expect(closeToExpiryApi.listCloseToExpiry).toHaveBeenCalledTimes(2))
  })

  it('Discarded tab shows the report, including a photo thumbnail when present', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:discard-photo')
    URL.revokeObjectURL = vi.fn()
    vi.mocked(inventoryApi.fetchDiscardPhoto).mockResolvedValue(new Blob(['png'], { type: 'image/png' }))
    vi.mocked(inventoryApi.listPendingExpiredBatches).mockResolvedValue([expiredBatch])
    vi.mocked(inventoryApi.listDiscards).mockResolvedValue({
      discards: [{
        id: 'discard-1', tenant_id: 't1', sku_id: 'sku-2', sku_code: 'GADGET-1', product_name: 'Gadget',
        warehouse_id: 'wh-1', warehouse_name: 'Main DC', batch_id: 'batch-3', lot_number: 'LOT-3',
        movement_id: 'move-1', type: 'lost', quantity: 3, reason: 'expired', has_photo: true,
        discarded_by: 'user-1', discarded_at: '2026-08-15T00:00:00Z', created_at: '2026-08-15T00:00:00Z',
      }],
      total: 1,
    })

    renderAt(<Inventory />, '/inventory')
    await userEvent.click(await screen.findByRole('button', { name: /Expired batches \(1\)/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Discarded' }))

    expect(await screen.findByText('GADGET-1')).toBeInTheDocument()
    expect(screen.getByText('Gadget')).toBeInTheDocument()
    expect(screen.getByText('expired')).toBeInTheDocument()
    expect(await screen.findByRole('img', { name: 'Gadget discard photo' })).toHaveAttribute('src', 'blob:discard-photo')
    expect(inventoryApi.fetchDiscardPhoto).toHaveBeenCalledWith('test-token', 'discard-1')
  })
})

describe('Inventory URLs (refresh + Back)', () => {
  it('SKU history pushes its URL, which reloads the same history on its own', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])
    const user = userEvent.setup()
    const { router, unmount } = renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')
    await user.click(screen.getByRole('button', { name: /^History$/ }))
    expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/history')
    unmount()

    vi.mocked(inventoryApi.listStockMovements).mockClear()
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/history')
    expect(await screen.findByText('Movement History')).toBeInTheDocument()
    await waitFor(() => expect(inventoryApi.listStockMovements).toHaveBeenCalledWith('test-token', 'sku-1'))
  })

  it('/inventory/products/:id/history opens the product history on load', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/history')
    expect(await screen.findByText('Movement History')).toBeInTheDocument()
    await waitFor(() => expect(pmsApi.getProduct).toHaveBeenCalledWith('test-token', 'prod-1'))
  })

  it('/inventory/products/:p/skus/:s/batches/:b/history opens the batch history on load', async () => {
    vi.mocked(inventoryApi.listBatchMovements).mockResolvedValue([])
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/batches/batch-1/history')
    expect(await screen.findByText('Batch Movement History')).toBeInTheDocument()
    await waitFor(() => expect(inventoryApi.listBatchMovements).toHaveBeenCalledWith('test-token', 'batch-1'))
  })

  it('browser Back from a history page returns to the list', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])
    const user = userEvent.setup()
    const { router } = renderAt(<Inventory />, '/inventory')
    await screen.findByText('Widget')
    await user.click(screen.getByRole('button', { name: 'View full movement history' }))
    await screen.findByText('Movement History')

    await act(() => router.navigate(-1))
    expect(router.state.location.pathname).toBe('/inventory')
    expect(await screen.findByText('Widget')).toBeInTheDocument()
  })

  it('an unknown SKU in a history URL shows not-found', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/nope/history')
    expect(await screen.findByText('SKU not found')).toBeInTheDocument()
  })

  it('search, page and stock filter are read from the URL', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory?q=wid&page=2&stock=out')
    await waitFor(() => expect(pmsApi.listProducts).toHaveBeenCalledWith('test-token', expect.objectContaining({ page: 2, search: 'wid', stock: 'out' })))
  })

  it('/inventory/expiry opens the expiry review, tab in ?tab=', async () => {
    const { router } = renderAt(<Inventory />, '/inventory', '/inventory/expiry?tab=discarded')
    await waitFor(() => expect(inventoryApi.listDiscards).toHaveBeenCalled())
    expect(router.state.location.pathname).toBe('/inventory/expiry')
  })
})

describe('Inventory rows and SKU actions in the URL', () => {
  it('expanding a product writes ?open=, and loading that URL shows it expanded', async () => {
    const user = userEvent.setup()
    const { router, unmount } = renderAt(<Inventory />, '/inventory')
    await user.click(await screen.findByText('Widget'))
    await screen.findByText('WIDGET-1')
    expect(router.state.location.search).toBe('?open=prod-1')
    unmount()

    renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
    expect(await screen.findByText('WIDGET-1')).toBeInTheDocument()
  })

  it('an SKU action pushes its URL (keeping the list query) and Back closes the modal, row still open', async () => {
    const user = userEvent.setup()
    const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
    await screen.findByText('WIDGET-1')
    await user.click(screen.getByRole('button', { name: /^Adjust$/ }))
    expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/adjust')
    expect(router.state.location.search).toBe('?open=prod-1')
    expect(await screen.findByText('Adjust stock')).toBeInTheDocument()

    await act(() => router.navigate(-1))
    await waitFor(() => expect(screen.queryByText('Adjust stock')).not.toBeInTheDocument())
    expect(screen.getByText('WIDGET-1')).toBeInTheDocument()
  })

  describe('stock page', () => {
    beforeEach(() => {
      vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([{
        id: 'mv-9', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1',
        type: 'receipt', quantity_delta: 10, reason: 'Received — first delivery', occurred_at: '2026-01-02T10:00:00Z', created_at: '',
      }])
    })

    it('the panel opens the stock page at its own URL', async () => {
      const user = userEvent.setup()
      const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
      await screen.findByText('WIDGET-1')
      await user.click(screen.getByRole('button', { name: 'Stock page' }))
      expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/stock')
      expect(await screen.findByRole('heading', { name: 'Adjust stock' })).toBeInTheDocument()
    })

    it('loads from its URL, shows every place as a choice and the recent movements', async () => {
      renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/stock')
      expect(await screen.findByRole('radio', { name: /LOT-1/ })).toBeInTheDocument()
      expect(screen.getByText(/Received — first delivery/)).toBeInTheDocument()
    })

    it('records a change and refreshes the recent movements', async () => {
      vi.mocked(inventoryApi.recordStockMovement).mockResolvedValue({
        id: 'mv-10', tenant_id: 't1', sku_id: 'sku-1', warehouse_id: 'wh-1', batch_id: 'batch-1',
        type: 'sale', quantity_delta: -2, reason: 'Sold', occurred_at: '', created_at: '',
      })
      const user = userEvent.setup()
      renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/stock?batch=batch-1')
      expect(await screen.findByRole('radio', { name: /LOT-1/ })).toBeChecked()
      await user.click(screen.getByRole('button', { name: 'Remove' }))
      await user.type(screen.getByLabelText('Quantity'), '2')
      await user.click(screen.getByRole('button', { name: 'Record change' }))
      await waitFor(() => expect(inventoryApi.recordStockMovement).toHaveBeenCalledWith('test-token', 'sku-1', expect.objectContaining({
        warehouse_id: 'wh-1', batch_id: 'batch-1', type: 'sale', quantity_delta: -2,
      })))
      expect(await screen.findByRole('status')).toHaveTextContent('Recorded')
      await waitFor(() => expect(inventoryApi.listStockMovements).toHaveBeenCalledTimes(2))
    })

    it('the modal hands over to the page, keeping the batch scope, and Back returns to the list', async () => {
      const user = userEvent.setup()
      const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
      await screen.findByText('WIDGET-1')
      await user.click(screen.getByRole('button', { name: /^Adjust$/ }))
      await user.click(await screen.findByRole('button', { name: 'Open full page' }))
      expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/stock')
      expect(router.state.historyAction).toBe('REPLACE')
      await screen.findByRole('heading', { name: 'Adjust stock' })
      await act(() => router.navigate(-1))
      await waitFor(() => expect(router.state.location.pathname).toBe('/inventory'))
    })

    it('removing offers the write-off instead for damaged or lost stock', async () => {
      const user = userEvent.setup()
      const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
      await screen.findByText('WIDGET-1')
      await user.click(screen.getByRole('button', { name: /^Adjust$/ }))
      await user.click(await screen.findByRole('button', { name: 'Remove' }))
      await user.click(screen.getByRole('button', { name: 'Write it off' }))
      expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/damaged-lost')
    })

    it('an unknown SKU says so', async () => {
      renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/nope/stock')
      expect(await screen.findByText(/not found/i)).toBeInTheDocument()
    })
  })

  it('loading an action URL opens the list with that product expanded and the modal on top', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/recount')
    expect(await screen.findByText('Recount stock')).toBeInTheDocument()
    expect(screen.getByText('WIDGET-1')).toBeInTheDocument()
  })

  it('a batch row opens /choose?batch=, and picking an action replaces it, keeping the batch scope', async () => {
    const user = userEvent.setup()
    const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
    await user.click(await screen.findByText('LOT-1'))
    expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/choose')
    expect(new URLSearchParams(router.state.location.search).get('batch')).toBe('batch-1')

    const chooser = (await screen.findByText('LOT-1', { selector: 'h3' })).closest('div')!.parentElement!
    await user.click(within(chooser).getByRole('button', { name: 'Recount' }))
    expect(router.state.location.pathname).toBe('/inventory/products/prod-1/skus/sku-1/recount')
    expect(router.state.historyAction).toBe('REPLACE')
    const modal = (await screen.findByText('Recount stock')).closest('div')!.parentElement!
    expect(within(modal).getByText('LOT-1')).toBeInTheDocument()
  })

  it('a batch-scoped action URL reopens locked to that batch on load', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/adjust?batch=batch-1')
    const modal = (await screen.findByText('Adjust stock')).closest('div')!.parentElement!
    expect(within(modal).queryByLabelText(/batch/i)).not.toBeInTheDocument()
    expect(within(modal).getByText('LOT-1')).toBeInTheDocument()
  })

  it('the general ledger row is scoped by ?ledger=<warehouseId>', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([{ ...batch, id: '', lot_number: '', is_general_ledger: true, quantity: 0 }])
    const user = userEvent.setup()
    const { router } = renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1')
    await user.click(await screen.findByText('General ledger'))
    expect(new URLSearchParams(router.state.location.search).get('ledger')).toBe('wh-1')
    expect(await screen.findByText('General ledger', { selector: 'h3' })).toBeInTheDocument()
  })

  it('/edit-batch?batch= opens the batch editor prefilled', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/edit-batch?batch=batch-1')
    expect(await screen.findByText('Edit batch')).toBeInTheDocument()
    expect(screen.getByDisplayValue('LOT-1')).toBeInTheDocument()
  })

  it('"show zero-stock batches" lives in ?allBatches=', async () => {
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([
      { ...batch, id: 'batch-empty', lot_number: 'LOT-EMPTY', quantity: 0 },
      { ...batch, id: 'batch-2', lot_number: 'LOT-2', quantity: 5 },
    ])
    renderAt(<Inventory />, '/inventory', '/inventory?open=prod-1&allBatches=sku-1')
    expect(await screen.findByText('LOT-EMPTY')).toBeInTheDocument()
  })

  it('an action URL for a product not on the current list page still opens it', async () => {
    vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [], total: 0 })
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/sku-1/adjust')
    expect(await screen.findByText('Adjust stock')).toBeInTheDocument()
  })

  it('an action URL naming an unknown SKU shows not-found', async () => {
    renderAt(<Inventory />, '/inventory', '/inventory/products/prod-1/skus/nope/adjust')
    expect(await screen.findByText('SKU not found')).toBeInTheDocument()
  })
})
