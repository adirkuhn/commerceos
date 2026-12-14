import { describe, it, expect } from 'vitest'
import { courierIdOf, courierHandler, findHandler, handoverHandlers, startOfToday } from '../handlers'
import type { Courier } from '../../deliveries/courierTypes'
import type { Carrier, ShippingProvider } from '../../shipping/setup/types'

const courier = (id: string, name: string, active = true) => ({ id, name, active }) as Courier
const carriers: Carrier[] = [
  { key: 'postnl', name: 'PostNL', built_in: true }, { key: 'dpd', name: 'DPD', built_in: true }, { key: 'gls', name: 'GLS', built_in: true },
  { key: 'own', name: 'Own delivery', built_in: true }, { key: 'c-1', name: 'Snel', built_in: false },
]
const provider = (id: string, enabled: boolean, keys: string[]): ShippingProvider => ({ id, kind: id, store_url: '', enabled, carriers: keys })

describe('handoverHandlers', () => {
  it('lists active couriers, then the carriers turned-on providers make labels for', () => {
    const got = handoverHandlers(
      [courier('k1', 'Jan'), courier('k2', 'Old', false)],
      [provider('myparcel', true, ['postnl', 'gls', 'own']), provider('postnl', false, ['dpd']), provider('internal', true, ['own', 'c-1'])],
      carriers,
    )
    expect(got.map(h => h.value)).toEqual(['courier:k1', 'carrier:postnl'])
    expect(got[1]).toEqual({ value: 'carrier:postnl', kind: 'carrier', name: 'PostNL' })
  })

  it('finds a handler by its URL value', () => {
    const list = handoverHandlers([courier('k1', 'Jan')], [], carriers)
    expect(findHandler(list, 'courier:k1')?.name).toBe('Jan')
    expect(findHandler(list, 'carrier:dpd')).toBeNull()
    expect(findHandler(list, null)).toBeNull()
  })
})

describe('startOfToday', () => {
  it('is local midnight', () => {
    const got = new Date(startOfToday(new Date(2026, 11, 12, 15, 30)))
    expect([got.getFullYear(), got.getMonth(), got.getDate(), got.getHours(), got.getMinutes()]).toEqual([2026, 11, 12, 0, 0])
  })
})

describe('courierIdOf', () => {
  it('gives the courier behind a courier handler, none for a carrier', () => {
    expect(courierIdOf(courierHandler({ id: 'k-1', name: 'Jan' }))).toBe('k-1')
    expect(courierIdOf({ value: 'carrier:postnl', kind: 'carrier', name: 'PostNL' })).toBeNull()
  })
})
