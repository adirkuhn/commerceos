import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Download, Trash2 } from 'lucide-react'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { useConfirm } from '../../components/common/useConfirm'
import { downloadBlob } from '../../newsletter/download'
import * as api from '../api'

interface Props {
  customerId: string
  // Called after the messages were erased, with how many went.
  onErased: (deleted: number) => void
}

const BUTTON = 'flex items-center gap-1 px-2 py-1 rounded-md text-2xs font-medium hover:bg-hover disabled:opacity-50'

// CustomerMessagesActions are the customer's personal-data actions on
// their messages: Export downloads every message sent to them (with its
// content) as a JSON file; Erase deletes the saved ones after asking
// (invoice, quote and order emails stay with their document) and says how
// many went. Erase is offered to holders of oms.sent_emails.erase.
export function CustomerMessagesActions({ customerId, onErased }: Props) {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const { confirm, confirmDialog } = useConfirm()
  const canErase = useCanWrite(actionRules('sentEmails.erase'))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [erased, setErased] = useState<number | null>(null)

  async function exportMessages() {
    setBusy(true)
    setError('')
    try {
      const messages = await api.exportSentEmails(token ?? '', customerId)
      downloadBlob(new Blob([JSON.stringify(messages, null, 2)], { type: 'application/json' }), `customer-${customerId}-messages.json`)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setBusy(false)
    }
  }

  async function eraseMessages() {
    if (!(await confirm({ title: t('sent.personal.eraseTitle'), message: t('sent.personal.eraseMessage'), confirmLabel: t('sent.personal.eraseConfirm'), destructive: true }))) return
    setBusy(true)
    setError('')
    setErased(null)
    try {
      const { deleted } = await api.eraseSentEmails(token ?? '', customerId)
      setErased(deleted)
      onErased(deleted)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <button type="button" onClick={exportMessages} disabled={busy} className={`${BUTTON} text-ink-3`}>
        <Download size={12} aria-hidden /> {t('sent.personal.export')}
      </button>
      {canErase && (
        <button type="button" onClick={eraseMessages} disabled={busy} className={`${BUTTON} text-danger`}>
          <Trash2 size={12} aria-hidden /> {t('sent.personal.erase')}
        </button>
      )}
      {error && <span role="alert" className="text-2xs text-danger">{error}</span>}
      {erased !== null && <span role="status" className="text-2xs text-success">{t('sent.personal.erased', { count: erased })}</span>}
      {confirmDialog}
    </>
  )
}
