// The owners API (backend/api/owners/openapi.yaml). Amounts in minor
// units; percentages in basis points (10000 = 100%).

export const LEGAL_FORMS = ['', 'vof', 'eenmanszaak', 'bv'] as const
export type LegalForm = typeof LEGAL_FORMS[number]

export interface LegalFormState {
  legal_form: LegalForm
  /** The year's result is the partners' own, split at the close. */
  splits_profit: boolean
  max_partners: number
}

export interface Partner {
  id: string
  /** 1 to 5: the partner's RGS equity heading. */
  number: number
  name: string
  joined_on: string | null
  left_on: string | null
  capital_account_id: string
  deposits_account_id: string
  withdrawals_account_id: string
  archived_at: string | null
}

export interface PartnerInput {
  name: string
  joined_on: string | null
  left_on: string | null
}

export interface Share {
  partner_id: string
  labour_fee_minor: number
  interest_basis_points: number
  share_basis_points: number
}

export interface Allocation {
  partner_id: string
  labour_fee_minor: number
  interest_minor: number
  share_minor: number
  total_minor: number
}

export interface ProfitSplit {
  year_id: string
  start_date: string
  end_date: string
  closed: boolean
  legal_form: LegalForm
  set: boolean
  problem: { code: string; message: string } | null
  result_minor: number
  partners: { partner_id: string; name: string; capital_at_start_minor: number }[]
  shares: Share[]
  allocations: Allocation[]
}
