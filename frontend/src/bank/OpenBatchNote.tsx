import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'
import { listPayables } from './api'
import type { OpenBatchRef } from './types'

// OpenBatchNote says on a booked purchase invoice that a payment batch not
// paid yet holds it: waiting in a Revolut payment draft to approve there,
// or in a SEPA file. The invoice is paid once the bank shows it.
export function OpenBatchNote({ token, documentId }: { token: string; documentId: string }) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const [batch, setBatch] = useState<OpenBatchRef | null>(null)

  useEffect(() => {
    let live = true
    listPayables(token, [documentId])
      .then(list => { if (live) setBatch(list.find(p => p.document_id === documentId)?.open_batch ?? null) })
      .catch(() => { if (live) setBatch(null) })
    return () => { live = false }
  }, [token, documentId])

  if (!batch) return null
  const date = formatDate(batch.execution_date)
  const text = batch.method === 'revolut_draft'
    ? t(batch.sent ? 'payments.inRevolutDraftNote' : 'payments.notInRevolut', { date })
    : t('payments.inBatchNote', { date })
  return (
    <p role="status" className="text-2xs text-ink-3">
      {text} <Link to="/bank/payments" className="text-accent hover:underline">{t('payments.openPayments')}</Link>
    </p>
  )
}
