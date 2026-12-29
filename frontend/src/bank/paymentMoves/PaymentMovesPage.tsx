import { useEffect, useState } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { bulkReason } from '../../documents/BulkSummaryDialog'
import { EntityLink } from '../../entities/EntityLink'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useQueryString } from '../../routing/useQueryState'
import { listAccounts } from '../api'
import type { BankAccount } from '../types'
import { movePayments, previewPaymentMoves, type PaymentMoveAccount, type PaymentMoveOutcome, type PaymentMovesPreview } from './api'

export const PAYMENT_MOVE_SOURCES = ['woocommerce', 'pos', 'bol', 'internal', 'manual', 'whatsapp'] as const

const input = 'px-2 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink'
const TH = 'px-3 py-2 font-medium text-ink-4 caps-label text-left'

/** An account as a picker shows it: its name, what it is and its currency. */
export function accountLabel(a: BankAccount, kindLabel: string): string {
  return `${a.name} · ${kindLabel} · ${a.currency}`
}

// Moving booked payments to another money account (/bank/payment-moves,
// #325, owners and admins): when an import or an old payment method setting
// booked them on the wrong account. The filter is in the URL. Check shows
// the payments and both balances before and after, writing nothing; Move
// reverses each payment's entry and posts it again on the new account.
export function PaymentMovesPage({ token, onBack }: { token: string; onBack: () => void }) {
  const { t } = useTranslation(['bank', 'paymentmethods'])
  const { formatDate } = useDateFormat()
  const [fromAccount, setFromAccount] = useQueryString('from_account')
  const [toAccount, setToAccount] = useQueryString('to_account')
  const [start, setStart] = useQueryString('start')
  const [end, setEnd] = useQueryString('end')
  const [source, setSource] = useQueryString('source')
  const [method, setMethod] = useQueryString('method')
  const [noOrder, setNoOrder] = useQueryString('no_order')
  const [prefix, setPrefix] = useQueryString('prefix')
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [preview, setPreview] = useState<PaymentMovesPreview | null>(null)
  const [outcomes, setOutcomes] = useState<PaymentMoveOutcome[] | null>(null)
  const [numbers, setNumbers] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState<'check' | 'move' | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listAccounts(token)
      .then(list => { if (live) setAccounts(list.filter(a => a.ledger_account_id)) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('moves.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  const changed = <T,>(set: (v: T) => void) => (v: T) => { set(v); setPreview(null) }
  const ready = !!fromAccount && !!toAccount && fromAccount !== toAccount && !!start && !!end

  const check = async () => {
    setBusy('check')
    setError('')
    setOutcomes(null)
    try {
      setPreview(await previewPaymentMoves(token, {
        from_account_id: fromAccount ?? '', to_account_id: toAccount ?? '', from: start ?? '', to: end ?? '',
        ...(source ? { sources: [source] } : {}),
        ...(method?.trim() ? { payment_methods: [method.trim()] } : {}),
        ...(noOrder === '1' ? { without_order: true } : {}),
        ...(prefix?.trim() ? { number_prefix: prefix.trim() } : {}),
      }))
    } catch (e) {
      setError(apiErrorText(e) ?? t('moves.checkFailed'))
    } finally {
      setBusy(null)
    }
  }

  const movable = preview?.payments.filter(p => p.movable) ?? []
  const locked = movable.filter(p => p.locked).length

  const move = async () => {
    if (!preview) return
    setBusy('move')
    setError('')
    try {
      setOutcomes(await movePayments(token, preview.from_account.id, preview.to_account.id, movable.map(p => p.payment_id)))
      setNumbers(Object.fromEntries(movable.map(p => [p.payment_id, p.invoice_number])))
      setPreview(null)
    } catch (e) {
      setError(apiErrorText(e) ?? t('moves.moveFailed'))
    } finally {
      setBusy(null)
    }
  }

  const kind = (a: BankAccount) => a.kind === 'payment_provider' && a.provider ? t(`provider.${a.provider}`) : t(`kind.${a.kind}`)
  const done = outcomes?.filter(o => o.ok) ?? []
  const failed = outcomes?.filter(o => !o.ok) ?? []

  return (
    <div className="flex flex-col h-full overflow-auto">
      <div className="px-5 py-4 border-b border-line space-y-1">
        <button type="button" onClick={onBack} className="inline-flex items-center gap-1 text-xs text-ink-3 hover:text-ink"><ArrowLeft size={12} aria-hidden /> {t('moves.back')}</button>
        <h1 className="text-base font-semibold text-ink">{t('moves.title')}</h1>
        <p className="text-xs text-ink-3 max-w-2xl">{t('moves.help')}</p>
      </div>
      <form className="px-5 py-3 flex flex-wrap items-end gap-3 border-b border-line" onSubmit={e => { e.preventDefault(); void check() }}>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.fromAccount')}
          <select className={input} value={fromAccount ?? ''} onChange={e => changed(setFromAccount)(e.target.value)}>
            <option value="">{t('moves.pickAccount')}</option>
            {accounts.map(a => <option key={a.id} value={a.id}>{accountLabel(a, kind(a))}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.toAccount')}
          <select className={input} value={toAccount ?? ''} onChange={e => changed(setToAccount)(e.target.value)}>
            <option value="">{t('moves.pickAccount')}</option>
            {accounts.filter(a => a.id !== fromAccount).map(a => <option key={a.id} value={a.id}>{accountLabel(a, kind(a))}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.start')}
          <input type="date" className={input} value={start ?? ''} onChange={e => changed(setStart)(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.end')}
          <input type="date" className={input} value={end ?? ''} onChange={e => changed(setEnd)(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.source')}
          <select className={input} value={source ?? ''} onChange={e => changed(setSource)(e.target.value)}>
            <option value="">{t('moves.allSources')}</option>
            {PAYMENT_MOVE_SOURCES.map(s => <option key={s} value={s}>{t(`paymentmethods:channel.${s}`)}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.method')}
          <input className={input} value={method ?? ''} maxLength={100} placeholder={t('moves.allMethods')} onChange={e => changed(setMethod)(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('moves.prefix')}
          <input className={input} value={prefix ?? ''} maxLength={50} onChange={e => changed(setPrefix)(e.target.value)} />
        </label>
        <label className="flex items-center gap-1.5 text-xs text-ink-2 pb-1.5">
          <input type="checkbox" checked={noOrder === '1'} onChange={e => changed(setNoOrder)(e.target.checked ? '1' : null)} />
          {t('moves.withoutOrder')}
        </label>
        <button type="submit" disabled={busy !== null || !ready}
          className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50">
          {busy === 'check' ? t('moves.checking') : t('moves.check')}
        </button>
      </form>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {preview && (
        <div className="px-5 py-3 space-y-3">
          <p className="text-xs text-ink-2">{t('moves.found', { count: preview.payments.length, movable: preview.count })}</p>
          <div className="flex flex-wrap gap-3">
            <BalanceCard label={t('moves.fromAccount')} account={preview.from_account} />
            <BalanceCard label={t('moves.toAccount')} account={preview.to_account} />
          </div>
          {preview.more && <p className="text-xs text-warning">{t('moves.more')}</p>}
          {locked > 0 && <p className="text-xs text-warning max-w-2xl">{t('moves.locked', { count: locked })}</p>}
          {preview.payments.length > 0 && (
            <table className="w-full text-xs">
              <thead className="border-b border-line">
                <tr>
                  <th className={TH}>{t('moves.invoice')}</th>
                  <th className={TH}>{t('moves.paidOn')}</th>
                  <th className={TH}>{t('moves.booksOn')}</th>
                  <th className={`${TH} text-right`}>{t('moves.amount')}</th>
                  <th className={TH}>{t('moves.state')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line/60">
                {preview.payments.map(p => (
                  <tr key={p.payment_id}>
                    <td className="px-3 py-2"><EntityLink type="invoice" id={p.invoice_id}>{p.invoice_number || p.invoice_id}</EntityLink></td>
                    <td className="px-3 py-2 text-ink-3">{formatDate(p.paid_on)}</td>
                    <td className="px-3 py-2 text-ink-3">{formatDate(p.books_on)}{p.locked && <span className="ml-1 text-warning">{t('moves.lockedTag')}</span>}</td>
                    <td className="px-3 py-2 text-right"><Money minor={p.amount_minor} currency={p.currency} /></td>
                    <td className="px-3 py-2">{p.movable ? <span className="text-success">{t('moves.movable')}</span> : <span className="text-ink-3">{bulkReason(p.error_code)}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <button type="button" onClick={() => void move()} disabled={busy !== null || movable.length === 0}
            className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'move' ? t('moves.moving') : t('moves.move', { count: movable.length, account: preview.to_account.name })}
          </button>
        </div>
      )}
      {outcomes && (
        <div className="px-5 py-3 space-y-2" role="status">
          <p className="text-xs font-medium text-ink">{t('moves.done', { count: done.length })}</p>
          {failed.length > 0 && (
            <>
              <p className="text-xs text-ink-3">{t('moves.notDone', { count: failed.length })}</p>
              <ul className="divide-y divide-line/60 rounded-lg border border-line max-w-2xl">
                {failed.map(o => (
                  <li key={o.payment_id} className="px-3 py-2 text-xs">
                    <span className="font-medium text-ink-2">{numbers[o.payment_id] || o.payment_id}</span>
                    {' — '}<span className="text-ink-3">{bulkReason(o.error_code)}</span>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
    </div>
  )
}

function BalanceCard({ label, account }: { label: string; account: PaymentMoveAccount }) {
  const { t } = useTranslation('bank')
  return (
    <div className="rounded-lg border border-line bg-raised px-3 py-2 text-xs min-w-56">
      <p className="text-ink-4 caps-label">{label}</p>
      <p className="font-medium text-ink">{account.name}</p>
      <p className="text-ink-3">{t('moves.balanceNow')} <Money minor={account.balance_minor} currency={account.currency} /></p>
      <p className="text-ink-2">{t('moves.balanceAfter')} <Money minor={account.after_minor} currency={account.currency} /></p>
    </div>
  )
}
