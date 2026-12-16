import type { PaymentAccount, PaymentMethod, PaymentMethodInput, PaymentMethodSuggestion } from './types'

// A method's identity: its channel and its code, whatever the case.
export const keyOf = (m: { channel: string; code: string }) => `${m.channel}:${m.code.toLowerCase()}`

export const inputOf = (m: PaymentMethodInput): PaymentMethodInput => ({
  channel: m.channel, code: m.code, name: m.name, kind: m.kind, account_id: m.account_id, not_paid_at_checkout: m.not_paid_at_checkout,
})

// Neither an account nor "not paid at checkout" is set.
export const needsMapping = (m: PaymentMethodInput) => !m.account_id && !m.not_paid_at_checkout

// Where a method's money goes, as one value for a picker: '' not set,
// 'not_paid', or an account id.
export const NOT_PAID = 'not_paid'
export const destinationOf = (m: { account_id: string | null; not_paid_at_checkout: boolean }) =>
  m.not_paid_at_checkout ? NOT_PAID : m.account_id ?? ''

export const withDestination = (m: PaymentMethodInput, destination: string): PaymentMethodInput => ({
  ...inputOf(m),
  account_id: destination === '' || destination === NOT_PAID ? null : destination,
  not_paid_at_checkout: destination === NOT_PAID,
})

export const withSuggestion = (m: PaymentMethodInput, s: PaymentMethodSuggestion) => withDestination(m, destinationOf(s))

export interface AccountGroup {
  account: PaymentAccount
  methods: PaymentMethod[]
}

export interface Groups {
  needsMapping: PaymentMethod[]
  byAccount: AccountGroup[]
  notPaid: PaymentMethod[]
}

// groupMethods splits the methods into those still to map, those paid
// into each account (in the accounts' order), and those not paid at
// checkout.
export function groupMethods(methods: PaymentMethod[], accounts: PaymentAccount[]): Groups {
  const byAccount = new Map<string, PaymentMethod[]>()
  const out: Groups = { needsMapping: [], byAccount: [], notPaid: [] }
  for (const m of methods) {
    if (m.not_paid_at_checkout) out.notPaid.push(m)
    else if (m.account_id) byAccount.set(m.account_id, [...(byAccount.get(m.account_id) ?? []), m])
    else out.needsMapping.push(m)
  }
  for (const a of accounts) {
    const list = byAccount.get(a.id)
    if (list) out.byAccount.push({ account: a, methods: list })
  }
  return out
}
