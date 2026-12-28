import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { apiErrorText } from '../../api/apiErrorText'
import { listLedgerAccounts } from '../../bookkeeping/api'
import type { LedgerAccount } from '../../bookkeeping/types'
import { Money } from '../../format/amountVisibility'
import { useQueryEnum } from '../../routing/useQueryState'
import { useShopCurrency } from '../../fx/hooks/useShopCurrency'
import { listAccounts } from '../api'
import type { BankAccount } from '../types'
import { secondary } from '../ui'
import { getSuspenseAccount } from './api'
import { OpenTransactionList } from './OpenTransactionList'
import type { SuspenseSummary } from './types'
import { WaitingPaymentList } from './WaitingPaymentList'

export const TO_CLASSIFY_TABS = ['bank', 'payments'] as const
export type ToClassifyTab = typeof TO_CLASSIFY_TABS[number]

// ToClassifyPage (/bank/to-classify, ?tab=bank|payments): what waits on
// the suspense account. Its balance is the open bank transactions, the
// payments typed in that wait for their bank transaction, and the rest
// (lines booked there by hand or by an import), shown on the account's
// own page in the journal.
export function ToClassifyPage({ token, onBack }: { token: string; onBack: () => void }) {
  const { t } = useTranslation('bank')
  const [tab, setTab] = useQueryEnum<ToClassifyTab>('tab', TO_CLASSIFY_TABS, 'bank', { resets: ['page', 'q', 'direction'] })
  const [summary, setSummary] = useState<SuspenseSummary | null>(null)
  const [chart, setChart] = useState<LedgerAccount[]>([])
  const [banks, setBanks] = useState<BankAccount[]>([])
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    getSuspenseAccount(token).then(s => { if (live) setSummary(s) },
      err => { if (live) setError(apiErrorText(err) ?? t('toClassify.failed')) })
    return () => { live = false }
  }, [token, reload, t])

  useEffect(() => {
    let live = true
    Promise.all([listLedgerAccounts(token), listAccounts(token)])
      .then(([c, b]) => { if (live) { setChart(c); setBanks(b) } },
        err => { if (live) setError(apiErrorText(err) ?? t('toClassify.failed')) })
    return () => { live = false }
  }, [token, t])

  const changed = useCallback(() => setReload(n => n + 1), [])
  // The suspense account is kept in the books' currency.
  const currency = useShopCurrency(token) ?? 'EUR'

  return (
    <div className="flex flex-col h-full">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className={secondary} aria-label={t('toClassify.back')}><ArrowLeft size={13} /></button>
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('toClassify.heading')}</h1>
          <p className="text-xs text-ink-4">{t('toClassify.intro')}</p>
        </div>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      <div className="p-5 space-y-4">
        {summary && (
          <dl className="grid grid-cols-2 md:grid-cols-4 gap-3" aria-label={t('toClassify.summary')}>
            <Figure label={t('toClassify.balance')}><Money minor={summary.balance_minor} currency={currency} /></Figure>
            <Figure label={t('toClassify.bankTotal', { count: summary.bank.count })}>
              <Money minor={summary.bank.money_in_minor} currency={currency} />
            </Figure>
            <Figure label={t('toClassify.paymentsTotal', { count: summary.payments.count })}>
              <Money minor={summary.payments.money_in_minor} currency={currency} />
            </Figure>
            <Figure label={t('toClassify.other')}>
              {summary.account_id
                ? <Link to={`/bookkeeping/accounts/${encodeURIComponent(summary.account_id)}`} className="text-accent hover:underline">
                    <Money minor={summary.other_minor} currency={currency} />
                  </Link>
                : <Money minor={summary.other_minor} currency={currency} />}
            </Figure>
          </dl>
        )}
        {summary?.clear && <p className="text-xs text-ink-3">{t('toClassify.clear')}</p>}
        <div className="flex gap-1 border-b border-line" role="tablist">
          {TO_CLASSIFY_TABS.map(k => (
            <button key={k} type="button" role="tab" aria-selected={tab === k} onClick={() => setTab(k)}
              className={`px-2.5 py-1.5 text-xs font-medium border-b-2 transition-colors ${
                tab === k ? 'border-accent text-accent' : 'border-transparent text-ink-4 hover:text-ink-2'}`}>
              {t(`toClassify.tab.${k}`)}
            </button>
          ))}
        </div>
        <div role="tabpanel">
          {tab === 'bank'
            ? <OpenTransactionList token={token} accounts={banks} />
            : <WaitingPaymentList token={token} accounts={chart} onChanged={changed} />}
        </div>
      </div>
    </div>
  )
}

function Figure({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-line bg-raised px-3 py-2">
      <dt className="text-2xs text-ink-4">{label}</dt>
      <dd className="text-sm font-semibold text-ink tabular-nums">{children}</dd>
    </div>
  )
}
