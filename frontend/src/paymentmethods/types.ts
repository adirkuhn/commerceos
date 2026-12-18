// The shop's payment methods (backend/api/paymentmethods/openapi.yaml).

export type PaymentChannel = 'pos' | 'manual' | 'woocommerce' | 'bol' | 'whatsapp' | 'internal'

export type PaymentMethodKind = '' | 'card_online' | 'cash' | 'bank_transfer' | 'pay_later' | 'voucher'

export interface PaymentMethodInput {
  channel: PaymentChannel
  code: string
  name: string
  kind: PaymentMethodKind
  account_id: string | null
  not_paid_at_checkout: boolean
}

// A method by its channel and code (any case), to unset.
export interface PaymentMethodRef {
  channel: PaymentChannel
  code: string
}

// The orders of a channel that carry no payment method: nothing to name
// or map.
export interface PaymentMethodsWithout {
  channel: PaymentChannel
  order_count: number
  last_seen_at: string | null
}

export interface PaymentMethodSuggestion {
  account_id: string | null
  not_paid_at_checkout: boolean
}

export interface PaymentMethod extends PaymentMethodInput {
  title: string
  order_count: number
  last_seen_at: string | null
  saved: boolean
  suggestion: PaymentMethodSuggestion | null
}

export interface PaymentAccount {
  id: string
  name: string
  kind: 'bank' | 'cash' | 'card' | 'payment_provider'
  provider: '' | 'stripe' | 'revolut' | 'woo' | 'other'
  active: boolean
  ledger_code: string | null
}

export interface PaymentMethods {
  methods: PaymentMethod[]
  without_method: PaymentMethodsWithout[]
  accounts: PaymentAccount[]
}

// One of the last orders paid by a method.
export interface RecentOrder {
  id: string
  number: string
  occurred_at: string
  total_minor: number
  currency: string
}

// One method as the shop set it (saved), or bare, with its last three
// orders; its count is on the list.
export interface PaymentMethodDetail extends PaymentMethodInput {
  saved: boolean
  recent_orders: RecentOrder[]
}
