import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { PenLine, X } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { RailSection } from '../documents/DocumentSheet'
import { SignaturePad } from '../documents/SignaturePad'
import { useDateFormat } from '../format/DateFormatProvider'
import { quoteAnswering, signQuoteAsShop } from './quotesApi'
import { QuoteStatusBadge } from './QuoteStatusBadge'
import type { QuoteAnswering as Answering } from './types'

/** Loads where a quote stands online again whenever version changes. */
export function useQuoteAnswering(token: string, quoteId: string | null, version: string) {
  const [data, setData] = useState<Answering | null>(null)
  useEffect(() => {
    if (!quoteId) return
    let live = true
    quoteAnswering(token, quoteId).then(a => { if (live) setData(a) }).catch(() => { if (live) setData(null) })
    return () => { live = false }
  }, [token, quoteId, version])
  return [data, setData] as const
}

// A final quote's online answering in the page's side rail: where it
// stands, until when its link works, the shop's signature (signed here
// before sending, when its workflow allows) and the customer's answer.
export function QuoteAnsweringSection({ token, quoteId, answering, onSigned, onSignedPdf }: {
  token: string
  quoteId: string
  answering: Answering
  onSigned: (a: Answering) => void
  onSignedPdf: () => void
}) {
  const { t } = useTranslation('quotes')
  const { formatDateTime } = useDateFormat()
  const [signing, setSigning] = useState(false)
  const a = answering
  if (!a.signing && !a.answer) return null
  return (
    <RailSection title={t('online.section')}>
      <div data-testid="quote-answering" className="space-y-1.5 text-2xs text-ink-3">
        <p className="flex items-center gap-2"><QuoteStatusBadge status={a.status} /></p>
        {a.link_expires_at && !a.answer && <p>{t('online.linkUntil', { date: formatDateTime(a.link_expires_at) })}</p>}
        {!a.link_expires_at && !a.answer && <p>{t('online.noLink')}</p>}
        {a.shop_signer && <p>{t('online.shopSigned', { name: a.shop_signer.name, date: formatDateTime(a.shop_signer.signed_at) })}</p>}
        {a.customer_signer && (
          <p className="text-ink-2">{t('online.customerSigned', { name: a.customer_signer.name, email: a.customer_signer.email ?? '', date: formatDateTime(a.customer_signer.signed_at) })}</p>
        )}
        {a.answer === 'rejected' && (
          <p className="text-ink-2">{t('online.rejected', { date: formatDateTime(a.answered_at) })}{a.reject_reason && <>: “{a.reject_reason}”</>}</p>
        )}
        {a.answer === 'accepted' && (
          <button type="button" onClick={onSignedPdf} className="font-medium text-accent hover:underline">{t('online.signedPdf')}</button>
        )}
        {a.shop_signs_first && !a.answer && !a.shop_signer && a.status !== 'draft' && (
          <button type="button" onClick={() => setSigning(true)}
            className="mt-1 flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border border-line text-xs font-semibold text-ink-2 hover:bg-hover">
            <PenLine size={12} /> {t('online.signAsShop')}
          </button>
        )}
      </div>
      {signing && (
        <ShopSignDialog token={token} quoteId={quoteId} onClose={() => setSigning(false)} onSigned={s => { setSigning(false); onSigned(s) }} />
      )}
    </RailSection>
  )
}

function ShopSignDialog({ token, quoteId, onClose, onSigned }: { token: string; quoteId: string; onClose: () => void; onSigned: (a: Answering) => void }) {
  const { t } = useTranslation('quotes')
  const [name, setName] = useState('')
  const [signature, setSignature] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!signature) {
      setError(t('online.drawFirst'))
      return
    }
    setBusy(true)
    setError('')
    try {
      onSigned(await signQuoteAsShop(token, quoteId, name.trim(), signature))
    } catch (err) {
      setError(apiErrorText(err) ?? t('online.signFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog onClose={onClose} dismissible={!busy} label={t('online.signTitle')} className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={busy ? undefined : onClose} />
      <form onSubmit={submit} noValidate className="relative w-full max-w-lg bg-raised rounded-xl shadow-2xl border border-line p-5 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-ink">{t('online.signTitle')}</h3>
          <button type="button" onClick={onClose} disabled={busy} aria-label={t('online.cancel')}><X size={14} className="text-ink-4" /></button>
        </div>
        <p className="text-xs text-ink-3">{t('online.signText')}</p>
        <label className="block text-2xs font-medium text-ink-4">{t('online.signerName')}
          <input value={name} onChange={e => setName(e.target.value)} maxLength={120}
            className="mt-1 w-full px-3 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
        </label>
        <SignaturePad label={t('online.signatureBox')} clearLabel={t('online.clear')} onChange={setSignature} />
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={busy} className="px-3 py-2 rounded-lg border border-line text-xs font-semibold text-ink-2 hover:bg-hover">{t('online.cancel')}</button>
          <button type="submit" disabled={busy} className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('online.busy') : t('online.sign')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
