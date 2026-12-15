import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../suppliers/api', () => ({ getSupplier: vi.fn() }))
vi.mock('../../pms/api', () => ({ getProduct: vi.fn(), getSKUSummary: vi.fn() }))
vi.mock('../../inventory/api', () => ({ getSKUStockLevel: vi.fn() }))
vi.mock('../../procurement/api', () => ({ getPurchaseOrder: vi.fn() }))
vi.mock('../../customers/api', () => ({ getCustomer: vi.fn() }))

import * as suppliers from '../../suppliers/api'
import * as pms from '../../pms/api'
import * as inventory from '../../inventory/api'
import * as procurement from '../../procurement/api'
import * as customers from '../../customers/api'
import { forgetSummaries, loadSummary } from '../summaries'
import { invalidateEntity } from '../entityCache'

const supplier = { id: 's-1', name: 'Beispiel GmbH', status: 'active', email: 'info@example.com' }

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

describe('entity summaries', () => {
  it('loads one supplier, not the whole list', async () => {
    vi.mocked(suppliers.getSupplier).mockResolvedValue(supplier as never)

    const s = await loadSummary('t', 'supplier', 's-1')

    expect(suppliers.getSupplier).toHaveBeenCalledWith('t', 's-1')
    expect(s.title).toBe('Beispiel GmbH')
  })

  it('names the supplier of a purchase order', async () => {
    vi.mocked(procurement.getPurchaseOrder).mockResolvedValue({ purchase_order: { id: 'po-1', supplier_id: 's-1', status: 'draft', created_at: '2026-11-01' } } as never)
    vi.mocked(suppliers.getSupplier).mockResolvedValue(supplier as never)

    const s = await loadSummary('t', 'purchase-order', 'po-1')

    expect(s.facts).toContainEqual({ label: 'supplier', kind: 'text', value: 'Beispiel GmbH' })
  })

  it('uses the suggested supplier name while none is picked', async () => {
    vi.mocked(procurement.getPurchaseOrder).mockResolvedValue({ purchase_order: { id: 'po-1', supplier_id: null, suggested_supplier_name: 'Example Shop B.V.', status: 'draft' } } as never)

    const s = await loadSummary('t', 'purchase-order', 'po-1')

    expect(s.facts).toContainEqual({ label: 'supplier', kind: 'text', value: 'Example Shop B.V.' })
    expect(suppliers.getSupplier).not.toHaveBeenCalled()
  })

  const product = {
    product: { id: 'p-1', name: 'Carne Seca', status: 'active' },
    variants: [
      { id: 'v-1', skus: [{ id: 'sku-1', sku_code: 'A', price_minor_units: 500, currency_code: 'EUR', unit_type: 'unit' }] },
      { id: 'v-2', skus: [{ id: 'sku-2', sku_code: 'B', price_minor_units: 700, currency_code: 'EUR', unit_type: 'unit' }] },
      { id: 'v-3', skus: [{ id: 'sku-3', sku_code: 'C', price_minor_units: 900, currency_code: 'EUR', unit_type: 'kilo' }] },
    ],
  }

  it('adds stock across the product’s SKUs when asked, leaving out weight pools', async () => {
    vi.mocked(pms.getProduct).mockResolvedValue(product as never)
    vi.mocked(inventory.getSKUStockLevel).mockImplementation(async (_t, id) => ({ sku_id: id, total: id === 'sku-1' ? 4 : 6, syncable: id === 'sku-1' ? 3 : 5 }))

    const s = await loadSummary('t', 'product', 'p-1', { stock: true })

    expect(inventory.getSKUStockLevel).toHaveBeenCalledTimes(2)
    expect(s.facts).toContainEqual({ label: 'inStock', kind: 'text', value: '10' })
    expect(s.facts).toContainEqual({ label: 'available', kind: 'text', value: '8' })
  })

  it('leaves stock out while the warehouse is off', async () => {
    vi.mocked(pms.getProduct).mockResolvedValue(product as never)

    const s = await loadSummary('t', 'product', 'p-1')

    expect(inventory.getSKUStockLevel).not.toHaveBeenCalled()
    expect(s.facts.map(f => f.label)).not.toContain('inStock')
  })

  const sku = {
    id: 'sku-1', sku_code: 'FAR-500', product_id: 'p-1', product_name: 'Farofa', variant_id: 'v-1', variant_name: '500 g',
    unit_type: 'unit', price_minor_units: 450, sale_price_minor_units: 400, currency_code: 'EUR',
  }

  it('describes a SKU by its product, code, variant and price', async () => {
    vi.mocked(pms.getSKUSummary).mockResolvedValue(sku as never)

    const s = await loadSummary('t', 'sku', 'sku-1')

    expect(pms.getSKUSummary).toHaveBeenCalledWith('t', 'sku-1')
    expect(s.title).toBe('Farofa')
    expect(s.facts).toEqual([
      { label: 'sku', kind: 'text', value: 'FAR-500' },
      { label: 'variant', kind: 'text', value: '500 g' },
      { label: 'price', kind: 'money', minor: 450, currency: 'EUR' },
      { label: 'salePrice', kind: 'money', minor: 400, currency: 'EUR' },
    ])
    expect(inventory.getSKUStockLevel).not.toHaveBeenCalled()
  })

  it('adds a SKU’s stock when asked', async () => {
    vi.mocked(pms.getSKUSummary).mockResolvedValue(sku as never)
    vi.mocked(inventory.getSKUStockLevel).mockResolvedValue({ sku_id: 'sku-1', total: 7, syncable: 5 } as never)

    const s = await loadSummary('t', 'sku', 'sku-1', { stock: true })

    expect(inventory.getSKUStockLevel).toHaveBeenCalledWith('t', 'sku-1')
    expect(s.facts).toContainEqual({ label: 'inStock', kind: 'text', value: '7' })
    expect(s.facts).toContainEqual({ label: 'available', kind: 'text', value: '5' })
  })

  it('leaves a weight pool’s grams out of a SKU’s card', async () => {
    vi.mocked(pms.getSKUSummary).mockResolvedValue({ ...sku, unit_type: 'kilo', variant_name: '', sale_price_minor_units: null } as never)

    const s = await loadSummary('t', 'sku', 'sku-1', { stock: true })

    expect(inventory.getSKUStockLevel).not.toHaveBeenCalled()
    expect(s.facts.map(f => f.label)).toEqual(['sku', 'price'])
  })

  it('loads a record again after it was saved', async () => {
    vi.mocked(customers.getCustomer).mockResolvedValueOnce({ id: 'c-1', display_name: 'Old', email: '' } as never)
      .mockResolvedValueOnce({ id: 'c-1', display_name: 'New', email: '' } as never)

    expect((await loadSummary('t', 'customer', 'c-1')).title).toBe('Old')
    expect((await loadSummary('t', 'customer', 'c-1')).title).toBe('Old')
    invalidateEntity('customer', 'c-1')
    expect((await loadSummary('t', 'customer', 'c-1')).title).toBe('New')
  })
})
