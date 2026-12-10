import { describe, it, expect } from 'vitest'
import { draftOf, emptyDraft, examplePayMinor, inputOf, vatMinor } from '../courierForm'
import type { Courier } from '../../courierTypes'

const courier: Courier = {
  id: 'c-1', name: 'Jan', kind: 'company', email: 'j@x.nl', phone: '06', currency_code: 'EUR', vat_rate_basis_points: 2100,
  default_rate: { fixed_minor: 500, per_km_minor: 0 }, method_rates: [{ shipping_method: 'own_van', fixed_minor: 300, per_km_minor: 40 }],
  active: true, created_at: '', updated_at: '',
}

describe('courier form', () => {
  it('round-trips a courier', () => {
    expect(inputOf(draftOf(courier))).toEqual({
      name: 'Jan', kind: 'company', email: 'j@x.nl', phone: '06', currency_code: 'EUR', vat_rate_basis_points: 2100,
      default_rate: { fixed_minor: 500, per_km_minor: 0 }, method_rates: [{ shipping_method: 'own_van', fixed_minor: 300, per_km_minor: 40 }], active: true,
    })
  })

  it('reads commas, blanks as zero, and drops rates without a method', () => {
    const d = { ...emptyDraft('eur'), name: ' Ana ', vat: '9', fixed: '', perKm: '0,35', rates: [{ shipping_method: ' ', fixed: '1', perKm: '' }] }
    expect(inputOf(d)).toMatchObject({
      name: 'Ana', currency_code: 'EUR', vat_rate_basis_points: 900, default_rate: { fixed_minor: 0, per_km_minor: 35 }, method_rates: [],
    })
  })

  it('names the first field that is not a number', () => {
    expect(inputOf({ ...emptyDraft('EUR'), perKm: 'lots' })).toEqual({ invalid: 'perKm' })
    expect(inputOf({ ...emptyDraft('EUR'), rates: [{ shipping_method: 'x', fixed: '-1', perKm: '' }] })).toEqual({ invalid: 'rates.0.fixed' })
  })
})

describe('rate example', () => {
  it('works out one delivery of some km', () => {
    expect(examplePayMinor('3.00', '0,40', 10)).toBe(700)
    expect(examplePayMinor('', '', 10)).toBe(0)
    expect(examplePayMinor('x', '0.40', 10)).toBeNull()
  })

  it('puts VAT on it, rounded half up', () => {
    expect(vatMinor(700, '21')).toBe(147)
    expect(vatMinor(250, '21')).toBe(53)
    expect(vatMinor(700, '')).toBe(0)
  })
})
