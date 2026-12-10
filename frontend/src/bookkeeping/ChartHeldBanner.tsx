import clsx from 'clsx'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { primary } from '../bank/ui'
import { confirmChart, getChart } from './api'

// Same roles as the backend's chart writes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

// While a new chart is held (nothing posted yet), asks the shop to check
// which account each use books to and to start bookkeeping. Shown on the
// chart, the bookkeeping settings and the bookkeeping pages; renders
// nothing once bookkeeping started.
export function ChartHeldBanner({ hideLink = false, onStarted, className }: {
  // On Settings > Bookkeeping itself the uses are right below.
  hideLink?: boolean
  onStarted?: () => void
  // Placement where it is shown (margins).
  className?: string
}) {
  const { t } = useTranslation('settings')
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [held, setHeld] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getChart(token ?? '')
      .then(c => { if (live) setHeld(!!c.setup && !c.setup.confirmed) })
      .catch(() => { /* the page shows its own load error */ })
    return () => { live = false }
  }, [token])

  if (!held) return null

  async function start() {
    setBusy(true)
    setError('')
    try {
      await confirmChart(token ?? '')
      setHeld(false)
      onStarted?.()
    } catch (e) {
      setError(apiErrorText(e) ?? t('chart.held.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby="chart-held-title" className={clsx('rounded-xl border border-warning/40 bg-warning/5 p-4 space-y-2', className)} data-testid="chart-held">
      <h3 id="chart-held-title" className="text-sm font-semibold text-ink">{t('chart.held.title')}</h3>
      <p className="text-xs text-ink-3">{t('chart.held.body')}</p>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <div className="flex flex-wrap items-center gap-3">
        {canEdit
          ? <button type="button" className={primary} disabled={busy} onClick={() => { void start() }}>{t('chart.held.start')}</button>
          : <p className="text-xs text-ink-4">{t('chart.held.ownerStarts')}</p>}
        {!hideLink && <Link to="/settings/bookkeeping" className="text-xs text-accent hover:underline">{t('chart.held.check')}</Link>}
      </div>
    </section>
  )
}
