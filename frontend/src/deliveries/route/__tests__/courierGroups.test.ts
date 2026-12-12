import { describe, it, expect } from 'vitest'
import { courierGroups, NO_COURIER } from '../courierGroups'
import type { Courier } from '../../courierTypes'
import type { DeliveryStop } from '../../types'

const stop = (id: string) => ({ sales_order_id: id }) as DeliveryStop
const courier = (id: string, name: string) => ({ id, name }) as Courier
const stops = [stop('a'), stop('b'), stop('c'), stop('d')]
const couriers = [courier('c-2', 'Zoë'), courier('c-1', 'Anna')]
const courierOf = new Map([['a', 'c-2'], ['b', 'c-1'], ['c', 'c-2'], ['d', 'c-gone']])

const shape = (gs: ReturnType<typeof courierGroups>) => gs.map(g => [g.courier?.name ?? null, g.stops.map(s => s.sales_order_id)])

describe('courierGroups', () => {
  it('groups by courier name, unassigned (or unknown courier) last', () => {
    expect(shape(courierGroups(stops, courierOf, couriers))).toEqual([['Anna', ['b']], ['Zoë', ['a', 'c']], [null, ['d']]])
  })

  it('filters on one courier or the unassigned', () => {
    expect(shape(courierGroups(stops, courierOf, couriers, 'c-2'))).toEqual([['Zoë', ['a', 'c']]])
    expect(shape(courierGroups(stops, courierOf, couriers, NO_COURIER))).toEqual([[null, ['d']]])
    expect(courierGroups(stops, courierOf, couriers, 'c-x')).toEqual([])
  })

  it('has no unassigned group when every stop has a courier', () => {
    expect(shape(courierGroups([stop('b')], courierOf, couriers))).toEqual([['Anna', ['b']]])
  })
})
