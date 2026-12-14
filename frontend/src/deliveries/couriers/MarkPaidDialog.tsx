import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/common/Dialog'
import { apiErrorText } from '../../api/apiErrorText'
import { useMoneyFormat } from '../../format/amountVisibility'
import * as api from '../courierApi'
import type { Payout } from '../courierTypes'

const INPUT = 'w-full px-2.5 py-1.5 rounded-lg bg-surface border border-line text-ink'
const LABEL = 'block text-2xs font-semibold text-ink-3 mb-1'

interface MarkPaidDialogProps {
  token: string
  payout: Payout
  // "YYYY-MM-DD", the paid day it starts with.
  today: string
  // Called once it is paid, with what to tell the user.
  onDone: (message: string) => void
  onClose: () => void
}

// Marks a payment still to pay as paid: the day the money went out, the
// courier's invoice number, a note, and optionally the proof (attached
// right after; a failed proof doesn't undo the payment).
export function MarkPaidDialog({ token, payout, today, onDone, onClose }: MarkPaidDialogProps) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const [paidOn, setPaidOn] = useState(today)
  const [invoice, setInvoice] = useState(payout.invoice_reference)
  const [note, setNote] = useState(payout.note)
  const [proof, setProof] = useState<File | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      await api.markPayoutPaid(token, payout.id, { paid_on: paidOn, invoice_reference: invoice.trim(), note })
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.markPaid.failed'))
      setSaving(false)
      return
    }
    if (proof) {
      try {
        await api.uploadPayoutFile(token, payout.id, proof)
      } catch (err) {
        onDone(t('couriers.markPaid.proofFailed', { reason: apiErrorText(err) ?? t('couriers.payout.uploadFailed') }))
        return
      }
    }
    onDone(t('couriers.markPaid.done'))
  }

  return (
    <Dialog onClose={onClose} dismissible={!saving} label={t('couriers.markPaid.title')}>
      <form onSubmit={submit} className="w-full max-w-md rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3 text-xs">
        <h3 className="text-sm font-semibold text-ink">{t('couriers.markPaid.title')}</h3>
        <p className="text-ink-3">
          {t('couriers.markPaid.body', { courier: payout.courier_name, count: payout.deliveries, total: money(payout.totals.total_minor, payout.currency_code) })}
        </p>
        <label className="block"><span className={LABEL}>{t('couriers.markPaid.paidOn')}</span>
          <input type="date" required value={paidOn} onChange={e => setPaidOn(e.target.value)} className={INPUT} /></label>
        <label className="block"><span className={LABEL}>{t('couriers.markPaid.invoice')}</span>
          <input value={invoice} onChange={e => setInvoice(e.target.value)} maxLength={100} className={INPUT} /></label>
        <label className="block"><span className={LABEL}>{t('couriers.markPaid.note')}</span>
          <textarea value={note} onChange={e => setNote(e.target.value)} maxLength={1000} rows={2} className={INPUT} /></label>
        <label className="block"><span className={LABEL}>{t('couriers.markPaid.proof')}</span>
          <input type="file" accept="application/pdf,image/jpeg,image/png,image/webp" onChange={e => setProof(e.target.files?.[0] ?? null)}
            className="w-full text-ink-3 file:mr-2 file:px-2.5 file:py-1 file:rounded-lg file:border-0 file:bg-fill file:text-ink-2" /></label>
        {error && <p role="alert" className="text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={saving} className="px-3 py-1.5 rounded-lg bg-fill text-ink-2 hover:bg-hover">{t('couriers.markPaid.cancel')}</button>
          <button type="submit" disabled={saving || !paidOn}
            className="px-3 py-1.5 rounded-lg bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
            {t('couriers.markPaid.confirm')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
