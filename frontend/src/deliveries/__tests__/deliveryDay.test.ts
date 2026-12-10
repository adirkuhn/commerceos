import { describe, it, expect } from 'vitest'
import { packingTotals, stopAddress } from '../deliveryDay'
import type { DeliveryRecipient, DeliveryStop } from '../types'

const recipient: DeliveryRecipient = {
  name: 'Jane Doe', company: '', address_1: 'Damrak 1', address_2: 'bus 2', postcode: '1012 LG', city: 'Amsterdam', country: 'NL', phone: '', email: '',
}

function stop(lines: DeliveryStop['lines']): DeliveryStop {
  return {
    sales_order_id: 'so', number: '1', status: 'processing', slot_start: '', slot_end: '', recipient,
    customer_note: '', has_cold_chain: lines.some(l => l.cold_chain), lines,
  }
}

describe('packingTotals', () => {
  it('adds up each item over every stop, cold items first', () => {
    const totals = packingTotals([
      stop([{ name: 'Bread', sku_code: 'B1', quantity: 2, cold_chain: false }, { name: 'Ice cream', sku_code: 'I1', quantity: 1, cold_chain: true }]),
      stop([{ name: 'Bread', sku_code: 'B1', quantity: 3, cold_chain: false }]),
    ])

    expect(totals).toEqual([
      { name: 'Ice cream', sku_code: 'I1', quantity: 1, cold_chain: true },
      { name: 'Bread', sku_code: 'B1', quantity: 5, cold_chain: false },
    ])
  })

  it('keeps items without a code apart by name', () => {
    const totals = packingTotals([stop([{ name: 'Gift card', sku_code: '', quantity: 1, cold_chain: false }, { name: 'Note', sku_code: '', quantity: 1, cold_chain: false }])])

    expect(totals.map(t => t.name)).toEqual(['Gift card', 'Note'])
  })

  it('is empty without stops', () => {
    expect(packingTotals([])).toEqual([])
  })
})

describe('stopAddress', () => {
  it('is the street lines then postcode and city', () => {
    expect(stopAddress(recipient)).toEqual(['Damrak 1 bus 2', '1012 LG Amsterdam'])
  })

  it('leaves out empty parts', () => {
    expect(stopAddress({ ...recipient, address_2: '', postcode: '' })).toEqual(['Damrak 1', 'Amsterdam'])
  })
})
