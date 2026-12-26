import type { MouseEvent, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Mail, MessageCircle } from 'lucide-react'
import { EntityLink } from '../../entities/EntityLink'
import type { SentEmailSummary, SentMessageChannel } from '../types'
import { useDateFormat } from '../../format/DateFormatProvider'
import { LANGUAGE_NAME_KEYS, isTemplateLanguage } from '../languages/templateTexts'
import { STATUS_CLASSES, invoiceLabel, orderLabel, quoteLabel, readLines, sentChannelLabels, sentReason, sentStatusHint, sentStatusLabels } from './sentLabels'

const LINK = 'text-accent hover:underline'

// A link inside a clickable row opens its record, not the row's message.
function stop(ev: MouseEvent) {
  ev.stopPropagation()
}

// NoRowClick keeps a click on what it holds (a link) from opening the row.
export function NoRowClick({ children }: { children: ReactNode }) {
  return <span onClick={stop}>{children}</span>
}

// ChannelBadge shows how a message went: email or WhatsApp.
export function ChannelBadge({ channel }: { channel: SentMessageChannel }) {
  const { t } = useTranslation('messages')
  const Icon = channel === 'whatsapp' ? MessageCircle : Mail
  return (
    <span className="inline-flex items-center gap-1 whitespace-nowrap">
      <Icon size={12} aria-hidden className={channel === 'whatsapp' ? 'text-success' : 'text-ink-4'} />
      {sentChannelLabels(t)[channel]}
    </span>
  )
}

// DocumentLink links a document email to the invoice (or credit note) or
// quote it sent; null for any other message.
export function DocumentLink({ e }: { e: SentEmailSummary }) {
  const { t } = useTranslation('messages')
  if (e.invoice_id) {
    return <EntityLink type="invoice" id={e.invoice_id} className={LINK}>{invoiceLabel(t, e)}</EntityLink>
  }
  if (e.quote_id) {
    return <EntityLink type="quote" id={e.quote_id} className={LINK}>{quoteLabel(t, e)}</EntityLink>
  }
  return null
}

// OrderLink links the sales order a message is about, labelled with its number.
export function OrderLink({ e }: { e: SentEmailSummary }) {
  const { t } = useTranslation('messages')
  if (!e.sales_order_id) return null
  return <EntityLink type="order" id={e.sales_order_id} className={LINK}>{orderLabel(t, e)}</EntityLink>
}

// CustomerLink links the customer a message went to.
export function CustomerLink({ e }: { e: SentEmailSummary }) {
  if (!e.customer_id) return null
  return <EntityLink type="customer" id={e.customer_id} className={LINK}>{e.customer_name || e.recipient}</EntityLink>
}

// SentStatus is a message's status; "sending" and "unknown" carry a hint
// on what they mean, and failed/skipped say why when compact is off.
// A read receipt adds who read it and when ("Read on ..."); without one a
// sent message just shows "Sent".
export function SentStatus({ e, compact = false }: { e: SentEmailSummary; compact?: boolean }) {
  const { t } = useTranslation('messages')
  const { formatDateTime } = useDateFormat()
  const reason = sentReason(t, e)
  const reads = readLines(t, e, formatDateTime)
  return (
    <>
      <span className={STATUS_CLASSES[e.status]} title={sentStatusHint(t, e.status)}>{sentStatusLabels(t)[e.status]}</span>
      {reads.map(line => (
        <span key={line} className="block text-2xs text-ink-3 whitespace-nowrap" title={t('sent.read.hint')}>{line}</span>
      ))}
      {!compact && reason && <span className="block text-2xs text-ink-4 max-w-[220px] truncate" title={reason}>{reason}</span>}
    </>
  )
}

// MessageLanguage names the language a message was written in; a dash
// when not known (sent before languages were kept).
export function MessageLanguage({ language }: { language: string }) {
  const { t } = useTranslation('messages')
  if (!isTemplateLanguage(language)) return <span className="text-ink-4">—</span>
  return <span className="whitespace-nowrap">{t(`languages.${LANGUAGE_NAME_KEYS[language]}`)}</span>
}
