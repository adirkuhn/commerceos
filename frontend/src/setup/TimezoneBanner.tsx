import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { Clock } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { isTenantOwner } from '../auth/roles'
import { getTenantSettings, updateTenantSettings } from '../settings/api'
import { apiErrorText } from '../api/apiErrorText'
import { notifySetupChanged, onSetupChanged } from './events'
import { SETUP_PATHS } from './steps'
import { browserTimeZone } from './timezone'

// A warning for the owner while the shop has no timezone: until then every
// "today" (payments, invoices, reports) is the UTC day. One click takes the
// browser's zone.
export function TimezoneBanner() {
  const { token, user } = useAuth()
  const { t } = useTranslation('setup')
  const owner = isTenantOwner(user?.role)
  const [unset, setUnset] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const zone = browserTimeZone()
  const self = useRef({})

  const load = useCallback(() => {
    if (!owner || !token) return () => {}
    let cancelled = false
    getTenantSettings(token)
      .then(s => { if (!cancelled) setUnset(!s.timezone) })
      .catch(() => { /* the banner is a hint; the settings page shows the error */ })
    return () => { cancelled = true }
  }, [owner, token])

  useEffect(() => {
    let stop = load()
    const off = onSetupChanged(() => { stop(); stop = load() }, self.current)
    return () => { stop(); off() }
  }, [load])

  if (!unset) return null

  async function applyZone(z: string) {
    setBusy(true)
    setError(null)
    try {
      await updateTenantSettings(token ?? '', { timezone: z })
      setUnset(false)
      notifySetupChanged(self.current)
    } catch (e) {
      setError(apiErrorText(e) ?? t('errors.save'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div role="status" className="flex flex-wrap items-center gap-3 px-6 py-2 border-b border-line bg-warning/10 text-sm text-ink">
      <Clock size={16} className="shrink-0 text-warning" aria-hidden />
      <span className="flex-1 min-w-[12rem]">{t('banner.text')}</span>
      {error && <span className="text-danger">{error}</span>}
      {zone && (
        <button type="button" disabled={busy} onClick={() => applyZone(zone)}
          className="h-7 px-3 rounded-md bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
          {t('steps.timezone.use', { zone })}
        </button>
      )}
      <Link to={SETUP_PATHS.timezone} className="text-xs font-medium text-accent hover:underline">{t('chooseOther')}</Link>
    </div>
  )
}
