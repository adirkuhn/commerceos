import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { acceptQuote, openQuote, quotePdfUrl, rejectQuote, type PublicQuote } from './api'
import { QuoteAnswerView } from './QuoteAnswerView'

/** The token in a /q/{token} address; '' for any other. */
export function quoteToken(pathname: string): string {
  const m = /^\/q\/([A-Za-z0-9_-]+)\/?$/.exec(pathname)
  return m ? m[1] : ''
}

// The page a quote's email links to: no login, the link's token is the
// key. A wrong or expired link shows that it does not work (any more).
export function QuoteAnswerPage({ token }: { token: string }) {
  const { t } = useTranslation('quoteOnline')
  const [quote, setQuote] = useState<PublicQuote | null>(null)
  const [gone, setGone] = useState(false)

  useEffect(() => {
    let live = true
    openQuote(token).then(q => { if (live) setQuote(q) }).catch(() => { if (live) setGone(true) })
    return () => { live = false }
  }, [token])

  return (
    <main className="min-h-screen bg-gray-50">
      {gone && (
        <div className="mx-auto max-w-md px-4 py-24 text-center">
          <h1 className="text-lg font-semibold text-gray-900">{t('goneTitle')}</h1>
          <p className="mt-2 text-sm text-gray-600">{t('goneText')}</p>
        </div>
      )}
      {!gone && !quote && <p className="py-24 text-center text-sm text-gray-500">{t('loading')}</p>}
      {quote && (
        <QuoteAnswerView quote={quote} pdfHref={quotePdfUrl(token)}
          onAccept={async in_ => setQuote(await acceptQuote(token, in_))}
          onReject={async reason => setQuote(await rejectQuote(token, reason))} />
      )}
    </main>
  )
}
