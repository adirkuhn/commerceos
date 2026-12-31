export type MessageChannel = 'email' | 'sms' | 'whatsapp'

// invoices: the emails sent with an invoice, a credit note or a reminder;
// quotes: those sent with a quote; account: those about a customer's
// account; suppliers: those to a supplier; staff: the notifications to
// the shop's team (#409).
export type MessageCategory = 'purchase' | 'order_status' | 'stock_info' | 'tracking' | 'custom' | 'invoices' | 'quotes' | 'account' | 'suppliers' | 'staff'

// What sends a template no rule sends (#409).
export type SentWith = 'invoices' | 'quotes' | 'orders' | 'storefront' | 'customers' | 'purchase_orders' | 'notifications'

// The languages a template has words in (#297 part 4).
export type TemplateLanguage = 'en' | 'nl' | 'pt-BR'

// A template's words in one language.
export interface TemplateText {
  subject: string
  body: string
  text_body: string
  design?: Record<string, unknown> | null
}

// A language's words as saved; design left out keeps the stored one while
// the body is unchanged.
export interface TemplateTextInput {
  subject?: string
  body?: string
  text_body?: string
  design?: Record<string, unknown> | null
}

export interface MessageTemplate {
  id: string
  name: string
  category: MessageCategory
  channels: MessageChannel[]
  subject: string
  // Email body: HTML with {{token}} placeholders.
  body: string
  // WhatsApp/SMS text; empty means body is used.
  text_body?: string
  // The visual email editor's project data body was built from.
  design?: Record<string, unknown> | null
  // The language subject/body/text_body/design are in; '' for a template
  // saved before languages (the shop's).
  text_language: string
  // Its words in the other languages; a language not listed is missing.
  translations: Partial<Record<TemplateLanguage, TemplateText>>
  // The built-in default this template came from ('' when none).
  default_key?: string
  // Set when no rule sends it: the invoices, quotes or orders do (#409).
  sent_with?: SentWith
  // The trigger it previews with and takes its variables from.
  preview_trigger?: TriggerSubject
  // The workflows whose own text goes instead, in these languages.
  overridden_by?: TemplateOverride[]
  enabled: boolean
  created_at: string
  updated_at: string
}

// A workflow sending a text of its own instead of a template (#409).
export interface TemplateOverride {
  workflow_id: string
  workflow_name: string
  languages: TemplateLanguage[]
}

export interface CreateMessageTemplateInput {
  name: string
  category: MessageCategory
  channels: MessageChannel[]
  subject?: string
  body?: string
  text_body?: string
  design?: Record<string, unknown> | null
  // The default this template starts from; enables "reset to default".
  default_key?: string
  // The language subject/body/text_body are in, and the other languages'.
  text_language?: TemplateLanguage
  translations?: Partial<Record<TemplateLanguage, TemplateTextInput>>
}

export interface UpdateMessageTemplateInput extends CreateMessageTemplateInput {
  enabled: boolean
}

export type TriggerSubject =
  | 'pms.product.deleted'
  | 'storefront.order.placed'
  | 'pms.category.changed'
  | 'pms.product.changed'
  | 'payments.refund.manual_review_required'
  | 'payments.refund.issued'
  | 'integrations.connection.connected'
  | 'oms.sales_order.status_changed'
  | 'inventory.stock.changed'
  | 'shipping.shipment.fulfillment_signal'
  | 'shipping.shipment.stage_reached'
  | 'inventory.stock.close_to_expiry_reported'
  | 'inventory.product_stock.low_reached'
  | 'inventory.product_stock.out_reached'
  | 'oms.sales_order.created'
  | 'oms.sales_order.items_changed'
  | 'documents.invoice.email_due'
  | 'documents.invoice.email_paid'
  | 'documents.credit_note.email'
  | 'documents.invoice.email_reminder'
  | 'documents.quote.email'
  | 'documents.quote.email_online'
  | 'documents.quote.email_signed'
  | 'documents.sales_order.email'
  | 'storefront.customer.email_sign_in'
  | 'newsletter.subscriber.email_confirmation'
  | 'customers.email_change.email_confirm'
  | 'customers.email_change.email_changed'
  | 'customers.channel_contact.email_whatsapp_link'
  | 'procurement.supplier_issues.email'
  | 'notifications.notification.email'

export type Operator = 'eq' | 'neq' | 'in' | 'gt' | 'lt'

export interface Condition {
  field: string
  operator: Operator
  value: unknown
}

export interface AutomationRule {
  id: string
  name: string
  trigger_subject: TriggerSubject
  conditions: Condition[]
  template_id: string
  channel_override?: MessageChannel
  // Always emailed on top of whoever the trigger goes to.
  extra_recipients: string[]
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface CreateAutomationRuleInput {
  name: string
  trigger_subject: TriggerSubject
  conditions?: Condition[]
  template_id: string
  channel_override?: MessageChannel
  extra_recipients?: string[]
}

export interface UpdateAutomationRuleInput extends CreateAutomationRuleInput {
  enabled: boolean
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}

export interface TemplateVariable {
  name: string
  type: 'text' | 'list'
  example: unknown
  // For a list: what each repetition offers.
  fields: TemplateVariable[]
}

// A domain event a rule can fire on, with what its templates can use
// (backend GET /message-triggers).
export interface MessageTrigger {
  subject: TriggerSubject
  audience: 'customer' | 'staff'
  has_order: boolean
  // Set for the emails the documents send themselves: no rule fires on them.
  sent_with?: SentWith
  variables: TemplateVariable[]
  sample_data: Record<string, unknown>
}

export interface PreviewTemplateInput {
  trigger_subject: TriggerSubject
  subject?: string
  body?: string
  text_body?: string
  // The language the words are in: the sample's status name follows it.
  language?: TemplateLanguage
  // A main colour (#rrggbb) to try before it is saved (#387); empty: the
  // shop's email look.
  brand_color?: string
}

export interface TemplatePreview {
  subject: string
  html: string
  text: string
}

// A built-in default template (GET /message-template-defaults), in the
// store's language.
export interface MessageTemplateDefault {
  key: string
  trigger_subject: TriggerSubject
  name: string
  // One line on what the message is and when it is sent.
  description: string
  category: MessageCategory
  channels: MessageChannel[]
  subject: string
  body: string
  text_body: string
  // The language subject/body/text_body are in (the shop's).
  text_language?: string
  // The built-in words in every language.
  texts?: Partial<Record<TemplateLanguage, TemplateText>>
  // Set when no rule sends it (#409): no new template starts from it.
  sent_with?: SentWith
}

// Sent messages (GET /sent-emails): every email and WhatsApp message.
// "sent" = accepted by the mail server or WhatsApp connection; "skipped" =
// an automation rule matched but sent nothing; "sending" = going out now;
// "unknown" = saved as sending 15+ minutes ago and never ended (may or may
// not have gone, never sent again by itself); "scheduled" = a document
// email planned for later. Document emails (source invoice, quote, order)
// are read from the document's own sends; they stay with their document
// and are not deleted from here.
export type SentEmailStatus = 'sent' | 'failed' | 'skipped' | 'scheduled' | 'sending' | 'unknown'
export type SentEmailSource =
  | 'automation' | 'notification' | 'sign_in_link' | 'newsletter' | 'supplier_issues' | 'invoice'
  | 'quote' | 'order' | 'payment_reminder' | 'signed_quote' | 'order_update' | 'whatsapp_bot'
export type SentMessageChannel = 'email' | 'whatsapp'

export interface SentEmailSummary {
  id: string
  source: SentEmailSource
  channel: SentMessageChannel
  recipient: string
  subject: string
  status: SentEmailStatus
  // failed: the mail server's error; skipped: no_recipient | template_disabled.
  reason: string
  rule_id: string
  template_id: string
  trigger_subject: string
  // Invoice emails only: the invoice (or credit note) emailed.
  invoice_id: string
  invoice_number: string
  credit_note: boolean
  // Quote emails only: the quote emailed.
  quote_id: string
  quote_number: string
  // The sales order the message is about / the customer it went to; empty when none.
  sales_order_id: string
  order_number: string
  customer_id: string
  customer_name: string
  // The user who sent it; empty when an automation, a rule or the system did.
  sent_by: string
  // The language it was written in (en, nl, pt-BR); '' when not known.
  language: string
  created_at: string
  // Who read it: a read receipt said their mail app showed it, first read
  // first (one per address for a document email to several). Empty when no
  // receipt came -- it was sent, nothing more is known.
  reads: SentEmailRead[]
}

export interface SentEmailRead {
  recipient: string
  read_at: string
}

export interface SentEmail extends SentEmailSummary {
  html_body: string
}

export interface SentEmailList {
  items: SentEmailSummary[]
  total: number
  page: number
  per_page: number
}

export interface SentEmailFilter {
  status?: SentEmailStatus
  source?: SentEmailSource
  channel?: SentMessageChannel
  sales_order_id?: string
  customer_id?: string
  q?: string
  from?: string
  to?: string
  page?: number
  per_page?: number
}

// How long the shop keeps its saved messages (GET/PUT /sent-email-settings):
// keep_days null = forever (the default), else 1..36500 days.
export interface SentEmailSettings {
  keep_days: number | null
}

// Whether customer emails ask for a read receipt and where receipts go
// (address empty: the address each email goes out from).
// Which orders get the parcel messages (#343) and the refund messages
// (#342): Bol never, WooCommerce only when switched on.
export interface TrackingSettings {
  woocommerce: boolean
  woocommerce_refunds: boolean
}

export interface ReadReceiptSettingsInput {
  ask: boolean
  address: string
}

export interface ReadReceiptSettings extends ReadReceiptSettingsInput {
  // The address the shop's emails go out from; empty when not known.
  sender_address: string
  // Email-in reads a mailbox: receipts are only seen when they arrive there.
  email_in_on: boolean
}

// The shop's look in its built-in customer emails (#387): color and
// logo_url as chosen ('' when not), brand_color/brand_text_color as the
// emails use them (the built-in dark grey without a colour; white or dark
// text by contrast).
export interface EmailLook {
  color: string
  logo_url: string
  brand_color: string
  brand_text_color: string
}

// A change to the look: the colour ('' the built-in one) and whether to
// take the logo away. A logo only comes by uploading one.
export interface UpdateEmailLookInput {
  color: string
  remove_logo: boolean
}
