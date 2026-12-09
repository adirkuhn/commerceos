import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import type { PublicQuote } from '../quoteonline/api'
import { QuoteAnswerView } from '../quoteonline/QuoteAnswerView'
import { previewQuoteOnline } from './quotesApi'

// The page a quote's link opens, as its customer sees it: for the shop to
// look at, without answering.
export function QuoteOnlinePreview({ token, quoteId, onClose }: { token: string; quoteId: string; onClose: () => void }) {
  const { t } = useTranslation('quotes')
  const [quote, setQuote] = useState<PublicQuote | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let live = true
    previewQuoteOnline(token, quoteId).then(q => { if (live) setQuote(q) }).catch(e => { if (live) setError(apiErrorText(e) ?? t('online.previewFailed')) })
    return () => { live = false }
  }, [token, quoteId, t])

  return (
    <Dialog onClose={onClose} label={t('online.previewTitle')} className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={onClose} />
      <div className="relative w-full max-w-4xl max-h-[90vh] overflow-y-auto rounded-xl shadow-2xl border border-line bg-gray-50">
        <button type="button" onClick={onClose} aria-label={t('online.close')} className="absolute right-3 top-3 p-1 rounded hover:bg-gray-200"><X size={14} className="text-gray-500" /></button>
        {error && <p role="alert" className="p-6 text-xs text-danger">{error}</p>}
        {!error && !quote && <p className="p-6 text-xs text-gray-500">{t('online.loading')}</p>}
        {quote && <QuoteAnswerView quote={quote} preview />}
      </div>
    </Dialog>
  )
}
