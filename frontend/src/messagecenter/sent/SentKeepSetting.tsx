import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Settings2 } from 'lucide-react'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { useResource } from '../../routing/useResource'
import * as api from '../api'

export const KEEP_DAYS_MIN = 1
export const KEEP_DAYS_MAX = 36500

// parseKeepDays reads the days field: a whole number from 1 to 36500, or
// null when it is not one.
export function parseKeepDays(raw: string): number | null {
  if (!/^\d+$/.test(raw.trim())) return null
  const n = Number(raw.trim())
  return n >= KEEP_DAYS_MIN && n <= KEEP_DAYS_MAX ? n : null
}

type Mode = 'forever' | 'days'

// SentKeepSetting is the Sent tab's "Keep sent messages" setting: forever
// (the default) or for a number of days, after which saved messages are
// deleted once a day (document emails stay with their document). Opened
// from a summary in the toolbar; owners, admins and holders of
// oms.sent_email_settings.update change it, everyone else reads it.
export function SentKeepSetting() {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const canEdit = useCanWrite(actionRules('sentEmails.keepSetting'))
  const { data, setData, error: loadError } = useResource(() => api.getSentEmailSettings(token ?? ''), [token])
  const kept = data ? data.keep_days : undefined
  const [mode, setMode] = useState<Mode>('forever')
  const [days, setDays] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    if (!data) return
    setMode(data.keep_days === null ? 'forever' : 'days')
    setDays(data.keep_days === null ? '' : String(data.keep_days))
  }, [data])

  async function save() {
    setError('')
    setSaved(false)
    const keepDays = mode === 'forever' ? null : parseKeepDays(days)
    if (mode === 'days' && keepDays === null) {
      setError(t('sent.keep.invalid'))
      return
    }
    setSaving(true)
    try {
      const result = await api.updateSentEmailSettings(token ?? '', { keep_days: keepDays })
      setData(result)
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setSaving(false)
    }
  }

  const current = kept === undefined ? '…' : kept === null ? t('sent.keep.forever') : t('sent.keep.daysValue', { count: kept })
  const input = 'px-2 py-1 text-xs rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'
  return (
    <details className="relative">
      <summary className="flex items-center gap-1.5 px-2 py-1.5 text-xs rounded-lg text-ink-3 hover:bg-hover cursor-pointer list-none">
        <Settings2 size={13} aria-hidden /> {t('sent.keep.title')}: <span className="font-medium text-ink-2">{current}</span>
      </summary>
      <div className="absolute right-0 z-20 mt-1 w-72 p-3 rounded-xl bg-raised border border-line shadow-panel space-y-2 text-xs">
        <p className="text-2xs text-ink-4">{t('sent.keep.hint')}</p>
        {loadError && <p role="alert" className="text-danger">{loadError}</p>}
        <fieldset className="space-y-1.5" disabled={!canEdit || kept === undefined}>
          <legend className="sr-only">{t('sent.keep.title')}</legend>
          <label className="flex items-center gap-2 text-ink">
            <input type="radio" name="keep-mode" checked={mode === 'forever'} onChange={() => setMode('forever')} />
            {t('sent.keep.forever')}
          </label>
          <label className="flex items-center gap-2 text-ink">
            <input type="radio" name="keep-mode" checked={mode === 'days'} onChange={() => setMode('days')} />
            {t('sent.keep.days')}
          </label>
          {mode === 'days' && (
            <input type="number" min={KEEP_DAYS_MIN} max={KEEP_DAYS_MAX} step={1} value={days} onChange={e => setDays(e.target.value)}
              aria-label={t('sent.keep.daysInput')} className={`ml-6 w-28 ${input}`} />
          )}
        </fieldset>
        {canEdit && (
          <button type="button" onClick={save} disabled={saving || kept === undefined}
            className="h-7 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
            {t('sent.keep.save')}
          </button>
        )}
        {error && <p role="alert" className="text-danger">{error}</p>}
        {saved && <p role="status" className="text-success">{t('sent.keep.saved')}</p>}
      </div>
    </details>
  )
}
