import { useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft, FileText, Paperclip, Pencil, Send } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatRate } from '../bookkeeping/format'
import { creditInvoice, externalOriginal, invoicePdf, sendInvoice, setInvoiceLayout } from './api'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { openPdf } from '../documents/pdf'
import { SendDocumentDialog } from '../documents/SendDocumentDialog'
import { defaultMail, documentDate, documentMoney } from '../documents/mailText'
import { useCompanyName } from '../documents/useCompanyName'
import { formatQuantity } from './numbers'
import { InvoicePayments } from './InvoicePayments'
import { InvoiceTotals } from './InvoiceTotals'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetCaption, SheetHead } from '../documents/DocumentSheet'
import { SenderBlock } from '../documents/DocumentBlocks'
import { StatusBadge } from './StatusBadge'
import { PaymentText } from './PaymentText'
import { InvoiceReminders } from './InvoiceReminders'
import type { Invoice } from './types'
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
  const { t, i18n } = useTranslation(['invoices', 'documents'])
  const { formatDate } = useDateFormat()
  const [crediting, setCrediting] = useState(false)
  const [sending, setSending] = useState(false)
  const [sentTo, setSentTo] = useState('')
  const shop = useCompanyName(token)
  const [error, setError] = useState('')
  const b = invoice.bill_to
  const isCreditNote = invoice.credits_invoice_id !== null
  // Made elsewhere: its own paper is the original; only payments happen here.
  const external = invoice.external
  const editable = external && invoice.payments.length === 0
  const creditable = !external && !isCreditNote && invoice.totals.gross_minor + (invoice.settlement?.credited_minor ?? 0) > 0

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
  const mail = () => defaultMail(isCreditNote ? 'creditNote' : 'invoice', invoice.language, {
    number: invoice.number, shop, name: b.attention || b.name, total: documentMoney(invoice.totals.gross_minor, invoice.currency, invoice.language),
    due: invoice.due_date && !isCreditNote ? documentDate(invoice.due_date) : undefined,
  })

  const overdueDays = invoice.overdue && invoice.due_date
    ? Math.floor((Date.now() - new Date(`${invoice.due_date}T00:00:00Z`).getTime()) / DAY)
    : 0

  return (
    <div className="flex flex-col h-full">
      {sending && (
        <SendDocumentDialog initial={{ to: b.email, ...mail() }}
          onSend={v => sendInvoice(token, invoice.id, v)}
          onClose={() => setSending(false)} onSent={() => { setSentTo(b.email); setSending(false) }} />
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
            <Link to={`/invoices/recurring/${encodeURIComponent(invoice.recurring_invoice_id)}`} className="text-xs text-accent hover:underline">
              {t('recurring.madeBy')}
            </Link>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {sentTo && <span role="status" className="text-xs text-ink-3">{t('documents:send.sent', { to: sentTo })}</span>}
          {external && invoice.file_name && (
            <button type="button" onClick={onOriginal}
              className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
              <Paperclip size={13} /> {t('external.open')}
            </button>
          )}
          {editable && (
            <Link to={`/invoices/external/${encodeURIComponent(invoice.id)}`}
              className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
              <Pencil size={13} /> {t('external.edit')}
            </Link>
          )}
          {!external && <>
          <button type="button" onClick={onPdf}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
            <FileText size={13} /> {t('documents:pdf.open')}
          </button>
          <button type="button" onClick={() => setSending(true)}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
            <Send size={13} /> {t('documents:send.button')}
          </button>
          </>}
          {creditable && (
            <button type="button" onClick={onCredit} disabled={crediting}
              className="px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-50">
              {crediting ? t('view.crediting') : t('view.creditInvoice')}
            </button>
          )}
        </div>
      </div>
      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
            {external && !editable && <p className="rounded-lg bg-sunken px-3 py-2 text-xs text-ink-3">{t('external.lockedByPayments')}</p>}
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
                    <p className="text-right tabular-nums text-ink-2"><Money minor={l.unit_price_minor} currency={invoice.currency} /></p>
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
            {invoice.settlement && <InvoicePayments token={token} invoice={invoice} settlement={invoice.settlement} onChange={onChange} />}
            {!external && !isCreditNote && <InvoiceReminders token={token} invoice={invoice} />}
          </>}
        />
      </div>
    </div>
  )
}
