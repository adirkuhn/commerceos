import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { X } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import * as api from './api'
import type { Connection } from './types'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'

// The WhatsApp assistant (#379): the bot that answers customers' messages.
// Off by default: the shop's number is usually the one customers write to
// a person on. Off, messages are still saved, and a number's confirmation
// link and STOP still get their answer.
export function WhatsAppAssistantModal({ connection, onClose, onSaved }: {
  connection: Connection
  onClose: () => void
  onSaved: (connection: Connection) => void
}) {
  const { token } = useAuth()
  const { t } = useTranslation(['integrations', 'common'])
  const [enabled, setEnabled] = useState(connection.whatsapp_assistant_enabled ?? false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function handleSave() {
    setSaving(true)
    setError('')
    try {
      onSaved(await api.setWhatsAppAssistant(token ?? '', connection.id, enabled))
      onClose()
    } catch (err) {
      setError(apiErrorText(err) ?? t('saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className="fixed inset-0 z-50 flex items-center justify-center">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={onClose} />
      <div className="relative w-full max-w-sm bg-raised rounded-xl shadow-2xl border border-line p-5">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-sm font-semibold text-ink">{t('assistant.title')}</h3>
          <button onClick={onClose} aria-label={t('common:actions.close')}>
            <X size={14} className="text-ink-4" />
          </button>
        </div>
        <p className="text-xs text-ink-4 mb-2">{t('assistant.intro')}</p>
        <p className="text-xs text-ink-4 mb-4">{t('assistant.offKeeps')}</p>
        <label className="flex items-center gap-2 mb-4 cursor-pointer">
          <input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} className="rounded" />
          <span className="text-xs text-ink-2">{t('assistant.enable')}</span>
        </label>
        {error && <p role="alert" className="text-xs text-danger bg-red-50 dark:bg-red-500/10 rounded-lg px-2 py-1.5 mb-3">{error}</p>}
        <button onClick={handleSave} disabled={saving}
          className="w-full py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50 transition-colors">
          {saving ? t('common:actions.saving') : t('common:actions.save')}
        </button>
      </div>
    </Dialog>
  )
}
