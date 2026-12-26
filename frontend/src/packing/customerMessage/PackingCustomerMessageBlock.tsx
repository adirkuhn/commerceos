import clsx from 'clsx'
import { Mail, MessageCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { PackingMessageState } from '../../scanner/types'
import { MAX_CUSTOMER_NOTE, type PackingCustomerMessage } from './usePackingCustomerMessage'
import { MessageLanguageField } from './MessageLanguageField'

// The scanner (dark) and the admin style the block their own way.
export interface MessageBlockAppearance {
  card: string
  title: string
  text: string
  muted: string
  warning: string
  input: string
  preview: string
}

export const SCANNER_MESSAGE_BLOCK: MessageBlockAppearance = {
  card: 'rounded-lg bg-night-800 border border-night-700 px-3 py-3 space-y-2',
  title: 'text-sm font-medium text-gray-100', text: 'text-sm text-gray-300', muted: 'text-xs text-gray-400',
  warning: 'text-xs text-amber-300',
  input: 'w-full rounded-lg bg-night-900 border border-night-700 px-3 py-2 text-base text-gray-100',
  preview: 'rounded-lg bg-white text-gray-900 w-full h-64',
}

export const ADMIN_MESSAGE_BLOCK: MessageBlockAppearance = {
  card: 'rounded-lg bg-raised border border-line px-3 py-3 space-y-2',
  title: 'text-sm font-medium text-ink', text: 'text-sm text-ink-2', muted: 'text-xs text-ink-4',
  warning: 'text-xs text-warning',
  input: 'w-full rounded-lg bg-canvas border border-line px-3 py-2 text-sm text-ink',
  preview: 'rounded-lg bg-white text-gray-900 w-full h-64 border border-line',
}

const NOT_READY: Record<Exclude<PackingMessageState, 'ready'>, string> = {
  no_rule: 'customerMessage.noRule',
  rule_disabled: 'customerMessage.ruleDisabled',
  template_disabled: 'customerMessage.templateDisabled',
  no_recipient: 'customerMessage.noRecipient',
}

interface Props {
  message: PackingCustomerMessage
  appearance: MessageBlockAppearance
}

// "Message the customer" on the review screen: who gets it and how, the
// real text in the shop's template, staff's note and the switch. Says why
// a message can't go (no rule, switched off, no email) -- finishing is
// never held up. Hidden with nothing refunded or replaced.
export function PackingCustomerMessageBlock({ message, appearance: a }: Props) {
  const { t } = useTranslation('packing')
  const { preview } = message
  if (!preview || preview.change_kind === 'none') {
    return message.error ? <p className={a.warning}>{message.error}</p> : null
  }
  const m = preview.message
  const whatsapp = m?.channel === 'whatsapp'
  return (
    <section aria-label={t('customerMessage.title')} className={a.card}>
      <label className="flex items-center gap-2">
        <input
          type="checkbox" checked={message.send} disabled={!message.ready}
          onChange={e => message.setSend(e.target.checked)}
          className="w-5 h-5 shrink-0"
        />
        <span className={a.title}>{t('customerMessage.title')}</span>
      </label>
      {m && m.state !== 'ready' && <p className={a.warning}>{t(NOT_READY[m.state] as 'customerMessage.noRule', { name: m.template_name })}</p>}
      {message.ready && !preview.default_on && !message.send && <p className={a.muted}>{t('customerMessage.offForMarketplace')}</p>}
      {m && m.state === 'ready' && (
        <>
          <p className={clsx(a.text, 'flex items-center gap-1.5 min-w-0')}>
            {whatsapp ? <MessageCircle size={14} className="shrink-0" aria-hidden /> : <Mail size={14} className="shrink-0" aria-hidden />}
            <span className="truncate">{t(whatsapp ? 'customerMessage.toWhatsApp' : 'customerMessage.toEmail', { recipient: m.recipient })}</span>
          </p>
          {message.send && (
            <>
              <label className="block space-y-1">
                <span className={a.muted}>{t('customerMessage.note')}</span>
                <textarea
                  value={message.note} maxLength={MAX_CUSTOMER_NOTE} rows={2}
                  onChange={e => message.setNote(e.target.value)}
                  placeholder={t('customerMessage.notePlaceholder')} className={a.input}
                />
              </label>
              <MessageLanguageField message={message} appearance={a} />
              {m.subject && <p className={a.muted}>{t('customerMessage.subject', { subject: m.subject })}</p>}
              {whatsapp
                ? <pre className={clsx(a.preview, 'whitespace-pre-wrap p-3 text-sm h-auto max-h-64 overflow-y-auto font-sans')}>{m.body}</pre>
                : <iframe title={t('customerMessage.previewTitle')} srcDoc={m.body} sandbox="" className={a.preview} />}
            </>
          )}
        </>
      )}
      {message.error && <p className={a.warning}>{message.error}</p>}
    </section>
  )
}
