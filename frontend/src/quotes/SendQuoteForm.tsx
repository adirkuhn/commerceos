import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DocumentSendForm, type DocumentSendMethod } from '../documents/DocumentSendForm'
import { DocumentSends } from '../documents/DocumentSends'
import { cancelQuoteSend, listQuoteSends, quoteEmail, sendQuote } from './quotesApi'
import type { QuoteSend } from './types'

// Sending a final quote: by email to one or more addresses (now or at a
// time picked), or marking it as sent when the shop sent it itself. The
// email starts as the standard one in the quote's language. When its
// workflow answers quotes online (signing), the email can carry a link
// where the customer accepts or declines it: on by default, with the
// workflow's own words.
export function SendQuoteForm({ token, quoteId, reference, initialTo, method = 'email', signing = false, onClose, onSent }: {
  token: string
  quoteId: string
  reference: string
  initialTo: string[]
  method?: DocumentSendMethod
  signing?: boolean
  onClose: () => void
  onSent: (s: QuoteSend) => void
}) {
  const { t } = useTranslation('quotes')
  const [online, setOnline] = useState(signing)
  // The workflow's answer may come once the form is open.
  useEffect(() => { setOnline(signing) }, [signing])
  return (
    <DocumentSendForm key={String(online)} title={t('send.title', { reference })} initialTo={initialTo} method={method}
      manualText={t('send.manualText')} failedText={t('send.failed')}
      load={() => quoteEmail(token, quoteId, online)}
      emailExtra={signing && (
        <label className="flex items-start gap-2 rounded-lg border border-line px-3 py-2 text-xs text-ink-2">
          <input type="checkbox" checked={online} onChange={e => setOnline(e.target.checked)} className="mt-0.5" />
          <span><span className="font-semibold">{t('send.online')}</span><br /><span className="text-2xs text-ink-4">{t('send.onlineHint')}</span></span>
        </label>
      )}
      onSubmit={async req => onSent(await sendQuote(token, quoteId, { ...req, online: req.method === 'email' && online }))}
      onClose={onClose} />
  )
}

// How the quote went (or will go) to the customer.
export function QuoteSends({ token, quoteId, version }: { token: string; quoteId: string; version?: string }) {
  return (
    <DocumentSends testId="quote-sends" version={`${quoteId}/${version ?? ''}`}
      list={() => listQuoteSends(token, quoteId)} cancel={id => cancelQuoteSend(token, quoteId, id)} />
  )
}
