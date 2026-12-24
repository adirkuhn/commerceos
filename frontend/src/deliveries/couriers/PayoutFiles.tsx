import { useState, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { FileText, Paperclip, Trash2 } from 'lucide-react'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import { openFileLink } from '../../documents/pdf'
import * as api from '../courierApi'
import type { PayoutFile } from '../courierTypes'

interface PayoutFilesProps {
  token: string
  payoutId: string
  files: PayoutFile[]
  // An owner or admin, on a payment that isn't voided.
  canEdit: boolean
  onChange: () => void
}

const kb = (bytes: number) => `${Math.max(1, Math.round(bytes / 1024))} KB`

// The payment's proofs of payment (PDF or picture): open one, attach
// another, remove one.
export function PayoutFiles({ token, payoutId, files, canEdit, onChange }: PayoutFilesProps) {
  const { t } = useTranslation('deliveries')
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  async function upload(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setUploading(true)
    setError('')
    try {
      await api.uploadPayoutFile(token, payoutId, file)
      onChange()
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.payout.uploadFailed'))
    } finally {
      setUploading(false)
    }
  }

  // The file is private: it opens in a tab by a short-lived file link.
  async function open(f: PayoutFile) {
    setError('')
    try {
      await openFileLink(token, `/deliveries/payouts/${payoutId}/files/${f.id}`, f.file_name)
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.payout.openFailed'))
    }
  }

  async function remove(f: PayoutFile) {
    if (!await confirm({ title: t('couriers.payout.removeConfirm'), confirmLabel: t('couriers.payout.remove'), destructive: true })) return
    setError('')
    try {
      await api.removePayoutFile(token, payoutId, f.id)
      onChange()
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.payout.removeFailed'))
    }
  }

  return (
    <section className="rounded-xl border border-line bg-raised text-xs print:hidden">
      <div className="flex items-center gap-2 px-4 py-3 border-b border-line">
        <h2 className="caps-label-widest text-2xs font-bold text-ink">{t('couriers.payout.filesTitle')}</h2>
        {canEdit && (
          <label className="ml-auto inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-line bg-surface font-semibold text-ink-2 hover:bg-hover cursor-pointer focus-within:ring-2 focus-within:ring-accent">
            <Paperclip size={12} />
            <span>{uploading ? t('couriers.payout.uploading') : t('couriers.payout.upload')}</span>
            <input type="file" aria-label={t('couriers.payout.upload')} accept="application/pdf,image/jpeg,image/png,image/webp"
              disabled={uploading} onChange={upload} className="sr-only" />
          </label>
        )}
      </div>
      {error && <p role="alert" className="mx-4 mt-3 text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
      {files.length === 0
        ? <p className="px-4 py-5 text-ink-4">{t('couriers.payout.filesEmpty')}</p>
        : (
          <ul className="divide-y divide-line">
            {files.map(f => (
              <li key={f.id} className="flex items-center gap-3 px-4 py-2">
                <FileText size={14} className="text-ink-4 shrink-0" />
                <button type="button" onClick={() => open(f)} className="text-accent hover:underline truncate text-left">{f.file_name}</button>
                <span className="text-ink-4 tabular-nums">{kb(f.size_bytes)}</span>
                <span className="ml-auto text-ink-4 tabular-nums">{formatDateTime(f.uploaded_at)}</span>
                {canEdit && (
                  <button type="button" aria-label={t('couriers.payout.removeFile', { name: f.file_name })} onClick={() => remove(f)}
                    className="p-1 rounded text-ink-4 hover:text-danger hover:bg-danger/10"><Trash2 size={13} /></button>
                )}
              </li>
            ))}
          </ul>
        )}
      {confirmDialog}
    </section>
  )
}
