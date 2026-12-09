import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, Download, XCircle } from 'lucide-react'
import { SignaturePad } from '../documents/SignaturePad'
import { formatDate } from '../format/date'
import type { PublicQuote } from './api'

const field = 'w-full px-3 py-2 text-sm rounded-lg bg-white border border-gray-300 text-gray-900 outline-none focus:ring-2 focus:ring-gray-400'

function money(minor: number, currency: string, lang: string) {
  try {
    return new Intl.NumberFormat(lang, { style: 'currency', currency }).format(minor / 100)
  } catch {
    return `${(minor / 100).toFixed(2)} ${currency}`
  }
}

// The customer is no user of the shop's: dates take the standard format.
function day(iso: string | null) {
  return iso ? formatDate(iso) : ''
}

// A quote as its customer sees it online, in the quote's own language:
// the quote, its PDF, and -- while it can still be answered -- accepting
// it with a signature or declining it. In preview (the shop's look at the
// page) nothing can be answered.
export function QuoteAnswerView({ quote, pdfHref, preview = false, onAccept, onReject }: {
  quote: PublicQuote
  pdfHref?: string
  preview?: boolean
  onAccept?: (in_: { name: string; email: string; signature: string }) => Promise<void>
  onReject?: (reason: string) => Promise<void>
}) {
  const lng = quote.language
  const { t } = useTranslation('quoteOnline', { lng })
  const { t: te } = useTranslation('errors', { lng })
  const [mode, setMode] = useState<'accept' | 'reject' | null>(null)
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [signature, setSignature] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const m = (minor: number) => money(minor, quote.currency, lng)

  const fail = (err: unknown) => {
    const code = (err as { code?: string })?.code
    setError(code ? te(code, { defaultValue: t('failed') }) : t('failed'))
  }

  async function accept(e: FormEvent) {
    e.preventDefault()
    if (!signature) {
      setError(te('QUOTE_SIGNATURE'))
      return
    }
    setBusy(true)
    setError('')
    try {
      await onAccept?.({ name: name.trim(), email: email.trim(), signature })
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }

  async function reject(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await onReject?.(reason.trim())
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div lang={lng} className="mx-auto max-w-3xl px-4 py-8 text-gray-900">
      {preview && <p className="mb-4 rounded-lg bg-amber-50 border border-amber-200 px-3 py-2 text-xs text-amber-800">{t('preview')}</p>}
      <header className="mb-6">
        <p className="text-sm text-gray-500">{quote.shop_name}</p>
        <h1 className="text-2xl font-semibold">{t('title', { number: quote.number })}</h1>
        <p className="mt-1 text-sm text-gray-600">
          {t('dated', { date: day(quote.quote_date) })}
          {quote.valid_until && <> · {t('validUntil', { date: day(quote.valid_until) })}</>}
        </p>
        {quote.customer_name && <p className="mt-1 text-sm text-gray-600">{t('for', { name: quote.customer_name })}</p>}
        {quote.reference && <p className="mt-1 text-sm text-gray-600">{quote.reference}</p>}
      </header>

      <div className="overflow-x-auto rounded-xl border border-gray-200 bg-white">
        <table className="w-full text-sm">
          <thead className="bg-gray-50 text-left text-xs text-gray-500">
            <tr>
              <th className="px-3 py-2 font-medium">{t('description')}</th>
              <th className="px-3 py-2 font-medium text-right">{t('quantity')}</th>
              <th className="px-3 py-2 font-medium text-right">{t('price')}</th>
              <th className="px-3 py-2 font-medium text-right">{t('amount')}</th>
            </tr>
          </thead>
          <tbody>
            {quote.lines.map((l, i) => (
              <tr key={i} className="border-t border-gray-100">
                <td className="px-3 py-2">{l.description}</td>
                <td className="px-3 py-2 text-right tabular-nums">{new Intl.NumberFormat(lng).format(l.quantity_milli / 1000)}</td>
                <td className="px-3 py-2 text-right tabular-nums">{m(l.unit_price_minor)}</td>
                <td className="px-3 py-2 text-right tabular-nums">{m(l.amount_minor)}</td>
              </tr>
            ))}
          </tbody>
          <tfoot className="border-t border-gray-200 text-sm">
            <tr><td colSpan={3} className="px-3 py-1.5 text-right text-gray-500">{t('net')}</td><td className="px-3 py-1.5 text-right tabular-nums">{m(quote.net_minor)}</td></tr>
            <tr><td colSpan={3} className="px-3 py-1.5 text-right text-gray-500">{t('vat')}</td><td className="px-3 py-1.5 text-right tabular-nums">{m(quote.vat_minor)}</td></tr>
            <tr><td colSpan={3} className="px-3 py-2 text-right font-semibold">{t('total')}</td><td data-testid="quote-total" className="px-3 py-2 text-right font-semibold tabular-nums">{m(quote.gross_minor)}</td></tr>
          </tfoot>
        </table>
      </div>
      {quote.notes && <p className="mt-3 whitespace-pre-line text-sm text-gray-600">{quote.notes}</p>}
      {pdfHref && (
        <a href={pdfHref} target="_blank" rel="noreferrer" className="mt-4 inline-flex items-center gap-1.5 text-sm font-medium text-gray-900 underline">
          <Download size={14} /> {t('pdf')}
        </a>
      )}

      <section className="mt-8 rounded-xl border border-gray-200 bg-white p-5" aria-live="polite">
        {quote.answer === 'accepted' && (
          <p role="status" className="flex items-center gap-2 text-sm font-medium text-green-700">
            <CheckCircle2 size={16} /> {t('accepted', { name: quote.signer_name, date: day(quote.answered_at) })}
          </p>
        )}
        {quote.answer === 'rejected' && (
          <p role="status" className="flex items-center gap-2 text-sm font-medium text-gray-700">
            <XCircle size={16} /> {t('rejected', { date: day(quote.answered_at) })}
          </p>
        )}
        {!quote.answer && !quote.answerable && <p role="status" className="text-sm text-gray-700">{t('expired', { shop: quote.shop_name })}</p>}

        {quote.answerable && mode === null && (
          <div className="flex flex-wrap gap-2">
            <p className="w-full text-sm text-gray-700 mb-1">{t('ask')}</p>
            <button type="button" disabled={preview} onClick={() => { setMode('accept'); setError('') }}
              className="rounded-lg bg-gray-900 px-4 py-2 text-sm font-semibold text-white hover:bg-gray-800 disabled:opacity-50">{t('accept')}</button>
            <button type="button" disabled={preview} onClick={() => { setMode('reject'); setError('') }}
              className="rounded-lg border border-gray-300 px-4 py-2 text-sm font-semibold text-gray-800 hover:bg-gray-50 disabled:opacity-50">{t('reject')}</button>
          </div>
        )}

        {quote.answerable && mode === 'accept' && (
          <form onSubmit={accept} noValidate className="space-y-3">
            <h2 className="text-base font-semibold">{t('acceptTitle')}</h2>
            <p className="text-sm text-gray-600">{t('acceptText', { total: m(quote.gross_minor), shop: quote.shop_name })}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="text-xs font-medium text-gray-600">{t('name')}
                <input value={name} onChange={e => setName(e.target.value)} maxLength={120} autoComplete="name" required className={field} />
              </label>
              <label className="text-xs font-medium text-gray-600">{t('email')}
                <input type="email" value={email} onChange={e => setEmail(e.target.value)} maxLength={320} autoComplete="email" required className={field} />
              </label>
            </div>
            <div>
              <p className="text-xs font-medium text-gray-600 mb-1">{t('signature')}</p>
              <SignaturePad label={t('signatureBox')} clearLabel={t('clear')} onChange={setSignature} />
            </div>
            <p className="text-xs text-gray-500">{t('recorded')}</p>
            {error && <p role="alert" className="text-sm text-red-700">{error}</p>}
            <div className="flex gap-2">
              <button type="submit" disabled={busy} className="rounded-lg bg-gray-900 px-4 py-2 text-sm font-semibold text-white hover:bg-gray-800 disabled:opacity-50">
                {busy ? t('busy') : t('acceptSubmit')}
              </button>
              <button type="button" disabled={busy} onClick={() => setMode(null)} className="rounded-lg border border-gray-300 px-4 py-2 text-sm text-gray-800">{t('back')}</button>
            </div>
          </form>
        )}

        {quote.answerable && mode === 'reject' && (
          <form onSubmit={reject} className="space-y-3">
            <h2 className="text-base font-semibold">{t('rejectTitle')}</h2>
            <label className="block text-xs font-medium text-gray-600">{t('reason')}
              <textarea value={reason} onChange={e => setReason(e.target.value)} maxLength={2000} rows={4} className={field} />
            </label>
            {error && <p role="alert" className="text-sm text-red-700">{error}</p>}
            <div className="flex gap-2">
              <button type="submit" disabled={busy} className="rounded-lg bg-gray-900 px-4 py-2 text-sm font-semibold text-white hover:bg-gray-800 disabled:opacity-50">
                {busy ? t('busy') : t('rejectSubmit')}
              </button>
              <button type="button" disabled={busy} onClick={() => setMode(null)} className="rounded-lg border border-gray-300 px-4 py-2 text-sm text-gray-800">{t('back')}</button>
            </div>
          </form>
        )}
      </section>
      <p className="mt-6 text-center text-xs text-gray-400">{t('questions', { shop: quote.shop_name, email: quote.shop_email })}</p>
    </div>
  )
}
