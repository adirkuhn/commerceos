import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../../format/amountVisibility'
import { Dialog } from '../../components/common/Dialog'
import { backdrop, input, label, overlay, panel, primary, secondary } from '../../bank/ui'
import { apiErrorText } from '../../api/apiErrorText'
import { today } from '../../journal/lines'
import type { MarkRefundPaidInput, SalesOrderRefund } from '../types'

// Asks the day the refund was paid back (today by default, never later)
// and, optionally, the provider's or bank's reference.
export function MarkRefundPaidDialog({ refund, onClose, onSubmit }: {
  refund: SalesOrderRefund
  onClose: () => void
  onSubmit: (input: MarkRefundPaidInput) => Promise<void>
}) {
  const { t } = useTranslation('orders')
  const [paidOn, setPaidOn] = useState(today())
  const [reference, setReference] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      const ref = reference.trim()
      await onSubmit(ref ? { paid_on: paidOn, reference: ref } : { paid_on: paidOn })
    } catch (err) {
      setError(apiErrorText(err) ?? t('refunds.failed'))
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={t('refunds.dialogTitle')}>
      <div className={backdrop} onClick={() => { if (!saving) onClose() }} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('refunds.dialogTitle')}</h3>
        <p className="text-xs text-ink-3">
          {t('refunds.dialogIntro', { item: refund.item_name })}{' '}
          <Money minor={refund.amount_minor_units} currency={refund.currency_code} className="font-semibold text-ink" />
        </p>
        <div>
          <label htmlFor="refund-paid-on" className={label}>{t('refunds.paidOnLabel')}</label>
          <input id="refund-paid-on" type="date" required max={today()} value={paidOn} onChange={e => setPaidOn(e.target.value)} className={input} />
        </div>
        <div>
          <label htmlFor="refund-reference" className={label}>{t('refunds.referenceLabel')}</label>
          <input id="refund-reference" type="text" maxLength={200} value={reference} onChange={e => setReference(e.target.value)}
            placeholder={t('refunds.referenceHint')} className={input} />
        </div>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} disabled={saving} className={secondary}>{t('refunds.cancel')}</button>
          <button type="submit" disabled={saving || !paidOn} className={primary}>{t('refunds.confirm')}</button>
        </div>
      </form>
    </Dialog>
  )
}

// Asks the reason for "Refund not needed" or "Undo" (required, at most
// 500 characters).
export function RefundReasonDialog({ title, intro, confirmLabel, onClose, onSubmit }: {
  title: string
  intro: string
  confirmLabel: string
  onClose: () => void
  onSubmit: (note: string) => Promise<void>
}) {
  const { t } = useTranslation('orders')
  const [note, setNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!note.trim()) return
    setSaving(true)
    setError('')
    try {
      await onSubmit(note.trim())
    } catch (err) {
      setError(apiErrorText(err) ?? t('refunds.actions.failed'))
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={title}>
      <div className={backdrop} onClick={() => { if (!saving) onClose() }} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        <p className="text-xs text-ink-3">{intro}</p>
        <div>
          <label htmlFor="refund-note" className={label}>{t('refunds.actions.reasonLabel')}</label>
          <textarea id="refund-note" required maxLength={500} rows={3} value={note} onChange={e => setNote(e.target.value)} className={input} />
        </div>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} disabled={saving} className={secondary}>{t('refunds.cancel')}</button>
          <button type="submit" disabled={saving || !note.trim()} className={primary}>{confirmLabel}</button>
        </div>
      </form>
    </Dialog>
  )
}
