import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money, useMoneyFormat } from '../format/amountVisibility'
import { input } from '../bank/ui'
import { trialBalance } from './api'
import { BooksHeader, type BooksTab } from './BooksHeader'
import { today, yearOf } from './lines'
import type { Period, TrialBalance } from './types'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

function Amount({ minor, currency }: { minor: number; currency: string }) {
  return minor === 0 ? null : <Money minor={minor} currency={currency} />
}

// Trial balance (/bookkeeping/trial-balance): every account with
// something on it, its balance before the period, what moved in it and
// its balance at the end. Debits always equal credits.
export function TrialBalanceView({ token, currency, onTab, onAccount }: {
  token: string
  currency: string
  onTab: (tab: BooksTab) => void
  onAccount: (id: string, period: Period) => void
}) {
  const { t } = useTranslation('journal')
  const money = useMoneyFormat()
  const [period, setPeriod] = useState<Period>(() => yearOf(today()))
  const [data, setData] = useState<TrialBalance | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    trialBalance(token, period)
      .then(d => { if (live) { setData(d); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, period, t])

  const diff = data ? data.totals.debit_minor - data.totals.credit_minor : 0

  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader tab="trialBalance" onTab={onTab} />
      <div className="flex flex-wrap items-end gap-3 px-5 py-3 border-b border-line">
        <p className="text-xs text-ink-4 basis-full">{t('trial.intro')}</p>
        <label className="text-2xs text-ink-4">{t('period.from')}
          <input type="date" value={period.from} onChange={e => setPeriod(p => ({ ...p, from: e.target.value }))} className={`${input} mt-0.5 w-36`} />
        </label>
        <label className="text-2xs text-ink-4">{t('period.to')}
          <input type="date" value={period.to} onChange={e => setPeriod(p => ({ ...p, to: e.target.value }))} className={`${input} mt-0.5 w-36`} />
        </label>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left w-24`}>{t('trial.code')}</th>
              <th className={`${TH} text-left`}>{t('trial.name')}</th>
              <th className={`${TH} text-right`}>{t('trial.opening')}</th>
              <th className={`${TH} text-right`}>{t('trial.debit')}</th>
              <th className={`${TH} text-right`}>{t('trial.credit')}</th>
              <th className={`${TH} text-right`}>{t('trial.closing')}</th>
            </tr>
          </thead>
          <tbody>
            {data.rows.length === 0 && <tr><td colSpan={6} className="px-5 py-8 text-center text-ink-3">{t('trial.empty')}</td></tr>}
            {data.rows.map(r => (
              <tr key={r.ledger_account_id} onClick={() => onAccount(r.ledger_account_id, period)} className="border-b border-line/60 hover:bg-hover/50 cursor-pointer">
                <td className="px-3 py-2 font-mono text-ink-3">{r.code}</td>
                <td className="px-3 py-2">
                  <button type="button" onClick={e => { e.stopPropagation(); onAccount(r.ledger_account_id, period) }} className="text-left text-ink hover:underline">{r.name}</button>
                </td>
                <td className="px-3 py-2 text-right tabular-nums text-ink-3"><Amount minor={r.opening_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Amount minor={r.debit_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Amount minor={r.credit_minor} currency={currency} /></td>
                <td className={clsx('px-3 py-2 text-right tabular-nums font-medium', r.closing_minor < 0 ? 'text-ink-2' : 'text-ink')}>
                  <Amount minor={r.closing_minor} currency={currency} />
                </td>
              </tr>
            ))}
          </tbody>
          {data.rows.length > 0 && (
            <tfoot>
              <tr className="font-semibold text-ink border-t border-line">
                <td className="px-3 py-2" colSpan={2}>{t('trial.totals')}</td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.totals.opening_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.totals.debit_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.totals.credit_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.totals.closing_minor} currency={currency} /></td>
              </tr>
            </tfoot>
          )}
        </table>
      )}
      {data && data.rows.length > 0 && (
        <p role="status" className={clsx('px-5 py-3 text-xs', diff === 0 ? 'text-success' : 'text-danger')}>
          {diff === 0 ? t('trial.balanced') : t('trial.unbalanced', { amount: money(Math.abs(diff), currency) })}
        </p>
      )}
    </div>
  )
}
