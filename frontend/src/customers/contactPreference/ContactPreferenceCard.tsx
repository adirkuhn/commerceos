import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useDateFormat } from '../../format/DateFormatProvider'
import type { ContactChange, Customer, TrackingChannel } from '../types'
import { WhatsAppConfirm, type WhatsAppCalls } from './WhatsAppConfirm'

const CHANNELS: TrackingChannel[] = ['email', 'whatsapp', 'both']

// ContactPreferenceCard shows and sets how a customer is told about their
// shipments (#344), their WhatsApp number and whether it is confirmed, and
// their contact history. set and list are the API calls; canEdit hides the
// choice from a user who may not change it. whatsapp confirms or stops the
// number (left out: not offered); onChanged gets the customer it changed.
export function ContactPreferenceCard({ customer, canEdit, set, list, whatsapp, onChanged }: {
  customer: Customer
  canEdit: boolean
  set: (channel: TrackingChannel) => Promise<Customer>
  list: () => Promise<ContactChange[]>
  whatsapp?: { calls: WhatsAppCalls; canConfirm: boolean; canStop: boolean }
  onChanged?: (customer: Customer) => void
}) {
  const { t } = useTranslation('customers')
  const { formatDateTime } = useDateFormat()
  const [channel, setChannel] = useState<TrackingChannel>(customer.tracking_channel ?? 'email')
  const [changes, setChanges] = useState<ContactChange[]>([])
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => { setChannel(customer.tracking_channel ?? 'email') }, [customer.id, customer.tracking_channel])
  useEffect(() => {
    let live = true
    list().then(c => { if (live) setChanges(c) }, e => { if (live) setError(apiErrorText(e) ?? String(e)) })
    return () => { live = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [customer.id, reload])

  async function choose(next: TrackingChannel) {
    const before = channel
    setChannel(next)
    setSaving(true)
    setError('')
    try {
      const saved = await set(next)
      setChannel(saved.tracking_channel ?? next)
      setReload(r => r + 1)
      onChanged?.(saved)
    } catch (e) {
      setChannel(before)
      setError(apiErrorText(e) ?? String(e))
    } finally {
      setSaving(false)
    }
  }

  const value = (field: ContactChange['field'], v: string) => {
    if (!v) return t('contactPreference.none')
    if (field === 'tracking_channel') return t(`contactPreference.channels.${v as TrackingChannel}`)
    if (field === 'whatsapp') return t(`contactPreference.whatsappStates.${v as 'confirmed' | 'stopped'}`)
    return v
  }
  const wantsWhatsApp = channel !== 'email'

  return (
    <section aria-labelledby="contact-preference-title" className="rounded-xl border border-line p-4 space-y-3 text-xs">
      <h3 id="contact-preference-title" className="text-xs font-semibold text-ink">{t('contactPreference.title')}</h3>
      <div className="space-y-1">
        <label htmlFor="tracking-channel" className="block text-ink-3">{t('contactPreference.tracking')}</label>
        {canEdit ? (
          <select id="tracking-channel" value={channel} disabled={saving} onChange={e => choose(e.target.value as TrackingChannel)}
            className="w-full px-2 py-1.5 rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
            {CHANNELS.map(c => <option key={c} value={c}>{t(`contactPreference.channels.${c}`)}</option>)}
          </select>
        ) : (
          <p id="tracking-channel" className="text-ink">{t(`contactPreference.channels.${channel}`)}</p>
        )}
        <p className="text-ink-4">{t('contactPreference.hint')}</p>
      </div>
      <p className="text-ink-3">
        {t('contactPreference.whatsapp')}{' '}
        {customer.whatsapp_number
          ? <span className="text-ink">+{customer.whatsapp_number} · {customer.whatsapp_confirmed ? t('contactPreference.confirmed') : t('contactPreference.notConfirmed')}</span>
          : <span className="text-ink-4">{t('contactPreference.noNumber')}</span>}
      </p>
      {wantsWhatsApp && !customer.whatsapp_confirmed && <p role="status" className="text-warning">{t('contactPreference.fallback')}</p>}
      {whatsapp && (
        <WhatsAppConfirm customer={customer} calls={whatsapp.calls} canConfirm={whatsapp.canConfirm} canStop={whatsapp.canStop}
          onChanged={c => { setReload(r => r + 1); onChanged?.(c) }} />
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
      <div>
        <h4 className="text-2xs font-semibold caps-label text-ink-4 mb-1">{t('contactPreference.history')}</h4>
        {changes.length === 0 ? (
          <p className="text-ink-4">{t('contactPreference.noHistory')}</p>
        ) : (
          <ul className="space-y-1">
            {changes.map(c => (
              <li key={c.id} className="flex justify-between gap-3 text-ink-3">
                <span className="text-ink">
                  {t(`contactPreference.fields.${c.field}`)}: {value(c.field, c.old_value)} → {value(c.field, c.new_value)}
                  {c.actor.startsWith('customer') && <span className="text-ink-4"> · {t('contactPreference.byCustomer')}</span>}
                </span>
                <span className="shrink-0">{formatDateTime(c.created_at)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}
