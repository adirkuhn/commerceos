import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { WORKFLOWS_PATH, workflowPath } from '../workflows/paths'
import { invoicePayment } from './api'
import type { InvoicePayment } from './types'

// The payment text at the foot of an invoice's sheet, as its PDF prints it
// (the server fills in its workflow's text), with a way to its workflow.
// version is read again whenever it changes (e.g. after a save).
export function PaymentText({ token, invoiceId, version }: { token: string; invoiceId: string | null | undefined; version?: string }) {
  const { t } = useTranslation('workflows')
  const [payment, setPayment] = useState<InvoicePayment | null>(null)

  useEffect(() => {
    if (!invoiceId) return
    let live = true
    invoicePayment(token, invoiceId).then(p => { if (live) setPayment(p) }).catch(() => { if (live) setPayment(null) })
    return () => { live = false }
  }, [token, invoiceId, version])

  if (!invoiceId || !payment?.text) return null
  return (
    <section aria-label={t('paymentText')} className="border-t border-line pt-4 space-y-1">
      <p data-testid="payment-text" className="text-sm text-ink-2 whitespace-pre-line">{payment.text}</p>
      <Link to={payment.workflow_id ? workflowPath(payment.workflow_id) : WORKFLOWS_PATH}
        className="inline-block text-2xs font-medium text-accent hover:underline">
        {t('picker.editIn', { name: payment.workflow_name })}
      </Link>
    </section>
  )
}
