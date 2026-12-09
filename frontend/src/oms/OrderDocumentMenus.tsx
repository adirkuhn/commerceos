import { useState } from 'react'
import { Ban, Download, FileText, Mail, MailCheck, MoreHorizontal, Printer, Receipt, Send } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { MenuButton, type MenuItem } from '../components/common/MenuButton'
import { useConfirm } from '../components/common/useConfirm'
import { openPdf } from '../documents/pdf'
import { DocumentSendForm, type DocumentSendMethod } from '../documents/DocumentSendForm'
import { DocumentSends } from '../documents/DocumentSends'
import { useOrderInvoice } from '../invoices/OrderInvoiceButton'
import { cancelSalesOrderSend, listSalesOrderSends, salesOrderEmail, salesOrderPdf, sendSalesOrder } from './api'
import type { SalesOrder } from './types'

// The sales order's Send (email the confirmation, or mark it sent),
// Download (its PDF) and More (make or open its invoice, print the picking
// list, cancel the order) menus. onSent: a send was recorded.
export function OrderDocumentMenus({ token, order, onPickingList, onCancel, onSent }: {
  token: string
  order: SalesOrder
  onPickingList: () => void
  // Cancels the order (its status); absent once it cannot be.
  onCancel?: () => Promise<void>
  onSent?: () => void
}) {
  const { t } = useTranslation('orders')
  const { confirm, confirmDialog } = useConfirm()
  const [sending, setSending] = useState<DocumentSendMethod | null>(null)
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  const inv = useOrderInvoice(order.id)
  const number = order.number || order.external_order_id

  async function onPdf() {
    setError('')
    try {
      await openPdf(() => salesOrderPdf(token, order.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('menu.pdfFailed'))
    }
  }

  async function cancel() {
    if (!onCancel) return
    const ok = await confirm({ title: t('menu.cancelTitle', { number }), message: t('menu.cancelMessage'), confirmLabel: t('menu.cancelOrder'), destructive: true })
    if (!ok) return
    try {
      await onCancel()
    } catch (e) {
      setError(apiErrorText(e) ?? t('detail.failedUpdateStatus'))
    }
  }

  const start = (m: DocumentSendMethod) => { setNote(''); setSending(m) }
  const sendItems: MenuItem[] = [
    { label: t('menu.email'), hint: t('menu.emailHint'), icon: <Mail size={13} />, onSelect: () => start('email') },
    { label: t('menu.markSent'), hint: t('menu.markSentHint'), icon: <MailCheck size={13} />, onSelect: () => start('manual') },
  ]
  const downloadItems: MenuItem[] = [
    { label: t('menu.pdf'), icon: <FileText size={13} />, onSelect: () => { onPdf() } },
  ]
  const moreItems: MenuItem[] = [
    ...(inv.invoice === null ? [{ label: t('menu.invoice'), icon: <Receipt size={13} />, disabled: inv.busy, onSelect: () => { inv.create() } }] : []),
    { label: t('menu.pickingList'), icon: <Printer size={13} />, onSelect: onPickingList },
    ...(onCancel ? [{ label: t('menu.cancelOrder'), icon: <Ban size={13} />, onSelect: () => { cancel() } }] : []),
  ]

  return (
    <>
      {confirmDialog}
      {sending && (
        <DocumentSendForm title={t('send.title', { number })} method={sending} initialTo={order.billing?.email ? [order.billing.email] : []}
          manualText={t('send.manualText')} failedText={t('send.failed')}
          load={() => salesOrderEmail(token, order.id)}
          onSubmit={async req => {
            const s = await sendSalesOrder(token, order.id, req)
            setSending(null)
            setNote(s.waiting ? t('menu.planned') : s.method === 'manual' ? t('menu.marked') : t('menu.sent'))
            onSent?.()
          }}
          onClose={() => setSending(null)} />
      )}
      {note && <span role="status" className="text-xs text-ink-3">{note}</span>}
      {(error || inv.error) && <span role="alert" className="text-xs text-danger">{error || inv.error}</span>}
      <MenuButton label={t('menu.send')} icon={<Send size={13} />} items={sendItems} />
      <MenuButton label={t('menu.download')} icon={<Download size={13} />} items={downloadItems} />
      <MenuButton label={t('menu.more')} icon={<MoreHorizontal size={13} />} items={moreItems} />
    </>
  )
}

// How the order confirmation went (or will go) to the customer.
export function OrderSends({ token, orderId, version }: { token: string; orderId: string; version?: string }) {
  return (
    <DocumentSends testId="order-sends" version={`${orderId}/${version ?? ''}`}
      list={() => listSalesOrderSends(token, orderId)} cancel={id => cancelSalesOrderSend(token, orderId, id)} />
  )
}
