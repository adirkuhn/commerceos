import { describe, expect, it } from 'vitest'
import { carrierName, carriersFor, groupByProvider, moveItem, providerName, providersFor, suggestedProvider } from '../mappings'
import type { Carrier, MethodMapping, ShippingProvider } from '../types'

const carriers: Carrier[] = [
  { key: 'postnl', name: 'PostNL', built_in: true },
  { key: 'dpd', name: 'DPD', built_in: true },
  { key: 'own', name: 'Own delivery', built_in: true },
  { key: 'c-1', name: 'Snel Koeriers', built_in: false },
]
const myparcel: ShippingProvider = { id: 'mp', kind: 'myparcel', store_url: '', enabled: true, carriers: ['postnl', 'dpd'] }
const postnl: ShippingProvider = { id: 'pn', kind: 'postnl', store_url: '', enabled: false, carriers: ['postnl'] }
const internal: ShippingProvider = { id: 'internal', kind: 'internal', store_url: '', enabled: true, carriers: ['own'] }
const providers = [myparcel, postnl, internal]

describe('providersFor', () => {
  it('is the providers that ship a built-in carrier', () => {
    expect(providersFor('postnl', carriers, providers).map(p => p.id)).toEqual(['mp', 'pn'])
    expect(providersFor('dpd', carriers, providers).map(p => p.id)).toEqual(['mp'])
    expect(providersFor('own', carriers, providers).map(p => p.id)).toEqual(['internal'])
  })

  it("is only the internal provider for a carrier of the shop's own", () => {
    expect(providersFor('c-1', carriers, providers).map(p => p.id)).toEqual(['internal'])
  })

  it('is nothing for no carrier', () => {
    expect(providersFor('', carriers, providers)).toEqual([])
  })
})

describe('moveItem', () => {
  it('moves an item up or down, staying in bounds', () => {
    expect(moveItem(['a', 'b', 'c'], 2, -1)).toEqual(['a', 'c', 'b'])
    expect(moveItem(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c'])
    expect(moveItem(['a', 'b'], 0, -1)).toEqual(['a', 'b'])
    expect(moveItem(['a', 'b'], 1, 1)).toEqual(['a', 'b'])
  })
})

describe('names', () => {
  it('names a provider by its kind, and the internal one by the given label', () => {
    expect(providerName(myparcel, 'Own delivery')).toBe('MyParcel')
    expect(providerName(internal, 'Own delivery')).toBe('Own delivery')
    expect(providerName(undefined, 'Own delivery', 'gone-id')).toBe('gone-id')
  })

  it('names a carrier, or shows its key when unknown', () => {
    expect(carrierName(carriers, 'c-1')).toBe('Snel Koeriers')
    expect(carrierName(carriers, 'fedex')).toBe('fedex')
  })
})

describe('suggestedProvider', () => {
  it('is the first provider in the list that is on', () => {
    expect(suggestedProvider(['pn', 'mp'], providers)).toBe('mp')
    expect(suggestedProvider(['pn'], providers)).toBeNull()
  })
})

describe('carriersFor', () => {
  it('is what one provider ships', () => {
    expect(carriersFor('mp', carriers, providers).map(c => c.key)).toEqual(['postnl', 'dpd'])
    expect(carriersFor('internal', carriers, providers).map(c => c.key)).toEqual(['own', 'c-1'])
    expect(carriersFor('gone', carriers, providers)).toEqual([])
  })
})

describe('groupByProvider', () => {
  const mapping = (id: string, ids: string[]) => ({ id, shipping_method: id, carrier: 'postnl', providers: ids }) as MethodMapping

  it('puts each mapping once, under the first of its providers that is on', () => {
    const groups = groupByProvider([mapping('a', ['pn', 'mp']), mapping('b', ['mp', 'internal']), mapping('c', ['internal']), mapping('d', ['pn']), mapping('e', ['gone'])], providers)

    expect(groups.active.map(g => [g.provider.id, g.mappings.map(m => m.id)])).toEqual([['mp', ['a', 'b']], ['internal', ['c']]])
    expect(groups.allOff.map(m => m.id)).toEqual(['d', 'e'])
  })

  it('keeps a provider that is on without mappings, so one can be added', () => {
    expect(groupByProvider([], providers).active.map(g => g.provider.id)).toEqual(['mp', 'internal'])
  })
})
