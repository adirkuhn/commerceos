import { describe, it, expect } from 'vitest'
import { deliveryDayText, deliverySlotText, isOwnDelivery, ownDeliveryText } from '../localDelivery'

const booked = { date: '2026-12-12', slot_start: '09:00', slot_end: '22:00', presence_confirmed_at: null }

describe('deliverySlotText', () => {
  it('joins the range with an en dash', () => {
    expect(deliverySlotText(booked)).toBe('09:00–22:00')
  })

  it('is empty when no range was booked', () => {
    expect(deliverySlotText({ ...booked, slot_start: '', slot_end: '' })).toBe('')
  })
})

describe('deliveryDayText', () => {
  it('names the weekday, day and month in the given language, never shifting the calendar day', () => {
    expect(deliveryDayText('2026-12-12', 'en')).toBe('Sat, Dec 12')
    expect(deliveryDayText('2026-12-12', 'nl')).toBe('za 12 dec')
  })

  it('returns the raw value when it is not a date', () => {
    expect(deliveryDayText('soon', 'en')).toBe('soon')
  })
})

describe('ownDeliveryText', () => {
  it('is the day and the range', () => {
    expect(ownDeliveryText(booked, 'en')).toBe('Sat, Dec 12, 09:00–22:00')
  })

  it('is only the day when no range was booked', () => {
    expect(ownDeliveryText({ ...booked, slot_start: '', slot_end: '' }, 'en')).toBe('Sat, Dec 12')
  })
})

describe('isOwnDelivery', () => {
  it('is true for a booked delivery, whatever the settings', () => {
    expect(isOwnDelivery({ local_delivery: booked, shipping_method: 'flat_rate' }, [])).toBe(true)
  })

  it('is true for a shipping method the shop delivers itself', () => {
    expect(isOwnDelivery({ shipping_method: 'own_van' }, ['own_van'])).toBe(true)
  })

  it('is false for a carrier order', () => {
    expect(isOwnDelivery({ shipping_method: 'flat_rate', local_delivery: null }, ['own_van'])).toBe(false)
    expect(isOwnDelivery({}, ['own_van'])).toBe(false)
  })
})
