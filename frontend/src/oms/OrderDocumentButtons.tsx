import { useState } from 'react'
import { FileText, Send } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { openPdf } from '../documents/pdf'
import { SendDocumentDialog } from '../documents/SendDocumentDialog'
import { defaultMail, documentMoney } from '../documents/mailText'
import { useCompanyName } from '../documents/useCompanyName'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { salesOrderPdf, sendSalesOrder } from './api'
import type { SalesOrder } from './types'

const button = 'flex items-center gap-1.5 h-8 px-3 whitespace-nowrap rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors'

// On a sales order: its confirmation as a PDF, and sending it by email
// with the PDF attached -- the email filled in the shop's language.
export function OrderDocumentButtons({ token, order }: { token: string; order: SalesOrder }) {
  const { t } = useTranslation('documents')
  const shop = useCompanyName(token)
  const { settings } = useTenantSettings(token)
  const [sending, setSending] = useState(false)
  const [sentTo, setSentTo] = useState('')
  const [error, setError] = useState('')
  const lang = ['en', 'nl', 'pt-BR'].includes(settings?.language ?? '') ? settings!.language : 'en'
  const b = order.billing ?? {}
  const to = b.email ?? ''
  const name = [b.first_name, b.last_name].filter(Boolean).join(' ')

  async function onPdf() {
    setError('')
    try {
      await openPdf(() => salesOrderPdf(token, order.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('pdf.failed'))
    }
  }

  return (
    <>
      {sending && (
        <SendDocumentDialog
          initial={{ to, ...defaultMail('order', lang, {
            number: order.number || order.external_order_id, shop, name, total: documentMoney(order.total_minor_units, order.currency_code, lang),
          }) }}
          onSend={v => sendSalesOrder(token, order.id, v)}
          onClose={() => setSending(false)} onSent={() => { setSentTo(to); setSending(false) }} />
      )}
      {sentTo && <span role="status" className="text-xs text-ink-3">{t('send.sent', { to: sentTo })}</span>}
      {error && <span role="alert" className="text-xs text-danger">{error}</span>}
      <button type="button" onClick={onPdf} className={button} title={t('pdf.orderTitle')}>
        <FileText size={13} /> {t('pdf.open')}
      </button>
      <button type="button" onClick={() => setSending(true)} className={button}>
        <Send size={13} /> {t('send.button')}
      </button>
    </>
  )
}
