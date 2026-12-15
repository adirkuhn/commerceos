import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../shipping/api', () => ({ getShipment: vi.fn() }))
vi.mock('../../oms/api', () => ({ getSalesOrder: vi.fn() }))

import * as shipping from '../../shipping/api'
import * as oms from '../../oms/api'
import type { Shipment } from '../../shipping/types'
import { OWN_DELIVERY_CARRIER } from '../../shipping/carrierLabel'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

const shipment: Shipment = {
  id: 's-1', sales_order_id: 'o-1', connection_id: 'conn-1', carrier: 1, barcode: '3SEXAMPLE1', status: 3, status_main: 'registered',
  label_format: 'pdf', recipient: { person: 'Example Person', street: 'Example street', city: 'Utrecht', cc: 'NL' }, created_at: '2026-12-01T09:00:00Z',
}

describe('shipment summary', () => {
  it('names the shipment by its barcode with its carrier, tracking status, order and date', async () => {
    vi.mocked(shipping.getShipment).mockResolvedValue(shipment)
    vi.mocked(oms.getSalesOrder).mockResolvedValue({ sales_order: { number: 1042 } } as never)

    const s = await loadSummary('t', 'shipment', 's-1')

    expect(shipping.getShipment).toHaveBeenCalledWith('t', 's-1')
    expect(oms.getSalesOrder).toHaveBeenCalledWith('t', 'o-1')
    expect(s).toEqual({
      title: '3SEXAMPLE1',
      facts: [
        { label: 'carrier', kind: 'text', value: 'PostNL' },
        { label: 'tracking', kind: 'text', value: 'Enroute - handed to carrier' },
        { label: 'order', kind: 'text', value: '#1042' },
        { label: 'date', kind: 'date', value: '2026-12-01T09:00:00Z' },
      ],
    })
  })

  it('says a cancelled shipment is cancelled, and goes without its order when it cannot be read', async () => {
    vi.mocked(shipping.getShipment).mockResolvedValue({ ...shipment, cancelled_at: '2026-12-02T09:00:00Z' })
    vi.mocked(oms.getSalesOrder).mockRejectedValue(new Error('sales off'))

    const s = await loadSummary('t', 'shipment', 's-1')

    expect(s.status).toBe('cancelled')
    expect(s.facts.map(f => f.label)).toEqual(['carrier', 'tracking', 'date'])
  })

  it('leaves out the tracking status of the shop’s own delivery, which no carrier tracks', async () => {
    vi.mocked(shipping.getShipment).mockResolvedValue({ ...shipment, carrier: OWN_DELIVERY_CARRIER, barcode: '' })
    vi.mocked(oms.getSalesOrder).mockResolvedValue({ sales_order: { number: 7 } } as never)

    const s = await loadSummary('t', 'shipment', 's-1')

    expect(s.title).toBe('')
    expect(s.facts).toEqual([
      { label: 'carrier', kind: 'text', value: 'Own delivery' },
      { label: 'order', kind: 'text', value: '#7' },
      { label: 'date', kind: 'date', value: '2026-12-01T09:00:00Z' },
    ])
  })
})
