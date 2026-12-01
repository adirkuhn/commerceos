import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { WORKFLOWS_PATH, workflowPath } from '../workflows/paths'
import { invoicePayment, previewInvoicePayment } from './api'
import type { DraftInput, InvoicePayment } from './types'

// The payment text at the foot of an invoice's sheet, as its PDF prints it
// (the server fills in its workflow's text), with a way to its workflow.
// A saved invoice is read by invoiceId, again whenever version changes; an
// invoice being made is filled in from draft as typed (a moment after each
// change; null keeps what shows), with the number and reference it would
// be issued with -- marked as final only once it is.
export function PaymentText({ token, invoiceId, version, draft }: {
  token: string
  invoiceId?: string | null
  version?: string
  draft?: DraftInput | null
}) {
  const { t } = useTranslation('workflows')
  const [payment, setPayment] = useState<InvoicePayment | null>(null)
  const typed = draft !== undefined
  const draftKey = draft ? JSON.stringify(draft) : null

  useEffect(() => {
    if (typed || !invoiceId) return
    let live = true
    invoicePayment(token, invoiceId).then(p => { if (live) setPayment(p) }).catch(() => { if (live) setPayment(null) })
    return () => { live = false }
  }, [token, invoiceId, version, typed])

  useEffect(() => {
    if (!draftKey) return
    let live = true
    const timer = setTimeout(() => {
      previewInvoicePayment(token, JSON.parse(draftKey) as DraftInput).then(p => { if (live) setPayment(p) }).catch(() => {})
    }, 300)
    return () => { live = false; clearTimeout(timer) }
  }, [token, draftKey])

  if (!payment?.text || (!typed && !invoiceId)) return null
  return (
    <section aria-label={t('paymentText')} className="border-t border-line pt-4 space-y-1">
      <p data-testid="payment-text" className="text-sm text-ink-2 whitespace-pre-line">{payment.text}</p>
      {payment.provisional && <p className="text-2xs text-ink-4">{t('provisional')}</p>}
      <Link to={payment.workflow_id ? workflowPath(payment.workflow_id) : WORKFLOWS_PATH}
        className="inline-block text-2xs font-medium text-accent hover:underline">
        {t('picker.editIn', { name: payment.workflow_name })}
      </Link>
    </section>
  )
}
