import { useEffect, useState } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { LedgerAccount } from '../bookkeeping/types'
import Pagination from '../components/common/Pagination'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { input } from '../bank/ui'
import { accountLabel } from './AccountSelect'
import { accountLines } from './api'
import type { AccountLines, Period } from './types'
import { EntityHoverCard } from '../entities/EntityHoverCard'

const PER_PAGE = 100
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// One ledger account (/bookkeeping/accounts/<id>): its lines in a period,
// oldest first, with the balance after each.
export function AccountPage({ token, id, accounts, currency, initial, onBack, onEntry }: {
  token: string
  id: string
  accounts: LedgerAccount[]
  currency: string
  initial: Period
  onBack: () => void
  onEntry: (entryId: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [period, setPeriod] = useState<Period>(initial)
  const [page, setPage] = useState(1)
  const [data, setData] = useState<AccountLines | null>(null)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    accountLines(token, id, { ...period, page, per_page: PER_PAGE })
      .then(p => { if (live) { setData(p.data); setTotal(p.meta.total); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, id, period, page, t])

  const name = accountLabel(accounts, id)
  const summary: [string, number][] = data
    ? [[t('account.opening'), data.opening_minor], [t('account.debit'), data.debit_minor], [t('account.credit'), data.credit_minor], [t('account.closing'), data.closing_minor]]
    : []

  return (
    <div className="flex flex-col h-full overflow-auto">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('account.back')}
        </button>
        <h1 className="text-sm font-semibold text-ink">{name}</h1>
        <div className="ml-auto flex items-end gap-3">
          <label className="text-2xs text-ink-4">{t('period.from')}
            <input type="date" value={period.from} onChange={e => { setPeriod(p => ({ ...p, from: e.target.value })); setPage(1) }} className={`${input} mt-0.5 w-36`} />
          </label>
          <label className="text-2xs text-ink-4">{t('period.to')}
            <input type="date" value={period.to} onChange={e => { setPeriod(p => ({ ...p, to: e.target.value })); setPage(1) }} className={`${input} mt-0.5 w-36`} />
          </label>
        </div>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <>
          <dl className="grid grid-cols-2 sm:grid-cols-4 gap-3 px-5 py-3 text-xs border-b border-line">
            {summary.map(([k, v]) => (
              <div key={k}><dt className="text-2xs text-ink-4 caps-label">{k}</dt><dd className="text-ink tabular-nums font-medium"><Money minor={v} currency={currency} /></dd></div>
            ))}
          </dl>
          <table className="w-full text-xs">
            <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
              <tr>
                <th className={`${TH} text-left w-28`}>{t('account.date')}</th>
                <th className={`${TH} text-left`}>{t('account.entry')}</th>
                <th className={`${TH} text-left hidden md:table-cell`}>{t('account.text')}</th>
                <th className={`${TH} text-right`}>{t('account.debit')}</th>
                <th className={`${TH} text-right`}>{t('account.credit')}</th>
                <th className={`${TH} text-right`}>{t('account.balance')}</th>
              </tr>
            </thead>
            <tbody>
              {data.lines.length === 0 && <tr><td colSpan={6} className="px-5 py-8 text-center text-ink-3">{t('account.empty')}</td></tr>}
              {data.lines.map((l, i) => (
                <tr key={`${l.entry_id}-${i}`} onClick={() => onEntry(l.entry_id)} className="border-b border-line/60 hover:bg-hover/50 cursor-pointer">
                  <td className="px-3 py-2 whitespace-nowrap text-ink-2">{formatDate(l.entry_date)}</td>
                  <td className="px-3 py-2 text-ink">
                    <EntityHoverCard type="journal-entry" id={l.entry_id}>{l.entry_description || t(`kind.${l.entry_kind}`)}</EntityHoverCard>
                  </td>
                  <td className="px-3 py-2 hidden md:table-cell text-ink-3">{l.description}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{l.debit_minor > 0 && <Money minor={l.debit_minor} currency={currency} static />}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{l.credit_minor > 0 && <Money minor={l.credit_minor} currency={currency} static />}</td>
                  <td className="px-3 py-2 text-right tabular-nums font-medium"><Money minor={l.balance_minor} currency={currency} static /></td>
                </tr>
              ))}
            </tbody>
          </table>
          {total > PER_PAGE && <div className="px-5 py-3"><Pagination page={page} pageSize={PER_PAGE} totalItems={total} onPageChange={setPage} /></div>}
        </>
      )}
    </div>
  )
}
