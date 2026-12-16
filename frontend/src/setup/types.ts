// The set-up checklist (api/setup): every step is read from the shop's
// own state; only hiding the checklist is kept.
export type SetupStep = 'company' | 'timezone' | 'modules' | 'email' | 'layout' | 'chart' | 'periods' | 'bank' | 'workflow' | 'payment_methods'
export type SetupStatus = 'done' | 'todo' | 'attention'

export interface SetupItem {
  step: SetupStep
  status: SetupStatus
  // What is still lacking: company: legal_name, address, vat_number,
  // kvk_number; layout: layout, or logo (optional); bank: account,
  // transactions; payment_methods: unmapped.
  missing: string[]
}

export interface SetupChecklist {
  items: SetupItem[]
  done: number
  total: number
  complete: boolean
  dismissed_at: string | null
}
