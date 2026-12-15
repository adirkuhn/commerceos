import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../inventory/api', () => ({ getWarehouse: vi.fn() }))

import * as inventory from '../../inventory/api'
import type { Warehouse } from '../../inventory/types'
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
