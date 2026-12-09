import { useState, type FormEvent } from 'react'
import { Send, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'

export interface SendValues {
  to: string
  subject: string
  message: string
}

// Emailing a document with its PDF attached: to whom, the subject and the
// message, filled in beforehand in the document's language.
export function SendDocumentDialog({ initial, onSend, onClose, onSent }: {
  initial: SendValues
  onSend: (values: SendValues) => Promise<void>
  onClose: () => void
  onSent: () => void
}) {
  const { t } = useTranslation(['documents', 'common'])
  const [values, setValues] = useState(initial)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const set = (key: keyof SendValues, v: string) => setValues(x => ({ ...x, [key]: v }))
  const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSending(true)
    setError('')
    try {
      await onSend(values)
      onSent()
    } catch (err) {
      setError(apiErrorText(err) ?? t('send.failed'))
    } finally {
      setSending(false)
    }
  }

  return (
    <Dialog onClose={onClose} dismissible={!sending} label={t('send.title')} className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={sending ? undefined : onClose} />
      <form onSubmit={submit} className="relative w-full max-w-lg bg-raised rounded-xl shadow-2xl border border-line p-5 space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-ink">{t('send.title')}</h3>
          <button type="button" onClick={onClose} disabled={sending} aria-label={t('common:actions.close')}><X size={14} className="text-ink-4" /></button>
        </div>
        <div>
          <label htmlFor="send-to" className="block text-2xs font-medium text-ink-4 mb-1">{t('send.to')}</label>
          <input id="send-to" type="email" required value={values.to} onChange={e => set('to', e.target.value)} className={field} />
        </div>
        <div>
          <label htmlFor="send-subject" className="block text-2xs font-medium text-ink-4 mb-1">{t('send.subject')}</label>
          <input id="send-subject" required maxLength={200} value={values.subject} onChange={e => set('subject', e.target.value)} className={field} />
        </div>
        <div>
          <label htmlFor="send-message" className="block text-2xs font-medium text-ink-4 mb-1">{t('send.message')}</label>
          <textarea id="send-message" rows={7} maxLength={10000} value={values.message} onChange={e => set('message', e.target.value)} className={field} />
          <p className="mt-1 text-2xs text-ink-4">{t('send.attached')}</p>
        </div>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={sending} className="px-3 py-2 rounded-lg border border-line text-xs font-semibold text-ink-2 hover:bg-hover">
            {t('common:actions.cancel')}
          </button>
          <button type="submit" disabled={sending}
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            <Send size={13} /> {sending ? t('send.sending') : t('send.send')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
