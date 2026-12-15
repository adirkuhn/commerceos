import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../inventory/api', () => ({ getWarehouse: vi.fn(), getBatch: vi.fn() }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn() }))

import * as inventory from '../../inventory/api'
import * as pms from '../../pms/api'
import type { Batch, Warehouse } from '../../inventory/types'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

const warehouse: Warehouse = {
  id: 'w-1', tenant_id: 't-1', name: 'Main store', address1: 'Example street 1', address2: 'Unit 2', city: 'Utrecht', province: '',
  zip: '1234 AB', country: 'NL', phone: '+31 30 000 0000', active: true, created_at: '', updated_at: '',
}

describe('warehouse summary', () => {
  it('names the warehouse with whether it is in use, its address, country and phone', async () => {
    vi.mocked(inventory.getWarehouse).mockResolvedValue(warehouse)

    const s = await loadSummary('t', 'warehouse', 'w-1')

    expect(inventory.getWarehouse).toHaveBeenCalledWith('t', 'w-1')
    expect(s).toEqual({
      title: 'Main store', status: 'active',
      facts: [
        { label: 'address', kind: 'text', value: 'Example street 1, Unit 2' },
        { label: 'city', kind: 'text', value: '1234 AB Utrecht' },
        { label: 'country', kind: 'text', value: 'NL' },
        { label: 'phone', kind: 'text', value: '+31 30 000 0000' },
      ],
    })
  })

  it('says a warehouse is out of use and leaves out what it has no value for', async () => {
    vi.mocked(inventory.getWarehouse).mockResolvedValue({ ...warehouse, active: false, address1: '', address2: '', zip: '', city: '', phone: '' })

    const s = await loadSummary('t', 'warehouse', 'w-1')

    expect(s.status).toBe('inactive')
    expect(s.facts.map(f => f.label)).toEqual(['country'])
  })
})

const batch: Batch = {
  id: 'b-1', tenant_id: 't-1', sku_id: 'sku-1', warehouse_id: 'w-1', lot_number: 'L-42', expiry_date: '2027-03-01',
  received_at: '2026-12-01T09:00:00Z', created_at: '', updated_at: '', quantity: 7, is_general_ledger: false,
}

describe('lot summary', () => {
  it('names the lot with its product, SKU, warehouse, expiry and what is left', async () => {
    vi.mocked(inventory.getBatch).mockResolvedValue(batch)
    vi.mocked(pms.getSKUSummary).mockResolvedValue({
      id: 'sku-1', sku_code: 'FAR-500', product_id: 'p-1', product_name: 'Farofa', variant_id: 'v-1', variant_name: '500 g',
      unit_type: 'unit', price_minor_units: 450, currency_code: 'EUR',
    })
    vi.mocked(inventory.getWarehouse).mockResolvedValue(warehouse)

    const s = await loadSummary('t', 'lot', 'b-1')

    expect(inventory.getBatch).toHaveBeenCalledWith('t', 'b-1')
    expect(s).toEqual({
      title: 'L-42',
      facts: [
        { label: 'product', kind: 'text', value: 'Farofa' },
        { label: 'sku', kind: 'text', value: 'FAR-500' },
        { label: 'warehouse', kind: 'text', value: 'Main store' },
        { label: 'expires', kind: 'date', value: '2027-03-01' },
        { label: 'onHand', kind: 'text', value: '7' },
      ],
    })
  })

  it('goes without the product and warehouse when they cannot be read, and with no expiry when the lot has none', async () => {
    vi.mocked(inventory.getBatch).mockResolvedValue({ ...batch, expiry_date: null, lot_number: '' })
    vi.mocked(pms.getSKUSummary).mockRejectedValue(new Error('catalog off'))
    vi.mocked(inventory.getWarehouse).mockRejectedValue(new Error('gone'))

    const s = await loadSummary('t', 'lot', 'b-1')

    expect(s).toEqual({ title: '', facts: [{ label: 'onHand', kind: 'text', value: '7' }] })
  })
})
