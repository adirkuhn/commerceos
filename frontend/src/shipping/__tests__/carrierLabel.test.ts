import { describe, expect, it } from 'vitest'
import { OWN_DELIVERY_CARRIER, shipmentCarrierLabel } from '../carrierLabel'

describe('shipmentCarrierLabel', () => {
  it('names carriers and the own delivery', () => {
    expect(shipmentCarrierLabel(1)).toBe('PostNL')
    expect(shipmentCarrierLabel(OWN_DELIVERY_CARRIER)).toBe('Own delivery')
    expect(shipmentCarrierLabel(99)).toBeNull()
  })
})
