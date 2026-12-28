import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { actionRules } from '../../auth/actionRules'
import { useCanWrite } from '../../auth/useCanWrite'
import Pagination from '../../components/common/Pagination'
import { EntityLink } from '../../entities/EntityLink'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useQueryEnum, useQueryPage, useQueryString } from '../../routing/useQueryState'
import type { LedgerAccount } from '../../bookkeeping/types'
import { linkTransaction } from '../api'
import { LinkPaymentDialog } from '../LinkPaymentDialog'
import { MATCH_KIND, type LinkInput } from '../types'
import { input, secondary } from '../ui'
import { BookElsewhereDialog } from './BookElsewhereDialog'
import { listWaitingPayments } from './api'
import type { WaitingPayment, WaitingPaymentPage } from './types'

const PER_PAGE = 20
const DIRECTIONS = ['all', 'in', 'out'] as const

// WaitingPaymentList: the payments typed in on an invoice or incoming
// document that wait for their bank transaction. Each shows the one that
// clearly pays it, to match in one click; else a transaction is found by
// hand, or the payment is booked on another account.
export function WaitingPaymentList({ token, accounts, onChanged }: {
  token: string
  accounts: LedgerAccount[]
  onChanged: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const canMatch = useCanWrite(actionRules('bank.toClassify.match'))
  const canBook = useCanWrite(actionRules('bank.toClassify.bookElsewhere'))
  const [page, setPage] = useQueryPage('page')
  const [direction, setDirection] = useQueryEnum('direction', DIRECTIONS, 'all', { resets: ['page'] })
  const [q, setQ] = useQueryString('q', { resets: ['page'] })
  const [text, setText] = useState(q ?? '')
  const [list, setList] = useState<WaitingPaymentPage | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const [linking, setLinking] = useState<WaitingPayment | null>(null)
  const [booking, setBooking] = useState<WaitingPayment | null>(null)
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    setError('')
    listWaitingPayments(token, {
      page, per_page: PER_PAGE, q: q ?? undefined,
      direction: direction === 'all' ? undefined : direction,
    }).then(p => { if (live) setList(p) }, err => { if (live) setError(apiErrorText(err) ?? t('toClassify.failed')) })
    return () => { live = false }
  }, [token, page, q, direction, reload, t])

  const changed = useCallback(() => { setReload(n => n + 1); onChanged() }, [onChanged])

  const match = async (p: WaitingPayment) => {
    if (!p.match) return
    setBusy(p.id)
    setError('')
    const link: LinkInput = p.kind === MATCH_KIND.invoice
      ? { invoice_id: p.document_id, payment_id: p.id }
      : { incoming_document_id: p.document_id, payment_id: p.id }
    try {
      await linkTransaction(token, p.match.id, link)
      changed()
    } catch (err) {
      setError(apiErrorText(err) ?? t('toClassify.failed'))
    } finally {
      setBusy('')
    }
  }

  const rows = list?.data ?? []
  return (
    <div className="space-y-3">
      {linking && (
        <LinkPaymentDialog token={token} kind={linking.kind} documentId={linking.document_id}
          onClose={() => setLinking(null)} onLinked={() => { setLinking(null); changed() }} />
      )}
      {booking && (
        <BookElsewhereDialog token={token} payment={booking} accounts={accounts}
          onClose={() => setBooking(null)} onBooked={() => { setBooking(null); changed() }} />
      )}
      <form className="flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); setQ(text.trim()) }}>
        <div className="w-64">
          <label htmlFor="waiting-q" className="sr-only">{t('toClassify.search')}</label>
          <input id="waiting-q" type="search" value={text} onChange={e => setText(e.target.value)}
            placeholder={t('toClassify.search')} className={input} />
        </div>
        <div>
          <label htmlFor="waiting-direction" className="sr-only">{t('toClassify.direction.label')}</label>
          <select id="waiting-direction" value={direction}
            onChange={e => setDirection(e.target.value as typeof DIRECTIONS[number])} className={input}>
            {DIRECTIONS.map(d => <option key={d} value={d}>{t(`toClassify.direction.${d}`)}</option>)}
          </select>
        </div>
      </form>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {list && rows.length === 0 && <p className="text-xs text-ink-3">{t('toClassify.payments.empty')}</p>}
      {rows.length > 0 && (
        <table className="w-full text-xs">
          <thead>
            <tr className="text-left text-2xs text-ink-4 border-b border-line">
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.payments.paidOn')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.payments.document')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.payments.party')}</th>
              <th className="py-1.5 pr-3 font-medium text-right">{t('toClassify.payments.amount')}</th>
              <th className="py-1.5 pr-3 font-medium">{t('toClassify.payments.match')}</th>
              <th className="py-1.5 font-medium"><span className="sr-only">{t('toClassify.payments.actions')}</span></th>
            </tr>
          </thead>
          <tbody>
            {rows.map(p => (
              <tr key={`${p.kind}:${p.id}`} className="border-b border-line align-top">
                <td className="py-2 pr-3 whitespace-nowrap">{formatDate(p.paid_on)}</td>
                <td className="py-2 pr-3">
                  <EntityLink type={p.kind === MATCH_KIND.invoice ? 'invoice' : 'incoming'} id={p.document_id} className="text-accent hover:underline">
                    {p.document_label || t(`toClassify.kind.${p.kind}`)}
                  </EntityLink>
                  {p.note && <span className="block text-2xs text-ink-4">{p.note}</span>}
                </td>
                <td className="py-2 pr-3">
                  <EntityLink type={p.kind === MATCH_KIND.invoice ? 'customer' : 'supplier'} id={p.party_id} className="hover:underline">
                    {p.party_name || '—'}
                  </EntityLink>
                </td>
                <td className="py-2 pr-3 text-right tabular-nums"><Money minor={p.money_in_minor} currency={p.currency} /></td>
                <td className="py-2 pr-3">
                  {p.match ? (
                    <div>
                      <span className="block">{formatDate(p.match.booking_date)} · {p.match.counterparty_name || p.match.description}</span>
                      <span className="block text-2xs text-ink-4">{p.match.account_name} · <Money minor={p.match.open_minor} currency={p.currency} /></span>
                      <span className="flex flex-wrap gap-1 mt-0.5">
                        {p.match.reasons.map(r => <span key={r} className="rounded bg-accent/10 text-accent px-1.5 text-2xs">{t(`match.reason.${r}`)}</span>)}
                      </span>
                    </div>
                  ) : <span className="text-ink-4">{t('toClassify.payments.noMatch')}</span>}
                </td>
                <td className="py-2">
                  <div className="flex flex-wrap justify-end gap-1.5">
                    {canMatch && p.match && (
                      <button type="button" disabled={busy === p.id} onClick={() => match(p)} className={secondary}
                        aria-label={t('toClassify.payments.matchOne', { document: p.document_label })}>{t('toClassify.payments.matchAction')}</button>
                    )}
                    {canMatch && (
                      <button type="button" onClick={() => setLinking(p)} className={secondary}>{t('toClassify.payments.find')}</button>
                    )}
                    {canBook && (
                      <button type="button" onClick={() => setBooking(p)} className={secondary}>{t('toClassify.payments.elsewhere')}</button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {list && list.meta.total > PER_PAGE && (
        <Pagination page={page} pageSize={PER_PAGE} totalItems={list.meta.total} onPageChange={setPage} />
      )}
    </div>
  )
}
