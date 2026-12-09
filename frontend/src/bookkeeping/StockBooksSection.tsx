import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { input, label, primary, secondary } from '../bank/ui'
import { useDateFormat } from '../format/DateFormatProvider'
import { useMoneyFormat } from '../format/amountVisibility'
import { AccountSelect } from '../journal/AccountSelect'
import { today } from '../journal/lines'
import { getTenantSettings } from '../settings/api'
import {
  STOCK_ROLES, getStockBooks, getStockOpening, postStockOpening, updateStockBooks,
  type StockBooks, type StockOpening, type StockRole,
} from './stockBooksApi'
import type { LedgerAccount } from './types'

// StockBooksSection (Settings > Chart of accounts, once set up): keep the
// stock value in the books from a start date, with the accounts it posts
// to; then post the stock on hand at the start once.
export function StockBooksSection({ token, accounts, canEdit, onAccountsChanged }: {
  token: string
  accounts: LedgerAccount[]
  canEdit: boolean
  /** The chart may have gained accounts: reload it. */
  onAccountsChanged: () => void
}) {
  const { t } = useTranslation('settings')
  const { formatDate } = useDateFormat()
  const [books, setBooks] = useState<StockBooks | null>(null)
  const [from, setFrom] = useState(today())
  const [picks, setPicks] = useState<Partial<Record<StockRole, string>>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [currency, setCurrency] = useState('USD')

  useEffect(() => {
    let live = true
    getTenantSettings(token)
      .then(s => { if (live && s.default_currency) setCurrency(s.default_currency) })
      .catch(() => { /* amounts still read in the fallback currency */ })
    getStockBooks(token)
      .then(b => {
        if (!live) return
        setBooks(b)
        const held: Partial<Record<StockRole, string>> = {}
        for (const a of b.accounts) if (a.account_id) held[a.role] = a.account_id
        setPicks(held)
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('stockBooks.failed')) })
    return () => { live = false }
  }, [token, t])

  async function save(enabled: boolean) {
    if (!enabled && !window.confirm(t('stockBooks.stopConfirm'))) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const accountsPicked = Object.fromEntries(Object.entries(picks).filter(([, id]) => id))
      const b = await updateStockBooks(token, enabled ? { enabled, from, accounts: accountsPicked } : { enabled })
      setBooks(b)
      setNotice(t('stockBooks.saved'))
      onAccountsChanged()
    } catch (e) {
      setError(apiErrorText(e) ?? t('stockBooks.failed'))
    } finally {
      setBusy(false)
    }
  }

  if (!books) return error ? <p role="alert" className="text-sm text-danger">{error}</p> : null
  return (
    <section aria-labelledby="stock-books-title" className="space-y-3 border-t border-line pt-6" data-testid="stock-books">
      <div>
        <h3 id="stock-books-title" className="text-base font-semibold text-ink">{t('stockBooks.title')}</h3>
        <p className="mt-1 text-sm text-ink-3">{t('stockBooks.intro')}</p>
      </div>
      <p className="text-sm text-ink-2">
        {books.enabled && books.from ? t('stockBooks.onSince', { date: formatDate(books.from) }) : t('stockBooks.off')}
      </p>
      {books.enabled ? (
        <>
          <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
            {books.accounts.map(a => (
              <div key={a.role} className="contents">
                <dt className="text-ink-4">{t(`stockBooks.role.${a.role}`)}</dt>
                <dd className="text-ink">{a.code} {a.name}</dd>
              </div>
            ))}
          </dl>
          {canEdit && <OpeningStock token={token} accounts={accounts} currency={currency} />}
          {canEdit && (
            <button type="button" className={secondary} disabled={busy} onClick={() => save(false)}>
              {busy ? t('stockBooks.stopping') : t('stockBooks.stop')}
            </button>
          )}
        </>
      ) : canEdit ? (
        <form className="space-y-3" onSubmit={e => { e.preventDefault(); void save(true) }}>
          <label className={label} htmlFor="stock-books-from">{t('stockBooks.from')}</label>
          <input id="stock-books-from" type="date" required value={from} onChange={e => setFrom(e.target.value)} className={`${input} w-40`} />
          <p className="text-2xs text-ink-4">{t('stockBooks.fromHelp')}</p>
          <p className="text-xs text-ink-3">{t('stockBooks.accountsIntro')}</p>
          <div className="grid gap-2 sm:grid-cols-2">
            {STOCK_ROLES.map(role => (
              <div key={role}>
                <span className={label}>{t(`stockBooks.role.${role}`)}</span>
                <AccountSelect id={`stock-role-${role}`} label={t(`stockBooks.role.${role}`)} accounts={accounts}
                  value={picks[role] ?? ''} onChange={id => setPicks(p => ({ ...p, [role]: id }))} placeholder={t('stockBooks.newAccount')} />
              </div>
            ))}
          </div>
          <button type="submit" className={primary} disabled={busy || !from}>
            {busy ? t('stockBooks.starting') : t('stockBooks.start')}
          </button>
        </form>
      ) : (
        <p className="text-sm text-ink-3">{t('stockBooks.readOnly')}</p>
      )}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {notice && <p role="status" className="text-sm text-success">{notice}</p>}
    </section>
  )
}

// OpeningStock shows the stock on hand the day before the start and posts
// it once against a picked account.
function OpeningStock({ token, accounts, currency }: { token: string; accounts: LedgerAccount[]; currency: string }) {
  const { t } = useTranslation('settings')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const [opening, setOpening] = useState<StockOpening | null>(null)
  const [counter, setCounter] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [done, setDone] = useState(false)

  useEffect(() => {
    let live = true
    getStockOpening(token)
      .then(o => { if (live) setOpening(o) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('stockBooks.failed')) })
    return () => { live = false }
  }, [token, t])

  async function post() {
    setBusy(true)
    setError('')
    try {
      await postStockOpening(token, counter)
      setDone(true)
    } catch (e) {
      setError(apiErrorText(e) ?? t('stockBooks.failed'))
    } finally {
      setBusy(false)
    }
  }

  if (!opening) return error ? <p role="alert" className="text-sm text-danger">{error}</p> : null
  return (
    <div className="rounded-lg border border-line p-3 space-y-2" data-testid="stock-opening">
      <h4 className="text-sm font-medium text-ink">{t('stockBooks.openingTitle')}</h4>
      {opening.total === 0 ? (
        <p className="text-xs text-ink-3">{t('stockBooks.openingNothing', { date: formatDate(opening.date) })}</p>
      ) : (
        <>
          <p className="text-xs text-ink-2">
            {t('stockBooks.openingValue', { date: formatDate(opening.date), value: money(opening.total, currency), count: opening.skus })}
            {opening.unvalued > 0 && <> {t('stockBooks.openingUnvalued', { count: opening.unvalued })}</>}
          </p>
          <p className="text-2xs text-ink-4">{t('stockBooks.openingHelp')}</p>
          {done ? (
            <p role="status" className="text-xs text-success">{t('stockBooks.openingPosted')}</p>
          ) : (
            <div className="flex flex-wrap items-end gap-2">
              <div className="w-72">
                <span className={label}>{t('stockBooks.counter')}</span>
                <AccountSelect id="stock-opening-counter" label={t('stockBooks.counter')} accounts={accounts} value={counter} onChange={setCounter} />
              </div>
              <button type="button" className={primary} disabled={busy || !counter} onClick={() => void post()}>
                {busy ? t('stockBooks.postingOpening') : t('stockBooks.postOpening')}
              </button>
            </div>
          )}
        </>
      )}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
    </div>
  )
}
