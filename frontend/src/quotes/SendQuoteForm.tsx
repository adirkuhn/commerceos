import { useTranslation } from 'react-i18next'
import { DocumentSendForm, type DocumentSendMethod } from '../documents/DocumentSendForm'
import { DocumentSends } from '../documents/DocumentSends'
import { cancelQuoteSend, listQuoteSends, quoteEmail, sendQuote } from './quotesApi'
import type { QuoteSend } from './types'

// Sending a final quote: by email to one or more addresses (now or at a
// time picked), or marking it as sent when the shop sent it itself. The
// email starts as the standard one in the quote's language.
export function SendQuoteForm({ token, quoteId, reference, initialTo, method = 'email', onClose, onSent }: {
  token: string
  quoteId: string
  reference: string
  initialTo: string[]
  method?: DocumentSendMethod
  onClose: () => void
  onSent: (s: QuoteSend) => void
}) {
  const { t } = useTranslation('quotes')
  return (
    <DocumentSendForm title={t('send.title', { reference })} initialTo={initialTo} method={method}
      manualText={t('send.manualText')} failedText={t('send.failed')}
      load={() => quoteEmail(token, quoteId)}
      onSubmit={async req => onSent(await sendQuote(token, quoteId, req))}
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
