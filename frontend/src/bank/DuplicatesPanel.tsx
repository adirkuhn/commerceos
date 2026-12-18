import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Copy, Merge } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listDuplicates, mergeTransactions } from './api'
import { transactionOnAccountPath } from './bankPaths'
import { StateBadge } from './MatchPanel'
import type { BankDuplicatePair, BankTransaction } from './types'
import { secondary } from './ui'

// DuplicatesPanel shows, on an account's page, the rows that look like
// one transaction stored twice (from two sources: a bookkeeping import, a
// statement file, a live connection). Merging keeps one row, with the
// other's matches, import links and bank key, and deletes the other; its
// journal entry is reversed. Nothing shows while there are none.
export function DuplicatesPanel({ token, accountId, reload, onChanged }: {
  token: string
  accountId: string
  reload: number
  onChanged: () => void
}) {
  const { t } = useTranslation('bank')
  const { confirm, confirmDialog } = useConfirm()
  const [pairs, setPairs] = useState<BankDuplicatePair[]>([])
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listDuplicates(token, accountId)
      .then(p => { if (live) setPairs(p) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('duplicates.failed')) })
    return () => { live = false }
  }, [token, accountId, reload, t])

  if (pairs.length === 0 && !error) return null

  async function merge(p: BankDuplicatePair) {
    if (!(await confirm({ title: t('duplicates.confirmTitle'), message: t('duplicates.confirmText'),
      confirmLabel: t('duplicates.merge'), destructive: true }))) return
    setBusy(p.drop.id)
    setError('')
    try {
      await mergeTransactions(token, p.keep.id, p.drop.id)
      onChanged()
    } catch (e) {
      setError(apiErrorText(e) ?? t('duplicates.failed'))
    } finally {
      setBusy('')
    }
  }

  return (
    <section className="border-b border-line bg-warning/5 px-5 py-2 text-xs" aria-label={t('duplicates.title')}>
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-2">
        <Copy size={13} className="text-warning" />
        <span className="font-medium text-ink">{t('duplicates.title')} ({pairs.length})</span>
        <span className="text-ink-4">{t('duplicates.intro')}</span>
        {pairs.length > 0 && (
          <button type="button" onClick={() => setOpen(o => !o)} aria-expanded={open} className="ml-auto text-accent hover:underline">
            {open ? t('duplicates.hide') : t('duplicates.show')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="mt-1 text-danger">{error}</p>}
      {open && (
        <ul className="mt-2 space-y-2">
          {pairs.map(p => (
            <li key={p.drop.id} className="rounded-md border border-line bg-raised p-2" data-testid="duplicate-pair">
              <PairRow tx={p.keep} role={t('duplicates.keep')} />
              <PairRow tx={p.drop} role={t('duplicates.drop')} />
              <div className="mt-1.5 flex items-center justify-end gap-2">
                <span className={p.reason === 'amount_and_date' ? 'mr-auto text-warning' : 'mr-auto text-ink-4'} data-testid="duplicate-reason">
                  {t(`duplicates.reason.${p.reason}`)}
                </span>
                <button type="button" disabled={busy !== ''} onClick={() => { void merge(p) }} className={secondary}>
                  <Merge size={12} /> {t('duplicates.merge')}
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function PairRow({ tx, role }: { tx: BankTransaction; role: string }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  return (
    <div className="grid grid-cols-[4.5rem_6rem_1fr_auto_auto] items-center gap-2 py-0.5">
      <span className="text-2xs font-medium text-ink-4 caps-label">{role}</span>
      <Link to={transactionOnAccountPath(tx.account_id, tx.id)} className="text-ink-2 hover:underline">{formatDate(tx.booking_date)}</Link>
      <span className="min-w-0 truncate text-ink-3">
        {[tx.counterparty_name, tx.description].filter(Boolean).join(' · ') || '—'}
        <span className="ml-1 text-2xs text-ink-4">({t(`source.${tx.source}`)})</span>
      </span>
      <StateBadge state={tx.state} />
      <Money minor={tx.amount_minor} currency={tx.currency} className="tabular-nums text-ink" />
    </div>
  )
}
