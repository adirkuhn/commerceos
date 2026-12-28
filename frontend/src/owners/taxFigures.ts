import { parseMinor } from '../invoices/numbers'
import type { TaxParams, TaxParamsInput } from './types'

// The tax figures form: amounts in euros, percentages in percent, as the
// Belastingdienst's tables write them.
export interface TaxFiguresForm {
  selfEmployed: string
  starter: string
  smeExemption: string
  hours: string
  kiaMinAsset: string
  kiaFloor: string
  kiaRate: string
  kiaRateTo: string
  kiaFixed: string
  kiaFixedTo: string
  kiaPhaseOut: string
  kiaEnd: string
  sources: string
}

const euros = (minor: number) => (minor / 100).toFixed(2)
const percent = (bp: number) => (bp / 100).toFixed(2)

export function toForm(p: TaxParams): TaxFiguresForm {
  const k = p.kia
  return {
    selfEmployed: euros(p.self_employed_minor), starter: euros(p.starter_minor), smeExemption: percent(p.sme_exemption_basis_points),
    hours: String(p.hours_criterion), kiaMinAsset: euros(p.kia_min_asset_minor), kiaFloor: euros(k.floor_minor), kiaRate: percent(k.rate_basis_points),
    kiaRateTo: euros(k.rate_to_minor), kiaFixed: euros(k.fixed_minor), kiaFixedTo: euros(k.fixed_to_minor),
    kiaPhaseOut: percent(k.phase_out_basis_points), kiaEnd: euros(k.end_minor), sources: p.sources.join('\n'),
  }
}

function basisPoints(text: string): number | null {
  const n = Number(text.trim().replace(',', '.'))
  if (text.trim() === '' || !Number.isFinite(n) || n < 0 || n > 100) return null
  return Math.round(n * 100)
}

function amount(text: string): number | null {
  const m = parseMinor(text)
  return m === null || m < 0 ? null : m
}

/** The form as figures to send; null while a field is not a figure. */
export function fromForm(f: TaxFiguresForm): TaxParamsInput | null {
  const hours = Number(f.hours)
  const out = {
    self_employed_minor: amount(f.selfEmployed), starter_minor: amount(f.starter), sme_exemption_basis_points: basisPoints(f.smeExemption),
    hours_criterion: Number.isInteger(hours) && hours >= 0 && f.hours.trim() !== '' ? hours : null, kia_min_asset_minor: amount(f.kiaMinAsset),
    kia: {
      floor_minor: amount(f.kiaFloor), rate_basis_points: basisPoints(f.kiaRate), rate_to_minor: amount(f.kiaRateTo),
      fixed_minor: amount(f.kiaFixed), fixed_to_minor: amount(f.kiaFixedTo), phase_out_basis_points: basisPoints(f.kiaPhaseOut), end_minor: amount(f.kiaEnd),
    },
  }
  const { kia, ...top } = out
  const values = [...Object.values(top), ...Object.values(kia)]
  if (values.some(v => v === null)) return null
  const sources = f.sources.split('\n').map(s => s.trim()).filter(Boolean).slice(0, 5)
  return { ...(out as Omit<TaxParamsInput, 'sources'>), sources }
}
