// The VAT return API (backend/api/vatreturn): box amounts are whole euros,
// other amounts minor units.

export const VAT_BOXES = ['1a', '1b', '1c', '1d', '1e', '2a', '3a', '3b', '3c', '4a', '4b', '5b'] as const
export type VatBoxName = typeof VAT_BOXES[number]

// Turnover-only boxes and the VAT-only one.
export const TURNOVER_ONLY: VatBoxName[] = ['1e', '3a', '3b', '3c']
export const VAT_ONLY: VatBoxName[] = ['5b']

export interface VatBox {
  box: VatBoxName
  turnover: number
  vat: number
}

export interface VatBoxes {
  boxes: VatBox[]
  owed: number
  reclaim: number
  payable: number
}

export interface VatPeriodRef {
  id: string
  start_date: string
  end_date: string
}

export type VatReturnStatus = 'open' | 'due' | 'filed'

export interface VatPendingCorrection {
  boxes: VatBoxes
  entries: number
  needs_suppletie: boolean
}

export interface VatFiledCorrection {
  id: string
  filed_at: string
  filed_by?: string
  boxes: VatBoxes
}

export interface VatReturnSummary {
  period: VatPeriodRef
  status: VatReturnStatus
  boxes: VatBoxes
  filed_at?: string
  filed_by?: string
  // Filed outside CommerceOS before the shop moved here (status filed):
  // the boxes are the journal's when it was marked, not what was paid.
  filed_elsewhere: boolean
  // Filed, and later changes touched the period: a correction is pending.
  changed_since_filed: boolean
  // The pending correction itself: only on a single return (getVatReturn),
  // never in the list.
  correction?: VatPendingCorrection
}

export interface VatReturn extends VatReturnSummary {
  now: VatBoxes
  can_file: boolean
  blocked_code?: string
  corrections: VatFiledCorrection[]
}

export interface VatBoxLine {
  entry_id: string
  entry_date: string
  description: string
  source_type?: string
  source_id?: string
  account_code: string
  account_name: string
  vat_code_name: string
  side: 'base' | 'payable' | 'input'
  amount_minor: number
}

/** A page of a box's records; cancelled counts those that cancel out, listed or not. */
export interface VatBoxLinesPage {
  data: VatBoxLine[]
  meta: { total: number; cancelled: number; page: number; per_page: number }
}

export interface VatBoxLinesQuery {
  correction: boolean
  include_cancelled: boolean
  page: number
  per_page: number
}

export interface IcpLine {
  country: string
  vat_number: string
  goods: number
  services: number
  // The latest VIES answer kept for the number; null when never checked.
  vat_check: { valid: boolean; checked_at: string } | null
}

export interface IcpMissing {
  entry_id: string
  description: string
  amount_minor: number
}

export interface IcpListing {
  period: VatPeriodRef
  lines: IcpLine[]
  missing: IcpMissing[]
}

export interface OssThreshold {
  year: number
  sales_minor: number
  status: 'below' | 'near' | 'over'
}

export interface OssRate {
  id: string
  country: string
  name: string
  tier: 'standard' | 'reduced'
  rate_basis_points: number
}

export interface OssLine {
  country: string
  rate_basis_points: number
  base_minor: number
  vat_minor: number
}

export interface OssQuarter {
  start_date: string
  end_date: string
  over: boolean
  filed_at?: string
  lines: OssLine[]
  vat_minor: number
}

export interface Oss {
  home: string
  registered: boolean
  active: boolean
  threshold_minor: number
  this_year: OssThreshold
  last_year: OssThreshold
  rates: OssRate[]
  quarters: OssQuarter[]
}
