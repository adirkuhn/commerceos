import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { apiErrorText } from '../api/apiErrorText'
import { getRefundSettings, updateRefundSettings } from '../oms/api'
import { refundRouteLabel } from '../oms/refunds/refundRoutes'
import type { RefundRouteSetting } from '../oms/types'

// Settings > Payment methods: per refund route, whether a new refund is
// paid back through it by itself (#295 part 2) or waits on Refunds to
// pay. Switching a route on sends only refunds made afterwards, never the
// ones already waiting. Saves on change; each switch sends only its own
// route.
export function AutoRefundSection() {
  const { t } = useTranslation(['settings', 'common'])
  const { token } = useAuth()
  const canEdit = useCanWrite(actionRules('refunds.automaticSetting'))
  const [routes, setRoutes] = useState<RefundRouteSetting[] | null>(null)
  const [saving, setSaving] = useState('')
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    if (!token) return
    getRefundSettings(token).then(setRoutes).catch((err: unknown) => setError(apiErrorText(err) ?? t('autoRefunds.loadFailed')))
  }, [token, t])

  async function toggle(route: string, automatic: boolean) {
    setSaving(route)
    setError('')
    setSaved(false)
    try {
      setRoutes(await updateRefundSettings(token ?? '', [{ route, automatic }]))
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('autoRefunds.saveFailed'))
    } finally {
      setSaving('')
    }
  }

  return (
    <section aria-labelledby="auto-refunds-title" className="mt-6 bg-raised rounded-xl border border-line p-4 space-y-3">
      <div>
        <h3 id="auto-refunds-title" className="text-sm font-semibold text-ink">{t('autoRefunds.title')}</h3>
        <p className="text-2xs text-ink-4 mt-0.5">{t('autoRefunds.subtitle')}</p>
      </div>
      {!routes && !error && <p className="text-2xs text-ink-4">{t('common:status.loading')}</p>}
      {routes && (
        <ul className="divide-y divide-line/60">
          {routes.map(r => (
            <li key={r.route} className="flex items-start justify-between gap-4 py-2">
              <span>
                <span className="block text-xs font-medium text-ink">{refundRouteLabel(r.route)}</span>
                <span className="block text-2xs text-ink-3 mt-0.5">{t(`autoRefunds.routeText.${r.route}`)}</span>
              </span>
              <label className="flex items-center gap-2 text-2xs text-ink-2 shrink-0">
                <input type="checkbox" role="switch" checked={r.automatic} disabled={!canEdit || saving !== ''}
                  onChange={e => { void toggle(r.route, e.target.checked) }}
                  aria-label={t('autoRefunds.switchLabel', { route: refundRouteLabel(r.route) })} className="accent-accent" />
                {r.automatic ? t('autoRefunds.on') : t('autoRefunds.off')}
              </label>
            </li>
          ))}
        </ul>
      )}
      <p className="text-2xs text-ink-4">{t('autoRefunds.onlyNew')}</p>
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      {saved && <p role="status" className="text-2xs text-success">{t('common:status.saved')}</p>}
    </section>
  )
}
