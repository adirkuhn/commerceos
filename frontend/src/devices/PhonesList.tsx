import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Smartphone } from 'lucide-react'
import { listDevices, revokeDevice, type Device } from './api'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { apiErrorText } from '../api/apiErrorText'
import { shortUserId } from '../packing/lockDisplay'

interface Props {
  token: string
  // all lists every phone of the shop (owners and admins); otherwise the
  // signed-in user's own.
  all: boolean
  // userName shows whose phone it is, when all.
  userName?: (userId: string) => string
}

// PhonesList is the phones signed in with the CommerceOS app, each with a
// Revoke button that signs it out for good. A phone whose user is not a
// known shop member (a super admin connects as the shop's owner) is shown
// as an unknown user, never with a blank name.
export function PhonesList({ token, all, userName }: Props) {
  const { t } = useTranslation('devices')
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [devices, setDevices] = useState<Device[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      setDevices(await listDevices(token, all))
    } catch (e) {
      setError(apiErrorText(e) ?? t('loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, all, t])

  useEffect(() => { load() }, [load])

  // owner names the phone's user; userName falls back to the short id for
  // a user who is not a known member.
  const owner = (userId: string) => {
    const name = userName?.(userId) ?? ''
    return name === '' || name === shortUserId(userId) ? t('unknownUser', { id: userId.slice(0, 6) }) : name
  }

  const revoke = async (d: Device) => {
    if (!(await confirm({ title: t('revokeTitle', { name: d.name }), message: t('revokeMessage'), confirmLabel: t('revoke'), destructive: true }))) return
    setError(null)
    try {
      await revokeDevice(token, d.id)
      await load()
    } catch (e) {
      setError(apiErrorText(e) ?? t('revokeFailed'))
    }
  }

  return (
    <section aria-label={t('phones')} className="space-y-2">
      <h3 className="text-sm font-semibold text-ink">{t('phones')}</h3>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {!loading && devices.length === 0 && !error && <p className="text-xs text-ink-4">{t('none')}</p>}
      {devices.length > 0 && (
        <ul className="divide-y divide-line rounded-xl border border-line bg-raised">
          {devices.map(d => (
            <li key={d.id} className="flex items-center gap-3 px-4 py-3 text-xs">
              <Smartphone size={16} className="text-ink-4 shrink-0" aria-hidden />
              <div className="flex-1 min-w-0">
                <p className="font-medium text-ink truncate">{d.name}</p>
                <p className="text-ink-4">
                  {all && userName ? `${owner(d.user_id)} · ` : ''}
                  {t('connected', { date: formatDate(d.created_at) })}
                  {d.last_seen_at ? ` · ${t('lastSeen', { date: formatDate(d.last_seen_at) })}` : ''}
                </p>
              </div>
              {d.revoked_at
                ? <span className="text-ink-4">{t('revokedOn', { date: formatDate(d.revoked_at) })}</span>
                : (
                  <button
                    type="button"
                    onClick={() => revoke(d)}
                    aria-label={t('revokeNamed', { name: d.name })}
                    className="px-2.5 py-1 rounded-lg border border-line text-danger hover:bg-danger/10"
                  >
                    {t('revoke')}
                  </button>
                )}
            </li>
          ))}
        </ul>
      )}
      {confirmDialog}
    </section>
  )
}
