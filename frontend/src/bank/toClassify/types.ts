// The "To classify" API (backend/api/suspense/openapi.yaml). Amounts are
// minor units; money in positive, out negative, unless a field says so.

import type { Reason } from '../types'

export interface Totals {
  count: number
  money_in_minor: number
}

export interface SuspenseSummary {
  /** The suspense account, for its lines in the journal; null without a chart. */
  account_id: string | null
  /** The account's balance, debit positive, as the journal shows it. */
  balance_minor: number
  bank: Totals
  payments: Totals
  /** What neither list explains, debit positive. */
  other_minor: number
  /** Nothing waits. */
  clear: boolean
}

export type WaitingPaymentKind = 'invoice' | 'incoming'

export interface SuggestedTransaction {
  id: string
  account_id: string
  account_name: string
  booking_date: string
  amount_minor: number
  open_minor: number
  counterparty_name: string
  description: string
  reasons: Reason[]
  booked_on?: string | null
}

export interface WaitingPayment {
  kind: WaitingPaymentKind
  id: string
  document_id: string
  /** The invoice's number, the document's reference. */
  document_label: string
  party_id?: string | null
  party_name: string
  paid_on: string
  /** As recorded on the document: positive a payment, negative paid back. */
  amount_minor: number
  money_in_minor: number
  currency: string
  note: string
  match?: SuggestedTransaction | null
}

export interface WaitingPaymentFilter {
  direction?: 'in' | 'out'
  q?: string
  from?: string
  to?: string
  page?: number
  per_page?: number
}

export interface WaitingPaymentPage {
  data: WaitingPayment[]
  meta: { page: number; per_page: number; total: number }
}
