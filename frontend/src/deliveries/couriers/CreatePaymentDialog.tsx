import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/common/Dialog'
import { apiErrorText } from '../../api/apiErrorText'

interface CreatePaymentDialogProps {
  count: number
  courier: string
  total: string
  onCreate: (note: string) => Promise<void>
  onClose: () => void
}

// Creates a payment still to pay for the chosen shipments; no invoice yet,
// that comes when it is marked paid.
export function CreatePaymentDialog({ count, courier, total, onCreate, onClose }: CreatePaymentDialogProps) {
  const { t } = useTranslation('deliveries')
  const [note, setNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      await onCreate(note)
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.pay.failed'))
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} dismissible={!saving} label={t('couriers.pay.title')}>
      <form onSubmit={submit} className="w-full max-w-md rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3 text-xs">
        <h3 className="text-sm font-semibold text-ink">{t('couriers.pay.title')}</h3>
        <p className="text-ink-3">{t('couriers.pay.body', { count, courier, total })}</p>
        <label className="block"><span className="block text-2xs font-semibold text-ink-3 mb-1">{t('couriers.pay.note')}</span>
          <textarea value={note} onChange={e => setNote(e.target.value)} maxLength={1000} rows={2} className="w-full px-2.5 py-1.5 rounded-lg bg-surface border border-line text-ink" /></label>
        {error && <p role="alert" className="text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={saving} className="px-3 py-1.5 rounded-lg bg-fill text-ink-2 hover:bg-hover">{t('couriers.pay.cancel')}</button>
          <button type="submit" disabled={saving} className="px-3 py-1.5 rounded-lg bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">{t('couriers.pay.confirm')}</button>
        </div>
      </form>
    </Dialog>
  )
}
