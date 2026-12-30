import { describe, expect, it } from 'vitest'
import { deliveryWindowParts } from '../deliveryWindow'
import type { DeliveryWindow } from '../../shipping/types'

const summer: DeliveryWindow = { start: '2026-07-15T17:15:00+02:00', end: '2026-07-15T19:45:00+02:00', type: 'expected', time_zone: 'Europe/Amsterdam' }

// #387: the expected delivery time reads in the delivery address's own
// zone, whatever zone the browser is in.
describe('deliveryWindowParts', () => {
  it('writes the day and times in the window’s own zone', () => {
    expect(deliveryWindowParts(summer, 'en')).toEqual({ date: 'Wednesday 15 July', from: '17:15', until: '19:45' })
    expect(deliveryWindowParts(summer, 'nl')).toEqual({ date: 'woensdag 15 juli', from: '17:15', until: '19:45' })
    expect(deliveryWindowParts(summer, 'pt-BR').date).toBe('quarta-feira, 15 de julho')
  })

  it('reads winter time too, from UTC instants', () => {
    const winter: DeliveryWindow = { start: '2026-01-15T16:15:00Z', end: '2026-01-15T18:45:00Z', type: 'estimated', time_zone: 'Europe/Amsterdam' }
    expect(deliveryWindowParts(winter, 'en')).toEqual({ date: 'Thursday 15 January', from: '17:15', until: '19:45' })
  })

  it('falls back to the browser’s zone for an unknown one', () => {
    expect(deliveryWindowParts({ ...summer, time_zone: 'Nowhere/Land' }, 'en').from).toMatch(/^\d\d:\d\d$/)
  })
})
