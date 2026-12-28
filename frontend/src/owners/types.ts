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

// The income-tax API (backend/api/incometax/openapi.yaml).

export type TaxLine =
  | 'intangible_fixed_assets' | 'tangible_fixed_assets' | 'financial_fixed_assets' | 'stock' | 'work_in_progress'
  | 'trade_receivables' | 'other_receivables' | 'securities' | 'cash' | 'equity' | 'provisions' | 'long_term_debt'
  | 'trade_payables' | 'other_payables' | 'turnover' | 'other_income' | 'financial' | 'cost_of_goods' | 'personnel'
  | 'depreciation' | 'housing' | 'vehicles' | 'selling' | 'other_costs'

export interface Correction {
  description: string
  /** Positive raises the profit. */
  amount_minor: number
}

export interface TaxBalanceLine {
  key: TaxLine
  start_minor: number
  end_minor: number
  accounts: { account_id: string; code: string; name: string; by_type: boolean; start_minor: number; end_minor: number }[]
}

export interface TaxResultLine {
  key: TaxLine
  minor: number
  accounts: { account_id: string; code: string; name: string; by_type: boolean; minor: number }[]
}

export interface PartnerTax {
  partner_id: string
  number: number
  name: string
  labour_fee_minor: number
  interest_minor: number
  share_minor: number
  profit_share_minor: number
  corrections: Correction[]
  corrections_minor: number
  profit_minor: number
  capital: { start_minor: number; profit_minor: number; deposits_minor: number; withdrawals_minor: number; other_minor: number; end_minor: number }
}

export interface IncomeTax {
  year_id: string
  start_date: string
  end_date: string
  closed: boolean
  legal_form: LegalForm
  split_problem: { code: string; message: string } | null
  balance: {
    assets: TaxBalanceLine[]
    liabilities: TaxBalanceLine[]
    assets_start_minor: number
    assets_end_minor: number
    liabilities_start_minor: number
    liabilities_end_minor: number
    unclosed_result_start_minor: number
    unclosed_result_end_minor: number
  }
  results: { income: TaxResultLine[]; costs: TaxResultLine[]; result_minor: number }
  partners: PartnerTax[]
}
