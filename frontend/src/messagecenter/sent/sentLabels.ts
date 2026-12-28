import type { TFunction } from 'i18next'
import type { SentEmailSource, SentEmailStatus, SentEmailSummary, SentMessageChannel } from '../types'

export const SENT_EMAIL_STATUSES: SentEmailStatus[] = ['sent', 'failed', 'skipped', 'scheduled', 'sending', 'unknown']
export const SENT_EMAIL_SOURCES: SentEmailSource[] = [
  'automation', 'notification', 'sign_in_link', 'newsletter', 'supplier_issues', 'invoice',
  'quote', 'order', 'payment_reminder', 'signed_quote', 'order_update', 'whatsapp_bot',
]
export const SENT_MESSAGE_CHANNELS: SentMessageChannel[] = ['email', 'whatsapp']

// Document emails are read from the document's own sends: they stay with
// the invoice, quote or order and are not deleted from the Sent list.
const DOCUMENT_SOURCES: readonly SentEmailSource[] = ['invoice', 'quote', 'order']
export function isDocumentEmail(e: Pick<SentEmailSummary, 'source'>): boolean {
  return DOCUMENT_SOURCES.includes(e.source)
}

export const sentChannelLabels = (t: TFunction<'messages'>): Record<SentMessageChannel, string> => ({
  email: t('sent.channel.email'), whatsapp: t('sent.channel.whatsapp'),
})

export const sentStatusLabels = (t: TFunction<'messages'>): Record<SentEmailStatus, string> => ({
  sent: t('sent.status.sent'), failed: t('sent.status.failed'), skipped: t('sent.status.skipped'),
  scheduled: t('sent.status.scheduled'), sending: t('sent.status.sending'), unknown: t('sent.status.unknown'),
})

export const sentSourceLabels = (t: TFunction<'messages'>): Record<SentEmailSource, string> => ({
  automation: t('sent.source.automation'), notification: t('sent.source.notification'),
  sign_in_link: t('sent.source.sign_in_link'), newsletter: t('sent.source.newsletter'),
  supplier_issues: t('sent.source.supplier_issues'), invoice: t('sent.source.invoice'),
  quote: t('sent.source.quote'), order: t('sent.source.order'), payment_reminder: t('sent.source.payment_reminder'),
  signed_quote: t('sent.source.signed_quote'), order_update: t('sent.source.order_update'), whatsapp_bot: t('sent.source.whatsapp_bot'),
})

// The hint on a status: what "sending" and "unknown" mean for the shop.
export function sentStatusHint(t: TFunction<'messages'>, status: SentEmailStatus): string | undefined {
  if (status === 'unknown') return t('sent.statusHint.unknown')
  if (status === 'sending') return t('sent.statusHint.sending')
  return undefined
}

// invoiceLabel names the invoice (or credit note) an invoice email sent.
export function invoiceLabel(t: TFunction<'messages'>, e: Pick<SentEmailSummary, 'invoice_number' | 'credit_note'>): string {
  return e.credit_note ? t('sent.creditNoteNumber', { number: e.invoice_number }) : t('sent.invoiceNumber', { number: e.invoice_number })
}

// quoteLabel names the quote a quote email sent.
export function quoteLabel(t: TFunction<'messages'>, e: Pick<SentEmailSummary, 'quote_number'>): string {
  return t('sent.quoteNumber', { number: e.quote_number })
}

// orderLabel names the sales order a message is about.
export function orderLabel(t: TFunction<'messages'>, e: Pick<SentEmailSummary, 'order_number'>): string {
  return t('sent.orderNumber', { number: e.order_number })
}

// sentReason explains a failed or skipped email: skip codes are translated,
// a mail server's error is shown as it came.
export function sentReason(t: TFunction<'messages'>, e: Pick<SentEmailSummary, 'status' | 'reason'>): string {
  if (e.status === 'unknown') return t('sent.reason.unknown')
  if (e.status === 'skipped') {
    if (e.reason === 'no_recipient') return t('sent.reason.noRecipient')
    if (e.reason === 'template_disabled') return t('sent.reason.templateDisabled')
    if (e.reason === 'told_already') return t('sent.reason.toldAlready')
    if (e.reason === 'chose_whatsapp') return t('sent.reason.choseWhatsApp')
  }
  return e.reason
}

// readLines says who read a message, from its read receipts: "Read on
// <date>" for a message to one address, "Read by <address> on <date>" per
// reader when it went to several. None without a receipt: the message just
// shows as sent, never as not read.
export function readLines(t: TFunction<'messages'>, e: Pick<SentEmailSummary, 'recipient' | 'reads'>, formatDate: (iso: string) => string): string[] {
  const reads = e.reads ?? []
  if (reads.length === 0) return []
  const several = reads.length > 1 || e.recipient.includes(',')
  return reads.map(r => several
    ? t('sent.read.byOn', { recipient: r.recipient, date: formatDate(r.read_at) })
    : t('sent.read.on', { date: formatDate(r.read_at) }))
}

export const STATUS_CLASSES: Record<SentEmailStatus, string> = {
  sent: 'text-success', failed: 'text-danger', skipped: 'text-ink-4',
  scheduled: 'text-ink-3', sending: 'text-ink-3', unknown: 'text-warning',
}

// dayStart / dayEnd turn a YYYY-MM-DD filter into the API's [from, to)
// moments, in the viewer's time zone.
export function dayStart(day: string): string {
  return new Date(`${day}T00:00:00`).toISOString()
}

export function dayEnd(day: string): string {
  const d = new Date(`${day}T00:00:00`)
  d.setDate(d.getDate() + 1)
  return d.toISOString()
}
