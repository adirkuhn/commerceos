import { describe, it, expect } from 'vitest'
import { methodOptionLabel, methodTitle, remainingMethods } from '../shippingMethods'
import type { UsedShippingMethod } from '../../../oms/types'

const m = (method: string, title: string): UsedShippingMethod => ({ method, title, orders: 1, last_used_at: '2026-12-01T00:00:00Z' })
const methods = [m('cb_frozen_delivery', 'Entrega de congelados'), m('flat_rate', 'PostNL'), m('local', '')]

describe('shipping methods', () => {
  it('names a method by its title, or its id', () => {
    expect(methodTitle(methods, 'flat_rate')).toBe('PostNL')
    expect(methodTitle(methods, 'local')).toBe('local')
    expect(methodTitle(methods, 'never_seen')).toBe('never_seen')
  })

  it('labels picker options with title and id', () => {
    expect(methodOptionLabel(methods[0])).toBe('Entrega de congelados · cb_frozen_delivery')
    expect(methodOptionLabel(methods[2])).toBe('local')
  })

  it('leaves out the methods already taken', () => {
    expect(remainingMethods(methods, ['flat_rate']).map(x => x.method)).toEqual(['cb_frozen_delivery', 'local'])
  })
})
