import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { getChart, listLedgerAccounts } from './api'
import { LedgerAccountsTable } from './LedgerAccountsTable'
import { SetUpChartForm } from './SetUpChartForm'
import { StockBooksSection } from './StockBooksSection'
import type { Chart, LedgerAccount } from './types'

// Same roles as the backend's settings writes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

// Settings > Chart of accounts (Financial on): set it up once, from the
// country's standard chart or empty, then see the accounts by type.
export function ChartSection() {
  const { t } = useTranslation('settings')
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [chart, setChart] = useState<Chart | null>(null)
  const [accounts, setAccounts] = useState<LedgerAccount[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getChart(token ?? '')
      .then(async c => {
        if (!live) return
        setChart(c)
        if (c.setup) {
          const list = await listLedgerAccounts(token ?? '')
          if (live) setAccounts(list)
        }
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('chart.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('chart.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{accounts ? t('chart.introSetUp') : t('chart.intro')}</p>
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {chart === null && !error && <p className="text-sm text-ink-4">{t('chart.loading')}</p>}
      {accounts && <LedgerAccountsTable accounts={accounts} />}
      {accounts && (
        <StockBooksSection token={token ?? ''} accounts={accounts} canEdit={canEdit}
          onAccountsChanged={() => { listLedgerAccounts(token ?? '').then(setAccounts).catch(() => { /* the list shown stays */ }) }} />
      )}
      {chart && !chart.setup && !accounts && (
        canEdit
          ? <SetUpChartForm schemes={chart.schemes} onDone={setAccounts} />
          : <p className="text-sm text-ink-3">{t('chart.readOnly')}</p>
      )}
    </div>
  )
}
