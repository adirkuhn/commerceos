import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { X } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import * as api from './api'
import type { Connection } from './types'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'

// The shop's own WhatsApp number (#344): customers confirm their number by
// sending it a message from a confirmation link. Empty clears it.
export function WhatsAppShopNumberModal({ connection, onClose, onSaved }: {
  connection: Connection
  onClose: () => void
  onSaved: (connection: Connection) => void
}) {
  const { token } = useAuth()
  const { t } = useTranslation(['integrations', 'common'])
  const stored = connection.whatsapp_shop_phone_e164
  const [phone, setPhone] = useState(stored ? `+${stored}` : '')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function handleSave() {
    setSaving(true)
    setError('')
    try {
      onSaved(await api.setWhatsAppShopNumber(token ?? '', connection.id, phone.trim()))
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
          <h3 className="text-sm font-semibold text-ink">{t('shopNumber.title')}</h3>
          <button onClick={onClose} aria-label={t('common:actions.close')}>
            <X size={14} className="text-ink-4" />
          </button>
        </div>
        <p className="text-xs text-ink-4 mb-4">{t('shopNumber.intro')}</p>
        <label htmlFor="wa-shop-phone" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('shopNumber.phone')}</label>
        <input id="wa-shop-phone" type="tel" autoFocus value={phone} onChange={e => setPhone(e.target.value)} placeholder="+31 20 1234567"
          className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus" />
        <p className="mt-1.5 mb-4 text-2xs text-ink-4">{t('shopNumber.hint')}</p>
        {error && <p role="alert" className="text-xs text-danger bg-red-50 dark:bg-red-500/10 rounded-lg px-2 py-1.5 mb-3">{error}</p>}
        <button onClick={handleSave} disabled={saving}
          className="w-full py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50 transition-colors">
          {saving ? t('common:actions.saving') : t('common:actions.save')}
        </button>
      </div>
    </Dialog>
  )
}
