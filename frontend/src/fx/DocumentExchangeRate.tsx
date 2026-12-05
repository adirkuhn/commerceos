import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { apiErrorText } from '../api/apiErrorText'
import { formatRate, parseRate } from './rate'

interface Props {
  // The shop's own currency; null while unknown (nothing is shown).
  shopCurrency: string | null
  // The document's currency.
  currency: string
  // The rate the document keeps: typed in on a draft, fixed once issued or
  // booked; null on a draft that takes the rate of its date.
  rate: string | null
  grossInShop: number | null
  // What fixes the rate: an invoice is issued, a purchase booked.
  action: 'issued' | 'booked'
  // A draft: the rate can be typed in or cleared.
  onSave?: (rate: string | null) => Promise<void>
}

// DocumentExchangeRate shows, for a document in another currency than the
// shop's, the rate it is booked at and its total in the shop's currency;
// on a draft the rate can be typed in. Nothing in the shop's own currency.
export function DocumentExchangeRate({ shopCurrency, currency, rate, grossInShop, action, onSave }: Props) {
  const { t } = useTranslation('settings')
  const [text, setText] = useState(rate ?? '')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { setText(rate ?? '') }, [rate])

  if (!shopCurrency || !currency || currency.toUpperCase() === shopCurrency.toUpperCase()) return null

  async function save(value: string | null) {
    if (!onSave) return
    if (value !== null && parseRate(value) === null) {
      setError(t('fx.document.invalid'))
      return
    }
    setBusy(true)
    setError('')
    try {
      await onSave(value === null ? null : formatRate(parseRate(value) as number))
    } catch (e) {
      setError(apiErrorText(e) ?? t('fx.document.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  const id = 'document-exchange-rate'
  return (
    <section aria-label={t('fx.document.title')} className="rounded-lg border border-line px-3 py-2 text-xs space-y-1">
      {rate
        ? <p className="text-ink">{t('fx.document.rate', { shop: shopCurrency, rate, currency })}</p>
        : <p className="text-ink-3">{t('fx.document.followsDate', { action: t(`fx.document.${action}`) })}</p>}
      {grossInShop !== null && (
        <p className="flex justify-between gap-3 text-ink-2">
          <span>{t('fx.document.inShop', { shop: shopCurrency })}</span>
          <span className="tabular-nums"><Money minor={grossInShop} currency={shopCurrency} /></span>
        </p>
      )}
      {onSave && (
        <div className="flex flex-wrap items-end gap-2 pt-1">
          <div>
            <label htmlFor={id} className="block text-2xs text-ink-3">{t('fx.document.typeIn')}</label>
            <input id={id} value={text} inputMode="decimal" onChange={e => setText(e.target.value)} aria-describedby={`${id}-help`}
              className="w-28 rounded border border-line bg-surface px-2 py-1 text-xs tabular-nums" />
          </div>
          <button type="button" disabled={busy || text.trim() === ''} onClick={() => { void save(text) }}
            className="px-2 py-1 rounded border border-line text-xs hover:bg-hover disabled:opacity-50">{t('fx.document.save')}</button>
          {rate && (
            <button type="button" disabled={busy} onClick={() => { void save(null) }}
              className="px-2 py-1 rounded text-xs text-accent hover:underline disabled:opacity-50">{t('fx.document.clear')}</button>
          )}
          <p id={`${id}-help`} className="w-full text-2xs text-ink-4">{t('fx.document.typeInHelp', { shop: shopCurrency, currency })}</p>
        </div>
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </section>
  )
}

// ExchangeRateMissing tells that a document could not be issued or booked
// for want of a rate, and where to add one.
export function ExchangeRateMissing({ currency }: { currency: string }) {
  const { t } = useTranslation('settings')
  return (
    <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">
      {t('fx.document.missing', { currency })}{' '}
      <Link to="/settings/exchange-rates" className="font-medium underline">{t('fx.document.missingLink')}</Link>
    </p>
  )
}

// isRateMissing reports a refusal for want of an exchange rate.
export function isRateMissing(e: unknown): boolean {
  return typeof e === 'object' && e !== null && (e as { code?: string }).code === 'EXCHANGE_RATE_NOT_FOUND'
}
