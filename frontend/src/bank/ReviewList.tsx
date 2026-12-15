import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { Check, CheckCheck, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import Pagination from '../components/common/Pagination'
import { useConfirm } from '../components/common/useConfirm'
import { confirmProposal, confirmProposals, listProposals, rejectProposal } from './api'
import { EntityLink } from '../entities/EntityLink'
import { MATCH_KIND, type MatchProposal } from './types'
import { primary, secondary } from './ui'

const PER_PAGE = 50
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// The proposed matches of an account waiting for the shop: each
// transaction with the one document it clearly pays and why. Confirm
// makes the match as by hand; Reject turns it down for good.
export function ReviewList({ token, accountId, reload, onChanged, onOpen }: {
  token: string
  accountId: string
  reload: number
  onChanged: () => void
  onOpen: (transactionId: string) => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [items, setItems] = useState<MatchProposal[] | null>(null)
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    let live = true
    listProposals(token, { account_id: accountId, page, per_page: PER_PAGE })
      .then(p => { if (live) { setItems(p.data); setTotal(p.meta.total) } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('account.loadFailed')) })
    return () => { live = false }
  }, [token, accountId, page, reload, t])

  async function act(fn: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      await fn()
    } catch (e) {
      setError(apiErrorText(e) ?? t('match.failed'))
    } finally {
      setBusy(false)
      onChanged()
    }
  }

  async function confirmAll() {
    const list = items ?? []
    if (list.length === 0) return
    if (!(await confirm({ title: t('match.review.confirmAllTitle', { count: list.length }), confirmLabel: t('match.review.confirm') }))) return
    await act(async () => {
      const res = await confirmProposals(token, list.map(p => p.id))
      setNotice([
        t('match.review.confirmed', { count: res.confirmed }),
        res.skipped > 0 ? t('match.review.skipped', { count: res.skipped }) : '',
      ].filter(Boolean).join(' '))
    })
  }

  return (
    <div>
      {confirmDialog}
      {items && items.length > 0 && (
        <div className="flex flex-wrap items-center gap-3 px-5 py-2.5 border-b border-line">
          <p className="flex-1 min-w-64 text-2xs text-ink-4">{t('match.review.intro')}</p>
          <button type="button" disabled={busy} onClick={() => { void confirmAll() }} className={primary}>
            <CheckCheck size={13} /> {t('match.review.confirmAll', { count: items.length })}
          </button>
        </div>
      )}
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {notice && <p role="status" className="px-5 py-2 text-xs text-success">{notice}</p>}
      <table className="w-full text-xs">
        <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
          <tr>
            <th className={`${TH} text-left`}>{t('account.col.date')}</th>
            <th className={`${TH} text-left`}>{t('account.col.counterparty')}</th>
            <th className={`${TH} text-left hidden md:table-cell`}>{t('account.col.description')}</th>
            <th className={`${TH} text-right`}>{t('account.col.amount')}</th>
            <th className={`${TH} text-left`}>{t('match.review.proposed')}</th>
            <th className="w-48" />
          </tr>
        </thead>
        <tbody>
          {items && items.length === 0 && (
            <tr><td colSpan={6} className="px-5 py-8 text-center text-ink-3">{t('match.review.empty')}</td></tr>
          )}
          {(items ?? []).map(p => {
            const tx = p.transaction
            return (
              <tr key={p.id} className="border-b border-line/60 align-top">
                <td className="px-3 py-2 whitespace-nowrap text-ink-2 cursor-pointer" onClick={() => onOpen(tx.id)}>{formatDate(tx.booking_date)}</td>
                <td className="px-3 py-2 min-w-0 cursor-pointer" onClick={() => onOpen(tx.id)}>
                  <span className="block text-ink truncate max-w-64">{tx.counterparty_name || '—'}</span>
                  {tx.counterparty_iban && <span className="block text-2xs text-ink-4 font-mono">{tx.counterparty_iban}</span>}
                </td>
                <td className="px-3 py-2 hidden md:table-cell text-ink-3"><span className="line-clamp-2 max-w-md">{tx.description}</span></td>
                <td className={clsx('px-3 py-2 text-right tabular-nums whitespace-nowrap', tx.amount_minor < 0 ? 'text-ink' : 'text-success')}>
                  <Money minor={tx.amount_minor} currency={tx.currency} />
                </td>
                <td className="px-3 py-2">
                  <p className="text-ink">
                    {t(`match.kind.${p.kind}`)}{' '}
                    {p.kind === MATCH_KIND.invoice && p.label
                      ? <EntityLink type="invoice" id={p.document_id} className="hover:underline">{p.label}</EntityLink>
                      : p.label || '—'}{' '}
                    {p.party_name && <span className="text-ink-4">· {p.party_name}</span>}
                  </p>
                  <p className="flex flex-wrap gap-1 mt-0.5">
                    {p.reasons.map(r => <span key={r} className="rounded bg-accent/10 text-accent px-1.5 text-2xs">{t(`match.reason.${r}`)}</span>)}
                  </p>
                </td>
                <td className="px-2 py-2 text-right whitespace-nowrap">
                  <button type="button" disabled={busy} onClick={() => { void act(() => confirmProposal(token, p.id)) }}
                    aria-label={`${t('match.review.confirm')} ${p.label}`} className={primary}>
                    <Check size={13} /> {t('match.review.confirm')}
                  </button>
                  <button type="button" disabled={busy} onClick={() => { void act(() => rejectProposal(token, p.id)) }}
                    aria-label={`${t('match.review.reject')} ${p.label}`} className={`${secondary} ml-1.5`}>
                    <X size={13} /> {t('match.review.reject')}
                  </button>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {total > PER_PAGE && <div className="px-5 py-3"><Pagination page={page} pageSize={PER_PAGE} totalItems={total} onPageChange={setPage} /></div>}
    </div>
  )
}
