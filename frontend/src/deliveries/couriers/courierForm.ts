import type { Courier, CourierInput, CourierKind } from '../courierTypes'

// The courier form's text fields; money as "3.00", VAT as "21".
export interface RateDraft {
  shipping_method: string
  fixed: string
  perKm: string
}

export interface CourierDraft {
  name: string
  kind: CourierKind
  email: string
  phone: string
  currency_code: string
  vat: string
  fixed: string
  perKm: string
  rates: RateDraft[]
  active: boolean
}

const money = (minor: number) => (minor / 100).toFixed(2)
const toMinor = (text: string) => Math.round(Number((text.trim() || '0').replace(',', '.')) * 100)

export function emptyDraft(currencyCode: string): CourierDraft {
  return { name: '', kind: 'person', email: '', phone: '', currency_code: currencyCode, vat: '0', fixed: '0.00', perKm: '0.00', rates: [], active: true }
}

export function draftOf(c: Courier): CourierDraft {
  return {
    name: c.name, kind: c.kind, email: c.email, phone: c.phone, currency_code: c.currency_code,
    vat: String(c.vat_rate_basis_points / 100), fixed: money(c.default_rate.fixed_minor), perKm: money(c.default_rate.per_km_minor),
    rates: c.method_rates.map(r => ({ shipping_method: r.shipping_method, fixed: money(r.fixed_minor), perKm: money(r.per_km_minor) })),
    active: c.active,
  }
}

// The draft as the API input, or the name of the first field that isn't
// a valid number.
export function inputOf(d: CourierDraft): CourierInput | { invalid: string } {
  const numbers: [string, string][] = [['vat', d.vat], ['fixed', d.fixed], ['perKm', d.perKm],
    ...d.rates.flatMap((r, i): [string, string][] => [[`rates.${i}.fixed`, r.fixed], [`rates.${i}.perKm`, r.perKm]])]
  for (const [field, text] of numbers) {
    const n = Number((text.trim() || '0').replace(',', '.'))
    if (!Number.isFinite(n) || n < 0) return { invalid: field }
  }
  return {
    name: d.name.trim(), kind: d.kind, email: d.email.trim(), phone: d.phone.trim(), currency_code: d.currency_code.trim().toUpperCase(),
    vat_rate_basis_points: Math.round(Number(d.vat.replace(',', '.') || '0') * 100),
    default_rate: { fixed_minor: toMinor(d.fixed), per_km_minor: toMinor(d.perKm) },
    method_rates: d.rates.filter(r => r.shipping_method.trim()).map(r => ({
      shipping_method: r.shipping_method.trim(), fixed_minor: toMinor(r.fixed), per_km_minor: toMinor(r.perKm),
    })),
    active: d.active,
  }
}
