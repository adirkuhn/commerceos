import { useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { EntityLink } from '../../entities/EntityLink'
import { EMAIL_CHANGE_PATH } from '../../entities/entityTypes'
import { useDateFormat } from '../../format/DateFormatProvider'
import { idFromPath } from '../../routes'
import { approveEmailChange, getEmailChange, refuseEmailChange } from '../api'
import type { EmailChange } from '../types'

const button = 'px-3 py-1.5 rounded-lg border border-line text-ink-2 hover:bg-hover disabled:opacity-50'

// EmailChangePage is a request to change a customer's email address, at
// its own URL (#344): where it stands, and Approve or Refuse once the
// customer confirmed it.
export default function EmailChangePage() {
  const { token } = useAuth()
  const { t } = useTranslation('customers')
  const { formatDateTime } = useDateFormat()
  const id = idFromPath(useLocation().pathname, EMAIL_CHANGE_PATH) ?? ''
  const canDecide = useCanWrite(actionRules('customers.emailChangeDecide'))
  const [change, setChange] = useState<EmailChange | null>(null)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!token || !id) return
    let live = true
    getEmailChange(token, id).then(c => { if (live) setChange(c) }, e => { if (live) setError(apiErrorText(e) ?? String(e)) })
    return () => { live = false }
  }, [token, id])

  async function decide(call: () => Promise<EmailChange>) {
    setBusy(true)
    setError('')
    try {
      setChange(await call())
    } catch (e) {
      setError(apiErrorText(e) ?? String(e))
    } finally {
      setBusy(false)
    }
  }

  if (!change) return error ? <p role="alert" className="p-5 text-xs text-danger">{error}</p> : null
  const open = change.status === 'pending' || change.status === 'confirmed'
  const row = (label: string, value: React.ReactNode) => (
    <div className="flex gap-3"><dt className="w-40 shrink-0 text-ink-4">{label}</dt><dd className="text-ink">{value}</dd></div>
  )

  return (
    <div className="p-5 max-w-2xl space-y-4 text-xs">
      <div>
        <h1 className="text-sm font-semibold text-ink">{t('emailChanges.pageTitle', { email: change.new_email })}</h1>
        <p className="text-ink-3">{t(`emailChanges.status.${change.status}`)}</p>
      </div>
      <dl className="space-y-1.5">
        {row(t('emailChanges.customer'), <EntityLink type="customer" id={change.customer_id} className="text-accent">{t('emailChanges.openCustomer')}</EntityLink>)}
        {row(t('emailChanges.oldEmail'), change.old_email || t('contactPreference.none'))}
        {row(t('emailChanges.newEmail'), change.new_email)}
        {row(t('emailChanges.requested'), formatDateTime(change.created_at))}
        {change.status === 'pending' && row(t('emailChanges.linkUntil'), formatDateTime(change.expires_at))}
        {change.confirmed_at && row(t('emailChanges.confirmedAt'), formatDateTime(change.confirmed_at))}
        {change.decided_at && row(t('emailChanges.decidedAt'), formatDateTime(change.decided_at))}
        {change.reason && row(t('emailChanges.reason'), change.reason)}
      </dl>
      <p className="text-ink-4">{t(`emailChanges.explain.${change.status}`)}</p>
      {canDecide && open && (
        <div className="space-y-2">
          <div className="flex gap-2">
            {change.status === 'confirmed' && (
              <button type="button" className={button} disabled={busy}
                onClick={() => decide(() => approveEmailChange(token ?? '', change.customer_id, change.id))}>{t('emailChanges.approve')}</button>
            )}
            <button type="button" className={button} disabled={busy}
              onClick={() => decide(() => refuseEmailChange(token ?? '', change.customer_id, change.id, reason.trim()))}>{t('emailChanges.refuse')}</button>
          </div>
          <label htmlFor="refuse-reason" className="block text-ink-3">{t('emailChanges.reasonLabel')}</label>
          <input id="refuse-reason" value={reason} maxLength={500} onChange={e => setReason(e.target.value)}
            className="w-full px-2 py-1.5 rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
        </div>
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </div>
  )
}
