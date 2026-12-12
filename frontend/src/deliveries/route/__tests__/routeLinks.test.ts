import { describe, it, expect } from 'vitest'
import { addressLine, isInternationalPhone, mapsLinks, plannedOrder, slotOrder, whatsappLink } from '../routeLinks'
import type { DeliveryStop } from '../../types'
import type { DeliveryRoute } from '../../routeTypes'

function stop(id: string, slot: string, postcode: string): DeliveryStop {
  return {
    sales_order_id: id, number: id, status: 'processing', slot_start: slot, slot_end: '', customer_note: '', has_cold_chain: false, lines: [],
    recipient: { name: '', company: '', address_1: `Straat ${id}`, address_2: '', postcode, city: 'Stad', country: 'NL', phone: '', email: '' },
  }
}

const ids = (stops: DeliveryStop[]) => stops.map(s => s.sales_order_id)

describe('addressLine', () => {
  it('is the address on one line', () => {
    expect(addressLine({ name: 'A', company: '', address_1: 'Damrak', address_2: '1A', postcode: '1012 LG', city: 'Amsterdam', country: 'NL', phone: '', email: '' }))
      .toBe('Damrak 1A, 1012 LG Amsterdam, NL')
  })
})

describe('slotOrder', () => {
  it('orders by time slot, any time last, then by postcode', () => {
    const stops = [stop('a', '', '1000AA'), stop('b', '13:00', '1000AA'), stop('c', '09:00', '3500 BB'), stop('d', '09:00', '1011 AA')]
    expect(ids(slotOrder(stops))).toEqual(['d', 'c', 'b', 'a'])
  })
})

describe('plannedOrder', () => {
  it('follows the plan, not placed after, unknown last', () => {
    const stops = [stop('a', '09:00', '1'), stop('b', '09:00', '2'), stop('c', '09:00', '3'), stop('d', '08:00', '4')]
    const route: DeliveryRoute = {
      date: '2026-12-12', stops: [{ sales_order_id: 'c', order_number: 'c' }, { sales_order_id: 'a', order_number: 'a' }],
      not_placed: [{ sales_order_id: 'b', order_number: 'b' }, { sales_order_id: 'gone', order_number: 'x' }], return_km: 0, total_km: 0,
    }
    expect(ids(plannedOrder(stops, route))).toEqual(['c', 'a', 'b', 'd'])
  })
})

describe('mapsLinks', () => {
  it('is one link from the shop through the stops', () => {
    const [link, ...rest] = mapsLinks('Shop 1, 1000 AA', ['A 1', 'B 2', 'C 3'])
    expect(rest).toEqual([])
    const u = new URL(link)
    expect(u.origin + u.pathname).toBe('https://www.google.com/maps/dir/')
    expect(u.searchParams.get('api')).toBe('1')
    expect(u.searchParams.get('origin')).toBe('Shop 1, 1000 AA')
    expect(u.searchParams.get('destination')).toBe('C 3')
    expect(u.searchParams.get('waypoints')).toBe('A 1|B 2')
    expect(u.searchParams.get('travelmode')).toBe('driving')
  })

  it('cuts a long route in parts of 10, each starting where the last ended', () => {
    const addrs = Array.from({ length: 23 }, (_, i) => `S${i + 1}`)
    const links = mapsLinks('Shop', addrs).map(l => new URL(l).searchParams)
    expect(links).toHaveLength(3)
    expect(links[0].get('destination')).toBe('S10')
    expect(links[0].get('waypoints')?.split('|')).toHaveLength(9)
    expect(links[1].get('origin')).toBe('S10')
    expect(links[1].get('destination')).toBe('S20')
    expect(links[2].get('origin')).toBe('S20')
    expect(links[2].get('destination')).toBe('S23')
  })

  it('has no stop, no link; a single stop has no waypoints; no shop, no origin', () => {
    expect(mapsLinks('Shop', [])).toEqual([])
    const only = new URL(mapsLinks('', ['A'])[0]).searchParams
    expect(only.has('waypoints')).toBe(false)
    expect(only.has('origin')).toBe(false)
  })
})

describe('whatsappLink', () => {
  it('goes to an international number', () => {
    expect(whatsappLink('+31 6 1234 5678', 'Hi & bye')).toBe('https://wa.me/31612345678?text=Hi%20%26%20bye')
    expect(whatsappLink('0031612345678', 'x')).toBe('https://wa.me/31612345678?text=x')
  })

  it('lets WhatsApp ask whom to send to for a local number', () => {
    expect(whatsappLink('06 1234 5678', 'x')).toBe('https://wa.me/?text=x')
    expect(isInternationalPhone('06 1234 5678')).toBe(false)
    expect(isInternationalPhone('+31 6 1234 5678')).toBe(true)
    expect(isInternationalPhone('')).toBe(false)
  })
})
