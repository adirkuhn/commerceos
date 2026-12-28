import { describe, expect, it } from 'vitest'
import type { LedgerAccount } from '../../../bookkeeping/types'
import { takesPaymentElsewhere } from '../accounts'

const account = (over: Partial<LedgerAccount>): LedgerAccount =>
  ({ id: 'a', code: '1800', name: 'Private', type: 'equity', taxonomy: 'BEivKapPrv', role: '', archived: false, ...over })

describe('takesPaymentElsewhere', () => {
  it('takes a private, loan or cost account', () => {
    expect(takesPaymentElsewhere(account({}))).toBe(true)
    expect(takesPaymentElsewhere(account({ type: 'long_term_liabilities', taxonomy: 'BLasLan' }))).toBe(true)
    expect(takesPaymentElsewhere(account({ type: 'expenses', taxonomy: 'WBedKan', role: '' }))).toBe(true)
  })

  it('refuses money, the accounts the books post and archived ones', () => {
    expect(takesPaymentElsewhere(account({ type: 'liquid_assets' }))).toBe(false)
    expect(takesPaymentElsewhere(account({ type: 'current_assets', taxonomy: 'BLimKas' }))).toBe(false)
    for (const role of ['debtors', 'creditors', 'vat_payable', 'input_vat', 'suspense', 'bank', 'cash'] as const) {
      expect(takesPaymentElsewhere(account({ role }))).toBe(false)
    }
    expect(takesPaymentElsewhere(account({ archived: true }))).toBe(false)
  })
})
