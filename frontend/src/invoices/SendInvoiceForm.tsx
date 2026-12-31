import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { TEMPLATES_PATH } from '../messagecenter/messageCenterPaths'
import { DocumentSendForm } from '../documents/DocumentSendForm'
import { PLACEHOLDERS } from '../workflows/types'
import { invoiceEmail, sendInvoice } from './api'
import type { Invoice, InvoiceSend, SendMethod } from './types'

export { fillPlaceholders } from '../documents/DocumentSendForm'

// Sending an issued invoice: by email (now or at a time picked, its UBL
// file along when asked), or marking it as sent when the shop sent it
// itself. Peppol is shown but not available yet. The email starts as the
// Message Center's template for it (#409), or its workflow's own text, in
// the invoice's language; its placeholders are filled in when it goes
// out, and the preview shows it as the customer would get it.
export function SendInvoiceForm({ token, invoice, method = 'email', onClose, onSent }: {
  token: string
  invoice: Invoice
  method?: SendMethod
  onClose: () => void
  onSent: (s: InvoiceSend) => void
}) {
  const { t } = useTranslation('invoices')
  const [ubl, setUbl] = useState(false)
  const [fromTemplate, setFromTemplate] = useState(false)
  const isCreditNote = invoice.credits_invoice_id !== null
  const title = t(isCreditNote ? 'send.titleCreditNote' : 'send.title', { number: invoice.number })

  return (
    <DocumentSendForm title={title} initialTo={invoice.bill_to.email ? [invoice.bill_to.email] : []} method={method}
      peppol placeholders={PLACEHOLDERS} manualText={t('send.manualText')} failedText={t('send.failed')}
      load={async () => {
        const e = await invoiceEmail(token, invoice.id)
        setFromTemplate(!!e.template_key)
        return e
      }}
      emailExtra={<>
        {fromTemplate && (
          <p className="text-2xs text-ink-4">
            {t('send.fromTemplate')}{' '}
            <Link to={TEMPLATES_PATH} className="text-accent hover:underline">{t('send.editTemplate')}</Link>
          </p>
        )}
        <label className="flex items-start gap-2 text-xs text-ink-2">
          <input type="checkbox" role="switch" checked={ubl} onChange={e => setUbl(e.target.checked)} aria-describedby="send-ubl-help" className="mt-0.5" />
          <span>{t('send.ubl')}</span>
        </label>
        <p id="send-ubl-help" className="-mt-2 ml-5 text-2xs text-ink-4">{t('send.ublHelp')}</p>
      </>}
      onSubmit={async req => onSent(await sendInvoice(token, invoice.id, req.method === 'manual' ? req : { ...req, attach_ubl: ubl }))}
      onClose={onClose} />
  )
}
