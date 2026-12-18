import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { getChart, listLedgerAccounts } from './api'
import { ChartEditor } from './ChartEditor'
import { ChartHeldBanner } from './ChartHeldBanner'
import { ChartResetPanel } from './ChartResetPanel'
import { LedgerAccountsTable } from './LedgerAccountsTable'
import { LedgerDuplicates } from './LedgerDuplicates'
import { SetUpChartForm } from './SetUpChartForm'
import type { Chart, LedgerAccount } from './types'

// Same roles as the backend's settings writes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

// Settings > Chart of accounts (Financial on): set it up from the
// country's standard chart or empty, then see the accounts by type;
// owners and admins edit them there, start bookkeeping on a new chart
// (ChartHeldBanner) and can reset it while only posting used it.
export function ChartSection() {
  const { t } = useTranslation('settings')
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [chart, setChart] = useState<Chart | null>(null)
  const [accounts, setAccounts] = useState<LedgerAccount[] | null>(null)
  const [error, setError] = useState('')
  // Bumped to read the chart again (after a setup or a reset).
  const [version, setVersion] = useState(0)

  useEffect(() => {
    let live = true
    getChart(token ?? '')
      .then(async c => {
        if (!live) return
        setChart(c)
        if (c.setup) {
          const list = await listLedgerAccounts(token ?? '', { usage: canEdit })
          if (live) setAccounts(list)
        } else {
          setAccounts(null)
        }
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('chart.loadFailed')) })
    return () => { live = false }
  }, [token, t, canEdit, version])

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('chart.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{accounts ? t(canEdit ? 'chart.introEdit' : 'chart.introSetUp') : t('chart.intro')}</p>
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {chart === null && !error && <p className="text-sm text-ink-4">{t('chart.loading')}</p>}
      {chart?.setup && <ChartHeldBanner key={version} onStarted={() => setVersion(v => v + 1)} />}
      {accounts && <LedgerDuplicates accounts={accounts} canEdit={canEdit} onMerged={() => setVersion(v => v + 1)} />}
      {accounts && (canEdit
        ? <ChartEditor accounts={accounts} onChange={setAccounts} />
        : <LedgerAccountsTable accounts={accounts.filter(a => !a.archived)} />)}
      {accounts && (
        <p className="text-sm text-ink-3">
          <Link to="/settings/bookkeeping" className="text-accent hover:underline">{t('chart.bookkeepingLink')}</Link>
        </p>
      )}
      {accounts && canEdit && chart?.setup && (
        <ChartResetPanel blockers={chart.setup.reset_blocked_by} onReset={() => setVersion(v => v + 1)} />
      )}
      {chart && !chart.setup && !accounts && (
        canEdit
          ? <SetUpChartForm schemes={chart.schemes} onDone={list => {
            setAccounts(list.map(a => ({ ...a, usage: { booked: false, used: false } })))
            setVersion(v => v + 1)
          }} />
          : <p className="text-sm text-ink-3">{t('chart.readOnly')}</p>
      )}
    </div>
  )
}
