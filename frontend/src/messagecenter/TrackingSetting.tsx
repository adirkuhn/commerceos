import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Package } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { apiErrorText } from '../api/apiErrorText'
import { useResource } from '../routing/useResource'
import * as api from './api'

// TrackingSetting is the Automations tab's "Messages for WooCommerce
// orders" setting: the parcel messages (#343) and the refund messages
// (#342), each off by default, since WooCommerce usually emails its own
// customers. Owners, admins and holders of messages.tracking_settings.update
// change it, everyone else reads it.
export function TrackingSetting() {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const canEdit = useCanWrite(actionRules('messageCenter.trackingSetting'))
  const { data, setData, error: loadError } = useResource(() => api.getTrackingSettings(token ?? ''), [token])
  const [woo, setWoo] = useState(false)
  const [wooRefunds, setWooRefunds] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    if (data) {
      setWoo(data.woocommerce)
      setWooRefunds(data.woocommerce_refunds)
    }
  }, [data])

  async function save() {
    setError('')
    setSaved(false)
    setSaving(true)
    try {
      setData(await api.updateTrackingSettings(token ?? '', { woocommerce: woo, woocommerce_refunds: wooRefunds }))
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setSaving(false)
    }
  }

  const onOff = (on: boolean) => (on ? t('rules.tracking.on') : t('rules.tracking.off'))
  const current = !data ? '…' : t('rules.tracking.current', { parcels: onOff(data.woocommerce), refunds: onOff(data.woocommerce_refunds) })
  return (
    <details className="relative">
      <summary className="flex items-center gap-1.5 px-2 py-1.5 text-xs rounded-lg text-ink-3 hover:bg-hover cursor-pointer list-none">
        <Package size={13} aria-hidden /> {t('rules.tracking.title')}: <span className="font-medium text-ink-2">{current}</span>
      </summary>
      <div className="absolute right-0 z-20 mt-1 w-80 p-3 rounded-xl bg-raised border border-line shadow-panel space-y-2 text-xs">
        <p className="text-2xs text-ink-4">{t('rules.tracking.hint')}</p>
        {loadError && <p role="alert" className="text-danger">{loadError}</p>}
        <label className="flex items-center gap-2 text-ink">
          <input type="checkbox" checked={woo} disabled={!canEdit || !data} onChange={e => setWoo(e.target.checked)} />
          {t('rules.tracking.woo')}
        </label>
        <label className="flex items-center gap-2 text-ink">
          <input type="checkbox" checked={wooRefunds} disabled={!canEdit || !data} onChange={e => setWooRefunds(e.target.checked)} />
          {t('rules.tracking.wooRefunds')}
        </label>
        <p className="text-2xs text-ink-4">{t('rules.tracking.refundsHint')}</p>
        {canEdit && (
          <button type="button" onClick={save} disabled={saving || !data}
            className="h-7 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
            {t('rules.tracking.save')}
          </button>
        )}
        {error && <p role="alert" className="text-danger">{error}</p>}
        {saved && <p role="status" className="text-success">{t('rules.tracking.saved')}</p>}
      </div>
    </details>
  )
}
