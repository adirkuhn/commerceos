import { useCallback, useEffect, useState, type FormEvent } from 'react'
import clsx from 'clsx'
import { Search, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { parseMinor } from '../invoices/numbers'
import { linkTransaction, searchPayments } from './api'
import { MATCH_KIND, type FoundTransaction, type MatchKind, type PaymentSearchFilter, type PaymentSearchPage, type TransactionSuggestion } from './types'
import { amountText, backdrop, input, label, overlay, panel, primary, secondary } from './ui'
import { BookedOnNote } from './BookedOnNote'

const PER_PAGE = 20

// The server searches the text only from this many letters and digits on;
// a shorter text is left out of the search.
const MIN_TEXT = 3
const tooShort = (q: string) => q.trim() !== '' && (q.match(/[\p{L}\p{N}]/gu)?.length ?? 0) < MIN_TEXT

interface Filters { q: string; from: string; to: string; min: string; max: string }
const noFilters: Filters = { q: '', from: '', to: '', min: '', max: '' }

/** What is still open of a transaction, with its sign. */
const openOf = (f: FoundTransaction) => f.transaction.amount_minor - f.transaction.linked_minor

// LinkPaymentDialog finds a sales invoice's or incoming document's payment
// among all the shop's bank transactions and links it, as matching it from
// the transaction does (POST /bank-transactions/{id}/matches). The likely
// ones come first, with why; then any the filters find, matched or not.
// A transaction with nothing left cannot be chosen. A payment typed in by
// hand of the amount linked is linked instead of a second one added.
export function LinkPaymentDialog({ token, kind, documentId, onClose, onLinked }: {
  token: string
  kind: MatchKind
  documentId: string
  onClose: () => void
  onLinked: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [filters, setFilters] = useState<Filters>(noFilters)
  const [applied, setApplied] = useState<Filters>(noFilters)
  const [page, setPage] = useState(1)
  const [found, setFound] = useState<PaymentSearchPage | null>(null)
  const [error, setError] = useState('')
  const [chosen, setChosen] = useState<FoundTransaction | null>(null)
  const [amount, setAmount] = useState('')
  const [useWaiting, setUseWaiting] = useState(true)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setError('')
    const f: PaymentSearchFilter = kind === MATCH_KIND.invoice ? { invoice_id: documentId } : { incoming_document_id: documentId }
    f.page = page
    f.per_page = PER_PAGE
    if (applied.q.trim()) f.q = applied.q.trim()
    if (applied.from) f.from = applied.from
    if (applied.to) f.to = applied.to
    const min = applied.min.trim() ? parseMinor(applied.min) : null
    const max = applied.max.trim() ? parseMinor(applied.max) : null
    if (min !== null) f.amount_min = Math.abs(min)
    if (max !== null) f.amount_max = Math.abs(max)
    try {
      setFound(await searchPayments(token, f))
    } catch (e) {
      setError(apiErrorText(e) ?? t('linkPayment.failed'))
    }
  }, [token, kind, documentId, applied, page, t])

  useEffect(() => { void load() }, [load])

  const target = found?.data.target
  const currency = target?.currency ?? 'EUR'

  function search(e: FormEvent) {
    e.preventDefault()
    setPage(1)
    setApplied(filters)
  }

  function choose(f: FoundTransaction) {
    if (!target) return
    const left = Math.abs(openOf(f))
    const owed = target.open_minor > 0 ? target.open_minor : (target.waiting_payments[0]?.amount_minor ?? left)
    setChosen(f)
    setAmount(amountText(Math.min(owed, left)))
    setUseWaiting(true)
  }

  const typed = parseMinor(amount)
  const minor = typed === null ? null : Math.abs(typed)
  // A payment typed in of just this amount: linked instead of a new one.
  const waiting = target?.waiting_payments.find(w => w.amount_minor === minor) ?? null

  async function link() {
    if (!chosen || !target || minor === null || minor === 0) return
    setBusy(true)
    setError('')
    const doc = kind === MATCH_KIND.invoice ? { invoice_id: documentId } : { incoming_document_id: documentId }
    try {
      await linkTransaction(token, chosen.transaction.id, waiting && useWaiting ? { ...doc, payment_id: waiting.id } : { ...doc, amount_minor: minor })
      onLinked()
    } catch (e) {
      setError(apiErrorText(e) ?? t('linkPayment.failed'))
    } finally {
      setBusy(false)
    }
  }

  const row = (f: FoundTransaction, extra?: TransactionSuggestion) => {
    const tx = f.transaction
    const left = openOf(f)
    const none = left === 0
    return (
      <li key={tx.id}>
        <button type="button" disabled={none} onClick={() => choose(f)} aria-pressed={chosen?.transaction.id === tx.id}
          className={clsx('w-full text-left grid grid-cols-[5.5rem_1fr_auto] gap-x-3 gap-y-0.5 rounded-lg px-2 py-1.5 text-xs',
            none ? 'opacity-60 cursor-not-allowed' : 'hover:bg-hover',
            chosen?.transaction.id === tx.id && 'ring-1 ring-focus bg-hover')}>
          <span className="text-ink-3">{formatDate(tx.booking_date)}</span>
          <span className="min-w-0 truncate text-ink">
            {tx.counterparty_name || '—'} <span className="text-ink-4">· {f.account_name}</span>
          </span>
          <span className="text-right tabular-nums font-medium text-ink"><Money minor={tx.amount_minor} currency={currency} /></span>
          <span />
          <span className="min-w-0 truncate text-ink-4">{tx.description}</span>
          <span className="text-right text-2xs">
            {none
              ? <span className="text-ink-4">{t('linkPayment.nothingLeft')}</span>
              : tx.linked_minor !== 0
                ? <span className="text-warning">{t('linkPayment.left')} <Money minor={Math.abs(left)} currency={currency} /></span>
                : null}
          </span>
          {extra && (
            <span className="col-start-2 col-span-2 flex flex-wrap gap-1">
              {extra.best && <span className="rounded-full bg-success/10 px-1.5 text-2xs font-medium text-success">{t('linkPayment.best')}</span>}
              {extra.reasons.map(r => (
                <span key={r} className="rounded-full bg-ink-4/10 px-1.5 text-2xs text-ink-3">{t(`linkPayment.reason.${r}`)}</span>
              ))}
            </span>
          )}
        </button>
      </li>
    )
  }

  const total = found?.meta.total ?? 0
  const pages = Math.max(1, Math.ceil(total / PER_PAGE))
  const set = (k: keyof Filters) => (e: { target: { value: string } }) => setFilters(f => ({ ...f, [k]: e.target.value }))

  return (
    <div className={overlay} role="dialog" aria-modal="true" aria-label={t('linkPayment.title')}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-3xl`}>
        <div className="flex items-start gap-3 mb-3">
          <div className="flex-1">
            <h2 className="text-sm font-semibold text-ink">{t('linkPayment.title')}</h2>
            {target && (
              <p className="text-xs text-ink-4">
                {target.label || '—'} · {target.money_in ? t('linkPayment.moneyIn') : t('linkPayment.moneyOut')}
                {target.open_minor > 0 && <> · {t('linkPayment.open')} <Money minor={target.open_minor} currency={currency} /></>}
              </p>
            )}
          </div>
          <button type="button" onClick={onClose} aria-label={t('linkPayment.close')} className="p-1 text-ink-4 hover:text-ink"><X size={15} /></button>
        </div>

        <form onSubmit={search} className="grid grid-cols-2 sm:grid-cols-6 gap-2 mb-3 items-end">
          <div className="col-span-2">
            <label htmlFor="lp-q" className={label}>{t('linkPayment.text')}</label>
            <input id="lp-q" value={filters.q} onChange={set('q')} placeholder={t('linkPayment.textHint')} className={input}
              aria-describedby={tooShort(filters.q) ? 'lp-q-short' : undefined} />
            {tooShort(filters.q) && <p id="lp-q-short" className="mt-0.5 text-2xs text-warning">{t('linkPayment.textTooShort')}</p>}
          </div>
          <div>
            <label htmlFor="lp-from" className={label}>{t('linkPayment.from')}</label>
            <input id="lp-from" type="date" value={filters.from} onChange={set('from')} className={input} />
          </div>
          <div>
            <label htmlFor="lp-to" className={label}>{t('linkPayment.to')}</label>
            <input id="lp-to" type="date" value={filters.to} onChange={set('to')} className={input} />
          </div>
          <div>
            <label htmlFor="lp-min" className={label}>{t('linkPayment.amountMin')}</label>
            <input id="lp-min" inputMode="decimal" value={filters.min} onChange={set('min')} className={input} />
          </div>
          <div>
            <label htmlFor="lp-max" className={label}>{t('linkPayment.amountMax')}</label>
            <input id="lp-max" inputMode="decimal" value={filters.max} onChange={set('max')} className={input} />
          </div>
          <button type="submit" className={`${secondary} col-span-2 sm:col-span-6 justify-center`}><Search size={13} />{t('linkPayment.search')}</button>
        </form>

        {error && <p role="alert" className="mb-2 text-xs text-danger">{error}</p>}
        {!found && !error && <p className="text-xs text-ink-4">{t('linkPayment.loading')}</p>}

        {found && (
          <>
            <section aria-label={t('linkPayment.suggestions')} className="mb-3">
              <h3 className="text-2xs font-semibold text-ink-4 caps-label mb-1">{t('linkPayment.suggestions')}</h3>
              {found.data.suggestions.length === 0
                ? <p className="text-xs text-ink-4">{t('linkPayment.noSuggestions')}</p>
                : <ul>{found.data.suggestions.map(s => row(s, s))}</ul>}
            </section>
            <section aria-label={t('linkPayment.results')}>
              <h3 className="text-2xs font-semibold text-ink-4 caps-label mb-1">{t('linkPayment.resultsCount', { count: total })}</h3>
              {found.data.results.length === 0
                ? <p className="text-xs text-ink-4">{t('linkPayment.noResults')}</p>
                : <ul>{found.data.results.map(f => row(f))}</ul>}
              {pages > 1 && (
                <div className="mt-1 flex items-center justify-end gap-2 text-xs text-ink-3">
                  <button type="button" disabled={page <= 1} onClick={() => setPage(p => p - 1)} className={secondary}>{t('linkPayment.previous')}</button>
                  <span>{t('linkPayment.page', { page, pages })}</span>
                  <button type="button" disabled={page >= pages} onClick={() => setPage(p => p + 1)} className={secondary}>{t('linkPayment.nextPage')}</button>
                </div>
              )}
            </section>
          </>
        )}

        {chosen && (
          <div className="mt-3 rounded-lg bg-sunken p-3 space-y-2">
            <p className="text-xs text-ink-2">
              {t('linkPayment.chosen', { date: formatDate(chosen.transaction.booking_date), name: chosen.transaction.counterparty_name || '—' })}
            </p>
            <BookedOnNote bookedOn={chosen.booked_on} />
            <div className="flex flex-wrap items-end gap-2">
              <div className="w-32">
                <label htmlFor="lp-amount" className={label}>{t('linkPayment.amount')}</label>
                <input id="lp-amount" inputMode="decimal" value={amount} onChange={e => setAmount(e.target.value)}
                  aria-invalid={minor === null || minor === 0 || undefined} className={`${input} text-right`} />
              </div>
              {waiting && (
                <label className="flex items-center gap-1.5 text-xs text-ink-2">
                  <input type="checkbox" checked={useWaiting} onChange={e => setUseWaiting(e.target.checked)} className="accent-accent-solid" />
                  {t('linkPayment.useWaiting', { date: formatDate(waiting.paid_on) })}
                </label>
              )}
              <div className="ml-auto flex gap-2">
                <button type="button" onClick={() => setChosen(null)} className={secondary}>{t('linkPayment.cancel')}</button>
                <button type="button" disabled={busy || minor === null || minor === 0} onClick={() => { void link() }} className={primary}>
                  {t('linkPayment.link')}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
