import { codedRequest } from '../../settings/codedRequest'
import { appEnv } from '../../config/appEnv'

// Moving booked payments to another money account (#325).

export interface PaymentMovesFilter {
  from_account_id: string
  to_account_id: string
  from: string
  to: string
  sources?: string[]
  payment_methods?: string[]
  without_order?: boolean
  number_prefix?: string
}

export interface PaymentMoveAccount {
  id: string
  name: string
  currency: string
  balance_minor: number
  after_minor: number
}

export interface PaymentMoveCheck {
  payment_id: string
  invoice_id: string
  invoice_number: string
  sales_order_id?: string
  paid_on: string
  /** The day its entries go in the books: the first open day when locked. */
  books_on: string
  locked: boolean
  amount_minor: number
  currency: string
  movable: boolean
  error_code?: string
}

export interface PaymentMovesPreview {
  from_account: PaymentMoveAccount
  to_account: PaymentMoveAccount
  payments: PaymentMoveCheck[]
  count: number
  total_minor: number
  more: boolean
}

export interface PaymentMoveOutcome {
  payment_id: string
  ok: boolean
  error_code?: string
}

const base = () => `${appEnv().VITE_API_BASE_URL}/invoices/payment-moves`

/** What moving the payments would do; writes nothing. */
export function previewPaymentMoves(token: string, filter: PaymentMovesFilter): Promise<PaymentMovesPreview> {
  return codedRequest<PaymentMovesPreview>('POST', `${base()}/preview`, token, filter)
}

/** Moves the payments; each is reversed and posted again on the new account. */
export function movePayments(token: string, fromAccountId: string, toAccountId: string, paymentIds: string[]): Promise<PaymentMoveOutcome[]> {
  return codedRequest<PaymentMoveOutcome[]>('POST', base(), token, { from_account_id: fromAccountId, to_account_id: toAccountId, payment_ids: paymentIds })
}
