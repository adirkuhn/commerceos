import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { MailCheck } from 'lucide-react'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { useResource } from '../../routing/useResource'
import * as api from '../api'

// ReadReceiptSetting is the Sent tab's "Read receipts" setting: whether
// customer emails (order confirmations, quotes, invoices, credit notes and
// automation emails to the customer) ask the customer's mail app for a
// read receipt -- on by default -- and the address receipts go to (empty:
// the address the emails go out from). Receipts are only seen when they
// arrive in the mailbox email-in reads; it warns when email-in is off.
// Owners, admins and holders of oms.read_receipt_settings.update change
// it, everyone else reads it.
export function ReadReceiptSetting() {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const canEdit = useCanWrite(actionRules('sentEmails.readReceiptSetting'))
  const { data, setData, error: loadError } = useResource(() => api.getReadReceiptSettings(token ?? ''), [token])
  const [ask, setAsk] = useState(true)
  const [address, setAddress] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    if (!data) return
    setAsk(data.ask)
    setAddress(data.address)
  }, [data])

  async function save() {
    setError('')
    setSaved(false)
    setSaving(true)
    try {
      setData(await api.updateReadReceiptSettings(token ?? '', { ask, address: address.trim() }))
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setSaving(false)
    }
  }

  const current = !data ? '…' : data.ask ? t('sent.receipts.on') : t('sent.receipts.off')
  const sender = data?.sender_address ?? ''
  const input = 'w-full px-2 py-1 text-xs rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'
  return (
    <details className="relative">
      <summary className="flex items-center gap-1.5 px-2 py-1.5 text-xs rounded-lg text-ink-3 hover:bg-hover cursor-pointer list-none">
        <MailCheck size={13} aria-hidden /> {t('sent.receipts.title')}: <span className="font-medium text-ink-2">{current}</span>
      </summary>
      <div className="absolute right-0 z-20 mt-1 w-80 p-3 rounded-xl bg-raised border border-line shadow-panel space-y-2 text-xs">
        <p className="text-2xs text-ink-4">{t('sent.receipts.hint')}</p>
        {loadError && <p role="alert" className="text-danger">{loadError}</p>}
        <fieldset className="space-y-2" disabled={!canEdit || !data}>
          <legend className="sr-only">{t('sent.receipts.title')}</legend>
          <label className="flex items-center gap-2 text-ink">
            <input type="checkbox" checked={ask} onChange={e => setAsk(e.target.checked)} />
            {t('sent.receipts.ask')}
          </label>
          <label className="block space-y-1">
            <span className="text-ink-3">{t('sent.receipts.address')}</span>
            <input type="email" value={address} onChange={e => setAddress(e.target.value)} placeholder={sender}
              maxLength={254} className={input} />
          </label>
          <p className="text-2xs text-ink-4">
            {sender ? t('sent.receipts.addressHint', { sender }) : t('sent.receipts.addressHintNoSender')}
          </p>
        </fieldset>
        <p className="text-2xs text-ink-4">{t('sent.receipts.mailboxHint')}</p>
        {data && !data.email_in_on && (
          <p role="note" className="text-2xs text-warning">
            {t('sent.receipts.emailInOff')}{' '}
            <Link to="/settings/email-in" className="text-accent hover:underline">{t('sent.receipts.emailInLink')}</Link>
          </p>
        )}
        {canEdit && (
          <button type="button" onClick={save} disabled={saving || !data}
            className="h-7 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
            {t('sent.receipts.save')}
          </button>
        )}
        {error && <p role="alert" className="text-danger">{error}</p>}
        {saved && <p role="status" className="text-success">{t('sent.receipts.saved')}</p>}
      </div>
    </details>
  )
}
