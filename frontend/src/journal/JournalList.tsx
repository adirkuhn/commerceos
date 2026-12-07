import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { Plus, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { LedgerAccount } from '../bookkeeping/types'
import Pagination from '../components/common/Pagination'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { input, primary, secondary } from '../bank/ui'
import { AccountSelect, accountLabel } from './AccountSelect'
import { listEntries } from './api'
import { BooksHeader, type BooksTab } from './BooksHeader'
import { EntryDialog } from './EntryDialog'
import { PostingPanel } from './PostingPanel'
import { requestPostingCatchUp } from './posting'
import { ENTRY_KINDS, type EntryFilter, type EntryKind, type JournalEntry } from './types'

const PER_PAGE = 50
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

export function KindBadge({ kind }: { kind: EntryKind }) {
  const { t } = useTranslation('journal')
  return (
    <span className={clsx('inline-block rounded px-1.5 py-0.5 text-2xs font-medium whitespace-nowrap',
      kind === 'reversal' ? 'bg-warning/10 text-warning' : kind === 'opening' ? 'bg-accent/10 text-accent' : 'bg-hover text-ink-3')}>
      {t(`kind.${kind}`)}
    </span>
  )
}

// Journal (/bookkeeping): every entry, newest first, filtered by period,
// kind, account or text. Owners and admins post entries by hand here.
export function JournalList({ token, accounts, currency, canPost, onTab, onOpen }: {
  token: string
  accounts: LedgerAccount[]
  currency: string
  canPost: boolean
  onTab: (tab: BooksTab) => void
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [filter, setFilter] = useState<EntryFilter>({ kind: '', q: '', account_id: '', from: '', to: '' })
  const [page, setPage] = useState(1)
  const [entries, setEntries] = useState<JournalEntry[] | null>(null)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)
  const [catchUp, setCatchUp] = useState<'' | 'asking' | 'asked'>('')

  async function askCatchUp(full: boolean) {
    setCatchUp('asking')
    setError('')
    try {
      await requestPostingCatchUp(token, full)
      setCatchUp('asked')
    } catch (e) {
      setCatchUp('')
      setError(apiErrorText(e) ?? t('posting.catchUpFailed'))
    }
  }

  useEffect(() => {
    let live = true
    listEntries(token, { ...filter, page, per_page: PER_PAGE })
      .then(p => { if (live) { setEntries(p.data); setTotal(p.meta.total); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, filter, page, t])

  const change = (patch: Partial<EntryFilter>) => { setFilter(f => ({ ...f, ...patch })); setPage(1) }
  const filtered = Object.values(filter).some(v => v)

  return (
    <div className="flex flex-col h-full overflow-auto">
      {adding && (
        <EntryDialog token={token} accounts={accounts} currency={currency} onClose={() => setAdding(false)}
          onPosted={e => { setAdding(false); onOpen(e.id) }} />
      )}
      <BooksHeader tab="journal" onTab={onTab}>
        {canPost && (
          <button type="button" onClick={() => void askCatchUp(false)} disabled={catchUp !== ''} className={secondary}
            title={t('posting.catchUpHint')}>
            <RefreshCw size={13} /> {t('posting.catchUp')}
          </button>
        )}
        {canPost && (
          <button type="button" onClick={() => void askCatchUp(true)} disabled={catchUp !== ''} className={secondary}
            title={t('posting.catchUpAllHint')}>
            {t('posting.catchUpAll')}
          </button>
        )}
        {canPost && <button type="button" onClick={() => setAdding(true)} className={primary}><Plus size={13} /> {t('list.new')}</button>}
      </BooksHeader>
      {catchUp === 'asked' && <p role="status" className="px-5 py-2 text-xs text-ink-3 border-b border-line">{t('posting.catchUpAsked')}</p>}
      <PostingPanel token={token} canPost={canPost} />
      <div className="flex flex-wrap items-end gap-3 px-5 py-3 border-b border-line">
        <label className="text-2xs text-ink-4">{t('period.from')}
          <input type="date" value={filter.from} onChange={e => change({ from: e.target.value })} className={`${input} mt-0.5 w-36`} />
        </label>
        <label className="text-2xs text-ink-4">{t('period.to')}
          <input type="date" value={filter.to} onChange={e => change({ to: e.target.value })} className={`${input} mt-0.5 w-36`} />
        </label>
        <label className="text-2xs text-ink-4">{t('list.kind')}
          <select value={filter.kind} onChange={e => change({ kind: e.target.value as EntryKind | '' })} className={`${input} mt-0.5 w-40`}>
            <option value="">{t('list.allKinds')}</option>
            {ENTRY_KINDS.map(k => <option key={k} value={k}>{t(`kind.${k}`)}</option>)}
          </select>
        </label>
        <div className="text-2xs text-ink-4 w-56">
          <span aria-hidden>{t('list.account')}</span>
          <div className="mt-0.5">
            <AccountSelect id="journal-account" label={t('list.account')} accounts={accounts} value={filter.account_id ?? ''}
              placeholder={t('list.allAccounts')} onChange={account_id => change({ account_id })} />
          </div>
        </div>
        <label className="text-2xs text-ink-4 flex-1 min-w-40">{t('list.search')}
          <input type="search" maxLength={200} value={filter.q} onChange={e => change({ q: e.target.value })} className={`${input} mt-0.5`} />
        </label>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      <table className="w-full text-xs">
        <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
          <tr>
            <th className={`${TH} text-left w-28`}>{t('list.date')}</th>
            <th className={`${TH} text-left`}>{t('list.description')}</th>
            <th className={`${TH} text-left hidden md:table-cell`}>{t('list.accounts')}</th>
            <th className={`${TH} text-left`}>{t('list.kind')}</th>
            <th className={`${TH} text-right`}>{t('list.amount')}</th>
          </tr>
        </thead>
        <tbody>
          {entries && entries.length === 0 && (
            <tr><td colSpan={5} className="px-5 py-8 text-center text-ink-3">{filtered ? t('list.noMatch') : t('list.empty')}</td></tr>
          )}
          {(entries ?? []).map(e => {
            const names = [...new Set(e.lines.map(l => accountLabel(accounts, l.ledger_account_id)).filter(Boolean))]
            return (
              <tr key={e.id} onClick={() => onOpen(e.id)} className="border-b border-line/60 hover:bg-hover/50 cursor-pointer">
                <td className="px-3 py-2 whitespace-nowrap text-ink-2">{formatDate(e.entry_date)}</td>
                <td className="px-3 py-2 min-w-0">
                  <button type="button" onClick={ev => { ev.stopPropagation(); onOpen(e.id) }} className="text-left text-ink hover:underline">
                    {e.description || e.lines.find(l => l.description)?.description || t(`kind.${e.kind}`)}
                  </button>
                  {e.reversed_by_entry_id && <span className="ml-2 text-2xs text-ink-4">{t('list.reversed')}</span>}
                </td>
                <td className="px-3 py-2 hidden md:table-cell text-ink-3">
                  <span className="line-clamp-1 max-w-md">{names.slice(0, 3).join(', ')}{names.length > 3 && ` ${t('list.moreAccounts', { count: names.length - 3 })}`}</span>
                </td>
                <td className="px-3 py-2"><KindBadge kind={e.kind} /></td>
                <td className={clsx('px-3 py-2 text-right tabular-nums whitespace-nowrap', e.reversed_by_entry_id ? 'text-ink-4 line-through' : 'text-ink')}>
                  <Money minor={e.total_minor} currency={currency} static />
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
