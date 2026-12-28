import { parseMinor } from '../invoices/numbers'
import type { ProfitSplit, Share } from './types'

// One partner's row of the profit split form, as typed.
export interface SplitRow {
  partnerId: string
  name: string
  fee: string
  interest: string
  share: string
}

const PERCENT = /^\d+([.,]\d{1,2})?$/

/** "33,33" or "33.33" as basis points (3333); "" is 0; null when not a percentage. */
export function parsePercent(text: string): number | null {
  const s = text.trim()
  if (s === '') return 0
  if (!PERCENT.test(s)) return null
  const [whole, frac = ''] = s.split(/[.,]/)
  return Number(whole) * 100 + Number(frac.padEnd(2, '0'))
}

/** Basis points as a percentage to type ("33.33", "50"). */
export function percentText(bp: number): string {
  return String(bp / 100)
}

const amountText = (minor: number) => (minor / 100).toFixed(2)

/** The form of a year's split: its shares when set, else equal shares. */
export function draftFrom(s: ProfitSplit): SplitRow[] {
  if (s.set) {
    return s.partners.map(p => {
      const sh = s.shares.find(x => x.partner_id === p.partner_id)
      return { partnerId: p.partner_id, name: p.name,
        fee: sh?.labour_fee_minor ? amountText(sh.labour_fee_minor) : '',
        interest: sh?.interest_basis_points ? percentText(sh.interest_basis_points) : '',
        share: sh ? percentText(sh.share_basis_points) : '' }
    })
  }
  const n = s.partners.length
  const each = n > 0 ? Math.floor(10000 / n) : 0
  return s.partners.map((p, i) => ({ partnerId: p.partner_id, name: p.name, fee: '', interest: '',
    share: percentText(each + (i === 0 ? 10000 - each * n : 0)) }))
}

/** The shares added up, in basis points (unreadable ones count 0). */
export function sumPercent(rows: SplitRow[]): number {
  return rows.reduce((sum, r) => sum + (parsePercent(r.share) ?? 0), 0)
}

/** The form as shares to save; null while a field is not a number. */
export function sharesOf(rows: SplitRow[]): Share[] | null {
  const out: Share[] = []
  for (const r of rows) {
    const fee = r.fee.trim() === '' ? 0 : parseMinor(r.fee)
    const interest = parsePercent(r.interest)
    const share = parsePercent(r.share)
    if (fee === null || fee < 0 || interest === null || share === null) return null
    out.push({ partner_id: r.partnerId, labour_fee_minor: fee, interest_basis_points: interest, share_basis_points: share })
  }
  return out
}
