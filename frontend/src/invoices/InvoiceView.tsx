import { DocumentExchangeRate } from '../fx/DocumentExchangeRate'
import { useShopCurrency } from '../fx/hooks/useShopCurrency'
import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft, Download, FileCode, FileText, MoreHorizontal, Paperclip, Pencil, ReceiptText, Send, ShoppingBag, CheckCheck } from 'lucide-react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatRate } from '../bookkeeping/format'
import { creditInvoice, externalOriginal, invoicePdf, invoiceUbl, setInvoiceLayout, setInvoiceWorkflow } from './api'
import { WorkflowSelect } from '../workflows/WorkflowSelect'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { SenderPicker } from '../senders/SenderPicker'
import { CustomFieldsPanel } from '../customfields/CustomFieldsPanel'
import { setInvoiceSender } from '../senders/api'
import { openPdf, saveFile } from '../documents/pdf'
import { defaultMail, documentMoney } from '../documents/mailText'
import { MenuButton, type MenuItem } from '../components/common/MenuButton'
import { SendInvoiceForm } from './SendInvoiceForm'
import { InvoiceSends } from './InvoiceSends'
import { useCompanyName } from '../documents/useCompanyName'
import { formatQuantity } from './numbers'
import { InvoicePayments } from './InvoicePayments'
import { CreditNoteRefunds } from './CreditNoteRefunds'
import { BookedAs } from '../journal/BookedAs'
import { InvoiceTotals } from './InvoiceTotals'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetCaption, SheetHead } from '../documents/DocumentSheet'
import { SenderBlock } from '../documents/DocumentBlocks'
import { StatusBadge } from './StatusBadge'
import { ReopenButton } from './ReopenButton'
import { PaymentText } from './PaymentText'
import { OrderPaymentNotice } from './OrderPaymentNotice'
import { InvoiceReminders } from './InvoiceReminders'
import type { Invoice, SendMethod } from './types'
import { EntityLink } from '../entities/EntityLink'
import { EntityHoverCard } from '../entities/EntityHoverCard'

const DAY = 24 * 60 * 60 * 1000
// Description, quantity, unit price, VAT, amount; on a phone the
// description takes its own row.
const viewGrid = 'grid grid-cols-4 sm:grid-cols-[minmax(0,1fr)_5rem_7rem_4rem_7rem] gap-x-3 gap-y-0.5 items-baseline'

// An issued invoice or credit note: fixed, shown as it was sent, with its
// payments; an invoice can be credited while something is left to credit.
export function InvoiceView({ token, invoice, onChange, onOpen, onClose }: {
  token: string
  invoice: Invoice
  onChange: (inv: Invoice) => void
  onOpen: (id: string) => void
  onClose: () => void
}) {
  const { t, i18n } = useTranslation(['invoices', 'documents', 'senders', 'workflows'])
  const { formatDate } = useDateFormat()
  const [crediting, setCrediting] = useState(false)
  const [sending, setSending] = useState<SendMethod | null>(null)
  const [sentNote, setSentNote] = useState('')
  const [sendsVersion, setSendsVersion] = useState(0)
  const navigate = useNavigate()
  // ?send=email|manual: a draft was just issued to be sent; its send form
  // opens once, and the address forgets it.
  const [params, setParams] = useSearchParams()
  const sendParam = params.get('send')
  useEffect(() => {
    if (sendParam !== 'email' && sendParam !== 'manual') return
    setSending(sendParam)
    setParams(p => { p.delete('send'); return p }, { replace: true })
  }, [sendParam, setParams])
  const shop = useCompanyName(token)
  const shopCurrency = useShopCurrency(token, invoice.exchange_rate != null)
  const [error, setError] = useState('')
  const b = invoice.bill_to
  const isCreditNote = invoice.credits_invoice_id !== null
  // Made elsewhere: its own paper is the original; it is not printed or
  // sent here, but paid and credited here like the shop's own.
  const external = invoice.external
  const credited = invoice.credit_notes.length > 0
  const editable = external && invoice.payments.length === 0 && !credited
  const creditable = !isCreditNote && invoice.totals.gross_minor + (invoice.settlement?.credited_minor ?? 0) > 0

  const onCredit = async () => {
    setCrediting(true)
    setError('')
    try {
      onOpen((await creditInvoice(token, invoice.id)).id)
    } catch (e) {
      setError(apiErrorText(e) ?? t('view.creditFailed'))
    } finally {
      setCrediting(false)
    }
  }
  const onPdf = async () => {
    setError('')
    try {
      await openPdf(() => invoicePdf(token, invoice.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('documents:pdf.failed'))
    }
  }
  const onOriginal = async () => {
    setError('')
    try {
      await openPdf(() => externalOriginal(token, invoice.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('external.openFailed'))
    }
  }
  const onUbl = async () => {
    setError('')
    try {
      await saveFile(() => invoiceUbl(token, invoice.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('menu.ublFailed'))
    }
  }
  // A credit note goes with its own words; an invoice with its workflow's email.
  const creditNoteMail = isCreditNote
    ? defaultMail('creditNote', invoice.language, {
        number: invoice.number, shop, name: b.attention || b.name, total: documentMoney(invoice.totals.gross_minor, invoice.currency, invoice.language),
      })
    : undefined

  const sendItems: MenuItem[] = external ? [] : [
    { label: t('menu.email'), hint: t('menu.emailHint'), icon: <Send size={13} />, onSelect: () => setSending('email') },
    { label: t('menu.markSent'), hint: t('menu.markSentHint'), icon: <CheckCheck size={13} />, onSelect: () => setSending('manual') },
  ]
  const downloadItems: MenuItem[] = external
    ? (invoice.file_name ? [{ label: t('external.open'), icon: <Paperclip size={13} />, onSelect: onOriginal }] : [])
    : [
        { label: t('menu.pdf'), icon: <FileText size={13} />, onSelect: onPdf },
        { label: t('menu.ubl'), hint: t('menu.ublHint'), icon: <FileCode size={13} />, onSelect: onUbl },
      ]
  const moreItems: MenuItem[] = [
    ...(creditable ? [{ label: crediting ? t('view.crediting') : t('view.creditInvoice'), icon: <ReceiptText size={13} />, onSelect: onCredit, disabled: crediting }] : []),
    ...(editable ? [{ label: t('external.edit'), icon: <Pencil size={13} />, onSelect: () => navigate(`/invoices/external/${encodeURIComponent(invoice.id)}`) }] : []),
    ...(invoice.sales_order_id ? [{ label: t('menu.order'), icon: <ShoppingBag size={13} />, onSelect: () => navigate(`/sales-orders/${invoice.sales_order_id}`) }] : []),
  ]

  const overdueDays = invoice.overdue && invoice.due_date
    ? Math.floor((Date.now() - new Date(`${invoice.due_date}T00:00:00Z`).getTime()) / DAY)
    : 0

  return (
    <div className="flex flex-col h-full">
      {sending && (
        <SendInvoiceForm token={token} invoice={invoice} method={sending} fallback={creditNoteMail}
          onClose={() => setSending(null)}
          onSent={s => {
            setSending(null)
            setSendsVersion(v => v + 1)
            setSentNote(s.waiting ? t('send.planned') : s.method === 'manual' ? t('send.marked') : t('send.sent'))
          }} />
      )}
      <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('editor.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight flex items-center gap-2">
            {external ? t('external.editTitle', { number: invoice.number })
              : isCreditNote ? t('view.creditNoteNumber', { number: invoice.number }) : t('view.number', { number: invoice.number })}
            <StatusBadge invoice={invoice} />
          </h1>
          {overdueDays > 0 && <p className="text-xs text-danger mt-1">{t('view.overdueBy', { count: overdueDays })}</p>}
          {invoice.recurring_invoice_id && (
            <EntityLink type="recurring-invoice" id={invoice.recurring_invoice_id} className="text-xs text-accent hover:underline">
              {t('recurring.madeBy')}
            </EntityLink>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {sentNote && <span role="status" className="text-xs text-ink-3">{sentNote}</span>}
          {!external && <ReopenButton token={token} invoice={invoice} onReopened={onChange} onError={setError} />}
          {sendItems.length > 0 && <MenuButton primary label={t('menu.send')} icon={<Send size={13} />} items={sendItems} />}
          <MenuButton label={t('menu.download')} icon={<Download size={13} />} items={downloadItems} />
          <MenuButton label={t('menu.more')} icon={<MoreHorizontal size={13} />} items={moreItems} />
        </div>
      </div>
      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
            {external && !editable && <p className="rounded-lg bg-sunken px-3 py-2 text-xs text-ink-3">{t(invoice.payments.length > 0 ? 'external.lockedByPayments' : 'external.lockedByCredit')}</p>}
            <CreditNoteRefunds invoice={invoice} />
            <DocumentExchangeRate shopCurrency={shopCurrency} currency={invoice.currency} rate={invoice.exchange_rate ?? null}
              grossInShop={invoice.gross_in_shop_currency ?? null} action="issued" />
          </>}
          sheet={
            <Sheet label={isCreditNote ? t('status.creditNote') : t('editor.sheet')}>
              <SheetHead
                title={external ? t('external.editTitle', { number: invoice.number })
                  : `${isCreditNote ? t('documents:kind.creditNote') : t('documents:kind.invoice')} ${invoice.number}`}
                sender={external ? undefined : <SenderBlock token={token} />}
                recipient={
                  <address className="not-italic text-sm text-ink-2 leading-relaxed">
                    <SheetCaption>{t('editor.billTo')}</SheetCaption>
                    <span className="block font-medium text-ink"><EntityHoverCard type="customer" id={invoice.customer_id}>{b.name}</EntityHoverCard></span>
                    {b.attention && <span className="block">{b.attention}</span>}
                    {b.address_1 && <span className="block">{b.address_1}</span>}
                    {b.address_2 && <span className="block">{b.address_2}</span>}
                    {(b.postcode || b.city) && <span className="block">{[b.postcode, b.city].filter(Boolean).join(' ')}</span>}
                    {b.country && <span className="block">{b.country}</span>}
                    {b.vat_number && <span className="block text-ink-3">{b.vat_number}</span>}
                  </address>
                }
                meta={<>
                  <MetaRow label={t('view.issued')}><span className="inline-block py-1 text-ink">{invoice.issue_date && formatDate(invoice.issue_date)}</span></MetaRow>
                  {isCreditNote
                    ? <MetaRow label={t('view.credits')}>
                        <EntityLink type="invoice" id={invoice.credits_invoice_id ?? ''} className="inline-block py-1 font-mono text-accent hover:underline">{invoice.credits_invoice_number}</EntityLink>
                      </MetaRow>
                    : <MetaRow label={t('view.due')}>
                        <span className={clsx('inline-block py-1', invoice.overdue ? 'text-danger' : 'text-ink')}>{invoice.due_date && formatDate(invoice.due_date)}</span>
                      </MetaRow>}
                  {invoice.reference && <MetaRow label={t('view.reference')}><span className="inline-block py-1 text-ink">{invoice.reference}</span></MetaRow>}
                  {invoice.sales_order_id && (
                    <MetaRow label={t('view.order')}>
                      <EntityLink type="order" id={invoice.sales_order_id} className="inline-block py-1 text-accent hover:underline">{invoice.reference || t('view.order')}</EntityLink>
                    </MetaRow>
                  )}
                </>}
              />
              <div>
                <div aria-hidden className={clsx(viewGrid, 'hidden sm:grid pb-2 border-b-2 border-ink text-2xs font-semibold text-ink')}>
                  <span>{t('editor.description')}</span>
                  <span className="text-right">{t('editor.quantity')}</span>
                  <span className="text-right">{t('editor.unitPrice')}</span>
                  <span className="text-right">{t('editor.vat')}</span>
                  <span className="text-right">{t('editor.amount')}</span>
                </div>
                {invoice.lines.map(l => (
                  <div key={l.id} className={clsx(viewGrid, 'py-2 border-b border-line/60 text-sm')}>
                    <p className="col-span-4 sm:col-span-1 text-ink whitespace-pre-line">{l.description}</p>
                    <p className="text-right tabular-nums text-ink-2">{formatQuantity(l.quantity_milli, i18n.language)} ×</p>
                    <p className="text-right tabular-nums text-ink-2"><Money minor={l.unit_price ? Number(l.unit_price) * 100 : l.unit_price_minor} maxDecimals={4} currency={invoice.currency} /></p>
                    <p className="text-right tabular-nums text-ink-3">{formatRate(l.vat_rate_basis_points, i18n.language)}</p>
                    <p className="text-right tabular-nums text-ink"><Money minor={l.amount_minor} currency={invoice.currency} /></p>
                  </div>
                ))}
              </div>
              <InvoiceTotals totals={invoice.totals} currency={invoice.currency} />
              {invoice.notes && <p className="text-sm text-ink-2 whitespace-pre-line border-t border-line pt-4">{invoice.notes}</p>}
              {!external && !isCreditNote && <PaymentText token={token} invoiceId={invoice.id} version={invoice.updated_at} />}
            </Sheet>
          }
          rail={<>
            <BookedAs token={token} sourceType="sales_invoice" sourceId={invoice.id} currency={invoice.currency} date={invoice.issue_date} version={invoice.updated_at} />
            {!external && invoice.status === 'issued' && <RailSection title={t('workflows:picker.label')}>
              <label htmlFor="invoice-workflow" className="sr-only">{t('workflows:picker.label')}</label>
              <WorkflowSelect token={token} id="invoice-workflow" value={invoice.workflow_id ?? null} describedBy="invoice-workflow-help"
                onChange={async id => {
                  setError('')
                  try {
                    onChange(await setInvoiceWorkflow(token, invoice.id, id))
                  } catch (e) {
                    setError(apiErrorText(e) ?? t('workflows:picker.issuedFailed'))
                  }
                }}
                className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
              <p id="invoice-workflow-help" className="text-2xs text-ink-4">{t('workflows:picker.issuedHelp')}</p>
            </RailSection>}
            {!external && <RailSection title={t('documents:layoutSection')}>
              <LayoutPicker token={token} kind="invoice" value={invoice.layout_id} id="invoice-layout"
                onChange={async id => {
                  setError('')
                  try {
                    onChange(await setInvoiceLayout(token, invoice.id, id))
                  } catch (e) {
                    setError(apiErrorText(e) ?? t('documents:layoutFailed'))
                  }
                }} />
            </RailSection>}
            {!external && <RailSection title={t('senders:picker.label')}>
              <SenderPicker token={token} id="invoice-sender" value={invoice.sender_identity_id ?? null}
                emptyLabel={t('senders:picker.company')} fixed={invoice.status === 'issued'}
                onSave={async id => { onChange(await setInvoiceSender(token, invoice.id, id) as Invoice) }} />
            </RailSection>}
            {!external && <CustomFieldsPanel token={token} entity="invoice" entityId={invoice.id} fixed={invoice.status === 'issued'} rail />}
            {!external && !isCreditNote && invoice.status === 'issued' && invoice.sales_order_id &&
              <OrderPaymentNotice token={token} invoice={invoice} onChange={onChange} />}
            {invoice.settlement && <InvoicePayments token={token} invoice={invoice} settlement={invoice.settlement} onChange={onChange} />}
            {!external && <InvoiceSends token={token} invoiceId={invoice.id} version={`${invoice.updated_at}/${sendsVersion}`} />}
            {!external && !isCreditNote && <InvoiceReminders token={token} invoice={invoice} />}
          </>}
        />
      </div>
    </div>
  )
}
