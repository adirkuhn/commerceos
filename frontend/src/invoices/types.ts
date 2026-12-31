import type { SendState } from '../documents/sendOnce'
// Mirrors backend/api/invoices/openapi.yaml.

export type InvoiceStatus = 'draft' | 'issued'
export type InvoiceLanguage = 'en' | 'nl' | 'pt-BR'

export interface BillTo {
  name: string
  attention: string
  address_1: string
  address_2: string
  postcode: string
  city: string
  country: string
  email: string
  vat_number: string
}

export interface InvoiceLine {
  id: string
  description: string
  // Thousandths: 1500 is 1.5.
  quantity_milli: number
  // Including VAT when the invoice's prices do.
  unit_price_minor: number
  // The unit price as shown, to the cent ("1.83", #338): a line copied
  // from an order shows its amount over its quantity, rounded; its total
  // stays the amount charged.
  unit_price?: string
  vat_code_id: string | null
  vat_rate_basis_points: number
  product_id: string | null
  sku_id: string | null
  // The revenue account it is booked to; null the sales account.
  ledger_account_id: string | null
  amount_minor: number
  // A line copied from a sales order: its net and VAT as the order charged
  // them, which the totals add up as they are; null on a line typed in.
  net_minor?: number | null
  vat_minor?: number | null
}

export interface RateTotal { rate_basis_points: number; net_minor: number; vat_minor: number }

export interface Totals {
  net_minor: number
  vat_minor: number
  gross_minor: number
  by_rate: RateTotal[]
}

// How far an issued invoice is paid; credit notes and drafts have none.
export type PaymentState = 'open' | 'overdue' | 'paid' | 'refund_due'

export interface Payment {
  id: string
  paid_on: string
  // Negative when paid back.
  amount_minor: number
  note: string
  // The bank transaction it was matched from; null when typed in.
  bank_transaction_id: string | null
  bank_link: '' | 'manual' | 'auto' | 'rule'
  // The order refund a negative payment records paid back (#295); absent
  // or null for any other payment.
  refund?: PaymentRefund | null
  created_at: string
}

// A sales order's refund as the payment that records it paid back names it.
export interface PaymentRefund { id: string; sales_order_id: string; order_number: string; item_name: string; quantity: number }

// A sales order's refund a credit note credits (#295), and whether the
// customer was paid it back: the payment is on the credited invoice.
export interface CreditedRefund extends PaymentRefund {
  amount_minor: number
  currency: string
  // YYYY-MM-DD; null while the customer is still owed it.
  paid_on: string | null
  // The negative payment on the credited invoice that records it, if any.
  invoice_payment_id: string | null
}

export interface CreditNoteRef { id: string; number: string; issue_date: string; gross_minor: number }

export interface Settlement {
  // Issued credit notes, zero or below.
  credited_minor: number
  // Received less paid back.
  paid_minor: number
  // Still owed; below zero when owed back.
  balance_minor: number
  state: PaymentState
}

// A payment reminder sent for an overdue invoice.
export interface Reminder {
  id: string
  // 1 for the first.
  number: number
  sent_at: string
  // Sent by hand, not by the workflow's schedule.
  manual: boolean
}

export type SendMethod = 'email' | 'manual'

// How an invoice was (or will be) sent.
export interface InvoiceSend {
  id: string
  method: SendMethod
  attach_ubl: boolean
  scheduled_for: string | null
  sent_at: string | null
  failed_at: string | null
  cancelled_at: string | null
  // A planned email nobody has taken, sent or cancelled yet.
  waiting: boolean
  state: SendState
  // Kept only while a planned email waits.
  recipients?: string[]
  created_at: string
}

export interface SendRequest {
  method: SendMethod
  recipients?: string[]
  subject?: string
  body?: string
  attach_ubl?: boolean
  // Send the email then instead of now.
  scheduled_for?: string | null
  // One user action sends once: a repeat gets the first send back.
  idempotency_key?: string
}

// The email an invoice goes with unless changed: its workflow's, with
// what each placeholder stands for on this invoice.
export interface InvoiceEmail {
  to: string[]
  subject: string
  body: string
  language: string
  values: Record<string, string>
  workflow_id: string
  workflow_name: string
  // The Message Center template the subject and body are from, where the
  // shop edits them (#409); left out for the workflow's own text.
  template_key?: 'invoice_due' | 'invoice_paid' | 'credit_note'
}

/** Whether an issued invoice can be reopened; code (errors.json) says why not. */
export interface ReopenCheck {
  allowed: boolean
  code: string | null
  message: string | null
}

export interface Invoice {
  id: string
  // Empty while a draft, except a draft reopened from issued: it keeps its
  // number, and issuing it again reuses it.
  number: string
  status: InvoiceStatus
  // Made elsewhere and recorded here: not printed or sent from here, but credited here.
  external: boolean
  // The name of an external invoice's original, if one is attached.
  file_name: string | null
  // Issued, past its due date and not fully paid.
  overdue: boolean
  // How many payment reminders were sent for it.
  reminders_sent?: number
  // When it last went to the customer (emailed or marked as sent).
  sent_at?: string | null
  // Set on a credit note: the invoice it credits.
  credits_invoice_id: string | null
  credits_invoice_number: string
  // A draft made from an order whose lines the shop edited by hand: a
  // later refund of the order no longer remakes them (#295).
  lines_edited?: boolean
  // A refund of its order came in while it was such a draft and is not in
  // its lines: the shop is to check them.
  refund_review?: boolean
  // On a credit note: the order refunds it credits (#295).
  credited_refunds?: CreditedRefund[]
  payments: Payment[]
  // Issued credit notes for this invoice.
  credit_notes: CreditNoteRef[]
  settlement: Settlement | null
  customer_id: string | null
  sales_order_id: string | null
  bill_to: BillTo
  reference: string
  currency: string
  // In another currency than the shop's: 1 unit of the shop's currency in
  // this currency. Typed in on a draft (null takes the rate of the issue
  // date), fixed once issued; null in the shop's own currency.
  exchange_rate?: string | null
  // The gross total in the shop's currency at that rate; null without one.
  gross_in_shop_currency?: number | null
  prices_include_tax: boolean
  language: InvoiceLanguage
  issue_date: string | null
  due_date: string | null
  payment_term_days: number
  // The invoice workflow it follows; null is the shop's default.
  workflow_id?: string | null
  // What to mention when paying (an RF reference); "" for a draft.
  payment_reference?: string
  notes: string
  // The layout it prints in; null for the shop's default.
  layout_id: string | null
  // The sender identity it goes out as. On a draft null follows its
  // workflow's; once issued null is the company profile.
  sender_identity_id?: string | null
  // The recurring invoice that made it, if one did.
  recurring_invoice_id?: string | null
  lines: InvoiceLine[]
  totals: Totals
  created_at: string
  updated_at: string
}

export interface LineInput {
  // The saved line it is: a line copied from an order keeps its amounts
  // while its quantity, price and VAT code are sent as they were.
  id?: string | null
  description: string
  quantity_milli: number
  unit_price_minor: number
  vat_code_id: string | null
  product_id?: string | null
  sku_id?: string | null
  ledger_account_id?: string | null
}

// A draft as a whole; left-out fields take the customer's, then the
// shop's defaults.
export interface DraftInput {
  customer_id: string | null
  bill_to: BillTo | null
  reference: string | null
  currency: string | null
  prices_include_tax: boolean | null
  language: InvoiceLanguage | null
  issue_date: string | null
  payment_term_days: number | null
  // null takes the customer's workflow, then the shop's default.
  workflow_id: string | null
  notes: string | null
  layout_id: string | null
  lines: LineInput[] | null
}

// How an invoice asks to be paid, as printed under it.
// The payment of the order an issued invoice was made from: recorded when
// the invoice is issued, or why it is not (none / not_paid / recorded say
// nothing on the sheet).
export type OrderPaymentState = 'none' | 'not_paid' | 'recorded' | 'no_account' | 'not_booked' | 'amounts_differ' | 'ready'
export interface OrderPayment {
  state: OrderPaymentState
  method: string
  // The shop's name for the method; empty when it gave none.
  method_name: string
  channel: string
  order_number: string
  // The date it is recorded on, once it can be (ready).
  paid_on: string | null
  amount_minor: number
  order_total_minor: number
  note: string
}

export interface InvoicePayment {
  text: string
  reference: string
  // A draft's number and reference are the ones its series gives next,
  // final when it is issued.
  provisional: boolean
  // null while the shop follows the standard workflow without having stored it.
  workflow_id: string | null
  workflow_name: string
  /** The document language the text is in. */
  language: 'en' | 'nl' | 'pt-BR'
  /** The workflow's text in that language as typed, values in braces. */
  template: string
  /** A draft follows its workflow's text, which can be changed in place; an issued invoice keeps its own. */
  editable: boolean
  /** An issued invoice keeps its workflow's paid text; deleting its payment switches it back to the text asking for payment. */
  says_paid: boolean
}

export interface PaymentInput { paid_on: string; amount_minor: number; note?: string }

/** One page of invoices, newest first; total counts every match. */
export interface InvoicePage { data: Invoice[]; meta: { total: number; page: number; per_page: number } }

export type InvoiceListFilter = { status?: InvoiceStatus; state?: PaymentState; q?: string; customer_id?: string; sales_order_id?: string; recurring_invoice_id?: string; external?: 'true' | 'false'; rule_payment_failed?: 'true' }

// An invoice made elsewhere, as the API takes it: who was billed and the
// lines as on a draft, with the number and dates it was given.
export interface ExternalInput {
  number: string
  date: string
  due_date: string | null
  customer_id?: string | null
  bill_to?: BillTo
  reference?: string
  currency?: string
  prices_include_tax?: boolean
  language?: InvoiceLanguage
  notes?: string
  lines: LineInput[]
}

/** A bulk action over selected invoices (POST /invoices/bulk/{action}). */
export type BulkAction = 'send' | 'mark-sent' | 'pay' | 'delete'

export interface BulkInput {
  ids: string[]
  attach_ubl?: boolean
  issue_drafts?: boolean
  // send and mark-sent: one run sends each invoice once.
  idempotency_key?: string
}

/** What a bulk action did with one invoice; error_code says why not. */
export interface BulkOutcome {
  id: string
  ok: boolean
  error_code?: string
  /** With INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED: why the order's checkout payment is not recorded. */
  reason?: 'ready' | 'no_account' | 'not_booked' | 'amounts_differ'
}

/** Why two invoices look like one stored twice. */
export type InvoiceDuplicateReason = 'same_number' | 'same_order'

/** Where an invoice came from, as the duplicates list names it. */
export type InvoiceDuplicateSource = 'manual' | 'order' | 'recurring' | 'external' | 'bookkeeping_import'

/** An invoice as the duplicates list shows it (GET /invoices/duplicates). */
export interface InvoiceDuplicateSummary {
  id: string
  /** "" for a draft. */
  number: string
  status: InvoiceStatus
  /** Recorded from elsewhere. */
  external: boolean
  credit_note: boolean
  customer_id?: string | null
  bill_to_name: string
  reference: string
  issue_date?: string | null
  currency: string
  gross_minor: number
  paid_minor: number
  payments: number
  /** Times it was sent. */
  sends: number
  sales_order_id?: string | null
  /** The name of its original ("" for none). */
  original_name: string
  sources: InvoiceDuplicateSource[]
  created_at: string
}

/** What the order total repair does to an invoice ('' nothing: see skip_reason). */
export type OrderTotalRepairAction = '' | 'correct_in_place' | 'credit_and_reissue'
export type OrderTotalRepairSkip = '' | 'edited_by_hand' | 'credited' | 'currency' | 'payment_locked'

/** An invoice made from an order whose total is not the order's (GET/POST /invoices/order-total-repair). */
export interface OrderTotalRepairCase {
  /** total: another total than the order's; vat_code: the right total, a line under another VAT code. */
  reason: 'total' | 'vat_code'
  invoice_id: string
  invoice_number: string
  sales_order_id: string
  order_number: string
  currency: string
  order_total_minor: number
  invoice_total_minor: number
  difference_minor: number
  paid_minor: number
  sent: boolean
  period_filed: boolean
  action: OrderTotalRepairAction
  skip_reason: OrderTotalRepairSkip
  applied: boolean
  total_after_minor: number
  credit_note_id: string
  credit_note_number: string
  new_invoice_id: string
  new_invoice_number: string
  error: string
}

export interface OrderTotalRepair {
  checked: number
  cases: OrderTotalRepairCase[]
}

/** Past orders to invoice in bulk (#326): placed from..to, both included. */
export interface PastOrdersFilter {
  from: string
  to: string
  sources?: string[]
  payment_methods?: string[]
}

/** One order as the preview sees it: ready, or error_code says why not. */
export interface PastOrderCheck {
  sales_order_id: string
  number: string
  source: string
  payment_method: string
  currency: string
  occurred_at: string
  total_minor_units: number
  ready: boolean
  error_code?: string
}

export interface PastOrdersPreview {
  orders: PastOrderCheck[]
  /** The range holds more orders than one run takes (200). */
  more: boolean
}

/** One order's run: its invoice, or why none. */
export interface PastOrderOutcome {
  sales_order_id: string
  ok: boolean
  invoice_id?: string
  error_code?: string
}
