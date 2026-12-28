import { DocumentExchangeRate, ExchangeRateMissing, isRateMissing } from '../fx/DocumentExchangeRate'
import { useRevenueAccounts } from '../documents/lines/useRevenueAccounts'
import { useEffect, useMemo, useRef, useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft, CheckCheck, Download, FileCode, FileText, MoreHorizontal, Send, ShoppingBag, Trash2 } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { MenuButton, type MenuItem } from '../components/common/MenuButton'
import { useTranslation } from 'react-i18next'
import { EntityLink } from '../entities/EntityLink'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { CustomerPicker } from '../customers/CustomerPicker'
import { listVatCodes } from '../bookkeeping/api'
import { useVatCodesVersion } from '../bookkeeping/vatCodesVersion'
import type { VatCode } from '../bookkeeping/types'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { createInvoice, deleteInvoice, invoicePdf, issueInvoice, setInvoiceExchangeRate, updateInvoice } from './api'
import { openPdf } from '../documents/pdf'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { SenderPicker } from '../senders/SenderPicker'
import { CustomFieldsPanel } from '../customfields/CustomFieldsPanel'
import { setInvoiceSender } from '../senders/api'
import { draftFrom, isCopied, toInput, withPricesIncludingVAT, type DraftErrors, type DraftState } from './draft'
import { InvoiceLinesEditor } from './InvoiceLinesEditor'
import { AddressBlock, SenderBlock, SummaryBlock } from '../documents/DocumentBlocks'
import { billingLines, useCustomerBilling } from '../documents/useCustomerBilling'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetCaption, SheetHead, paperInput } from '../documents/DocumentSheet'
import { parseMinor, parseQuantity, totals } from './numbers'
import { useAutosave } from '../documents/useAutosave'
import { SaveStatus } from '../documents/SaveStatus'
import { WorkflowSelect } from '../workflows/WorkflowSelect'
import { PaymentText } from './PaymentText'
import { CreditNoteRefunds } from './CreditNoteRefunds'
import type { BillTo, Invoice, InvoiceLanguage, SendMethod } from './types'
import { showApiError } from '../components/common/errorToast'

const LANGUAGES: InvoiceLanguage[] = ['en', 'nl', 'pt-BR']

// A draft invoice, edited on its sheet as it will be sent: who it is for,
// its dates, term, reference and language, the lines and totals (and
// whether prices include VAT), and the notes. Every change is saved as it
// is made; issuing saves what is left, then numbers and fixes it.
export function InvoiceEditor({ token, invoice, onSaved, onIssued, onDeleted, onClose }: {
  token: string
  invoice: Invoice | null
  onSaved: (inv: Invoice) => void
  // send: the draft was issued to be sent; the issued page opens that
  // send form.
  onIssued: (inv: Invoice, send?: SendMethod) => void
  onDeleted: () => void
  onClose: () => void
}) {
  const navigate = useNavigate()
  const { t, i18n } = useTranslation(['invoices', 'common', 'documents', 'workflows', 'senders'])
  const { confirm, confirmDialog } = useConfirm()
  const { settings } = useTenantSettings(token)
  const [draft, setDraft] = useState<DraftState>(() => draftFrom(invoice, i18n.language))
  // The draft as loaded: opening it is not a change.
  const [baseline] = useState(() => JSON.stringify(toInput(draftFrom(invoice, i18n.language)).input))
  const [vatCodes, setVatCodes] = useState<VatCode[]>([])
  const revenue = useRevenueAccounts(token)
  const [busy, setBusy] = useState<'issue' | 'delete' | 'pdf' | null>(null)
  const [error, setError] = useState('')
  const [rateMissing, setRateMissing] = useState(false)
  const currency = invoice?.currency || settings?.default_currency || 'EUR'
  // A credit note is addressed as the invoice it credits; only its lines
  // and details change.
  const isCreditNote = !!invoice?.credits_invoice_id
  // Reopened from issued (#281): it keeps its number and issue date, and
  // is issued again under them; it is never deleted.
  const numberKept = invoice?.status === 'draft' && !!invoice.number
  const customerFull = useCustomerBilling(token, draft.customer?.id ?? null)

  const vatVersion = useVatCodesVersion()
  useEffect(() => {
    let live = true
    listVatCodes(token).then(codes => { if (live) setVatCodes(codes.filter(c => c.kind === 'sales' && c.active)) }).catch(showApiError)
    return () => { live = false }
  }, [token, vatVersion])

  const rates = useMemo(() => new Map(vatCodes.map(c => [c.id, c.rate_basis_points])), [vatCodes])
  const live = useMemo(() => totals(draft.lines.flatMap(l => {
    // A line copied from an order counts as it was charged.
    if (isCopied(l)) return [{ quantity_milli: 0, unit_price_minor: 0, vat_rate_basis_points: l.copied.rate, net_minor: l.copied.net, vat_minor: l.copied.vat }]
    const q = parseQuantity(l.quantity)
    const p = l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
    return q === null || p === null ? [] : [{ quantity_milli: q, unit_price_minor: p, vat_rate_basis_points: rates.get(l.vatCodeId ?? '') ?? 0 }]
  }), draft.pricesIncludeTax), [draft.lines, draft.pricesIncludeTax, rates])

  const set = <K extends keyof DraftState>(key: K, value: DraftState[K]) => setDraft(d => ({ ...d, [key]: value }))
  const setBillTo = (key: keyof BillTo, value: string) => set('billTo', { ...draft.billTo, [key]: value })

  // A number still being typed ("abc") is marked and waits; the rest saves.
  const { input, errors } = useMemo<{ input: ReturnType<typeof toInput>['input']; errors: DraftErrors }>(() => toInput(draft), [draft])
  // The invoice as last saved; a save can run before the next render.
  const saved = useRef<Invoice | null>(invoice)
  // The sender identity it goes out as; picked once it is saved.
  const [senderId, setSenderId] = useState<string | null>(invoice?.sender_identity_id ?? null)
  // A refund of its order came in that its lines, edited by hand, do not
  // have (#295); saving its lines again clears it.
  const [refundReview, setRefundReview] = useState(invoice?.refund_review === true)
  // The term it was saved with; an empty field shows the one it follows.
  const [savedTerm, setSavedTerm] = useState(invoice ? String(invoice.payment_term_days) : '')
  const autosave = useAutosave({
    value: input,
    baseline,
    save: async inp => {
      const current = saved.current
      const inv = current ? await updateInvoice(token, current.id, inp) : await createInvoice(token, inp)
      saved.current = inv
      setRefundReview(inv.refund_review === true)
      setSavedTerm(String(inv.payment_term_days))
      onSaved(inv)
    },
  })
  const waiting = input === null ? t('editor.fixNumbers') : undefined

  async function run(kind: 'issue' | 'delete' | 'pdf', action: () => Promise<void>, failed: string) {
    setBusy(kind)
    setError('')
    setRateMissing(false)
    try {
      await action()
    } catch (e) {
      if (isRateMissing(e)) setRateMissing(true)
      else setError(apiErrorText(e) ?? failed)
    } finally {
      setBusy(null)
    }
  }

  // Issuing, or issuing to send: a draft cannot be sent, so it is issued
  // first and its send form opens on the issued page.
  const onIssue = async (send?: SendMethod) => {
    const ok = await confirm(send
      ? isCreditNote
        ? { title: t('editor.sendIssueCreditTitle'), message: t('editor.sendIssueCreditMessage'), confirmLabel: t('editor.sendIssueConfirm') }
        : { title: t('editor.sendIssueTitle'), message: t('editor.sendIssueMessage'), confirmLabel: t('editor.sendIssueConfirm') }
      : isCreditNote
        ? { title: t('editor.issueCreditTitle'), message: t('editor.issueCreditMessage'), confirmLabel: t('editor.issueCreditNote') }
        : { title: t('editor.issueTitle'), message: t('editor.issueMessage'), confirmLabel: t('editor.issueConfirm') })
    if (!ok) return
    await run('issue', async () => {
      if (input === null) throw new Error(t('editor.fixNumbers'))
      await autosave.flush()
      // A new invoice with nothing typed is saved as it is.
      const inv = saved.current ?? await createInvoice(token, input)
      saved.current = inv
      const issued = await issueInvoice(token, inv.id)
      if (send) onIssued(issued, send)
      else onIssued(issued)
    }, t('editor.issueFailed'))
  }

  // The draft as it will print, saved first.
  const onPdf = () => run('pdf', () => openPdf(async () => {
    await autosave.flush()
    const current = saved.current
    if (!current) throw new Error(t('editor.fixNumbers'))
    return invoicePdf(token, current.id)
  }), t('documents:pdf.failed'))

  const onDelete = async () => {
    const current = saved.current
    if (!current) return onClose()
    const ok = await confirm({ title: t('editor.deleteTitle'), message: t('editor.deleteMessage'), confirmLabel: t('editor.deleteConfirm'), destructive: true })
    if (!ok) return
    await run('delete', async () => { await deleteInvoice(token, current.id); onDeleted() }, t('editor.deleteFailed'))
  }

  const canDelete = !numberKept && (!!invoice || autosave.status === 'saved')
  const sendItems: MenuItem[] = [
    { label: t('menu.email'), hint: t('menu.emailHint'), icon: <Send size={13} />, onSelect: () => { void onIssue('email') }, disabled: busy !== null },
    { label: t('menu.markSent'), hint: t('menu.markSentHint'), icon: <CheckCheck size={13} />, onSelect: () => { void onIssue('manual') }, disabled: busy !== null },
  ]
  const downloadItems: MenuItem[] = [
    { label: t('menu.pdfDraft'), icon: <FileText size={13} />, onSelect: () => { void onPdf() }, disabled: busy !== null },
    { label: t('menu.ubl'), hint: t('menu.ublLater'), icon: <FileCode size={13} />, onSelect: () => {}, disabled: true },
  ]
  const moreItems: MenuItem[] = [
    ...(invoice?.sales_order_id ? [{ label: t('menu.order'), icon: <ShoppingBag size={13} />, onSelect: () => navigate(`/sales-orders/${invoice.sales_order_id}`) }] : []),
    ...(canDelete ? [{ label: t('editor.delete'), icon: <Trash2 size={13} />, onSelect: () => { void onDelete() }, disabled: busy !== null }] : []),
  ]

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('editor.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight">
            {numberKept ? t('editor.reopenedTitle', { number: invoice.number })
              : isCreditNote ? t('editor.creditNoteTitle') : invoice ? t('editor.draftTitle') : t('editor.newTitle')}
          </h1>
        </div>
        <div className="flex items-center gap-2">
          <SaveStatus status={autosave.status} error={autosave.error} waiting={waiting} onRetry={() => { autosave.flush().catch(() => { /* SaveStatus shows the error */ }) }} />
          {moreItems.length > 0 && <MenuButton label={t('menu.more')} icon={<MoreHorizontal size={13} />} items={moreItems} />}
          <MenuButton label={t('menu.download')} icon={<Download size={13} />} items={downloadItems} />
          <button type="button" onClick={() => { void onIssue() }} disabled={busy !== null}
            className="px-3 py-2 rounded-lg border border-line bg-surface text-xs font-semibold text-ink hover:bg-hover disabled:opacity-50">
            {busy === 'issue' ? t('editor.issuing') : isCreditNote ? t('editor.issueCreditNote') : t('editor.issue')}
          </button>
          <MenuButton primary label={t('menu.send')} icon={<Send size={13} />} items={sendItems} />
        </div>
      </div>

      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
            {rateMissing && <ExchangeRateMissing currency={currency} />}
            {numberKept && (
              <p role="status" className="rounded-lg bg-accent/10 px-3 py-2 text-xs text-ink-2">{t('editor.reopenedNotice', { number: invoice.number })}</p>
            )}
            {refundReview && invoice?.sales_order_id && (
              <p role="status" className="rounded-lg bg-warning/10 px-3 py-2 text-xs text-ink-2">
                {t('editor.refundReview')}{' '}
                <EntityLink type="order" id={invoice.sales_order_id} className="font-semibold text-accent hover:underline">{t('editor.refundReviewLink')}</EntityLink>
              </p>
            )}
            {invoice && !isCreditNote && (
              <DocumentExchangeRate shopCurrency={settings?.default_currency ?? null} currency={invoice.currency}
                rate={invoice.exchange_rate ?? null} grossInShop={invoice.gross_in_shop_currency ?? null} action="issued"
                onSave={async r => {
                  const inv = await setInvoiceExchangeRate(token, invoice.id, r)
                  saved.current = inv
                  onSaved(inv)
                }} />
            )}
            {isCreditNote && (
              <div className="rounded-lg bg-accent/10 px-3 py-2 text-sm text-ink-2">
                <p className="font-medium text-ink">{t('editor.credits', { number: invoice?.credits_invoice_number })}</p>
                <p className="text-xs text-ink-3">{t('editor.creditsHelp')}</p>
              </div>
            )}
            {invoice && <CreditNoteRefunds invoice={invoice} />}
          </>}
          sheet={
            <Sheet label={isCreditNote ? t('status.creditNote') : t('editor.sheet')}>
              <SheetHead
                sender={<SenderBlock token={token} />}
                title={isCreditNote ? t('documents:kind.creditNote') : t('documents:kind.invoice')}
                recipient={isCreditNote ? (
                  <section aria-label={t('editor.billTo')}>
                    <SheetCaption>{t('editor.billTo')}</SheetCaption>
                    <p className="text-sm font-medium text-ink">{draft.billTo.name}</p>
                    {draft.billTo.address_1 && <p className="text-sm text-ink-2">{draft.billTo.address_1}</p>}
                    {(draft.billTo.postcode || draft.billTo.city) && <p className="text-sm text-ink-2">{[draft.billTo.postcode, draft.billTo.city].filter(Boolean).join(' ')}</p>}
                  </section>
                ) : (
                  <section aria-label={t('editor.customer')} className="space-y-2">
                    <SheetCaption>{t('editor.billTo')}</SheetCaption>
                    {draft.customer ? (
                      <AddressBlock name={draft.customer.name} customerId={draft.customer.id}
                        lines={draft.billTo.name === draft.customer.name
                          ? [draft.billTo.attention, draft.billTo.address_1, draft.billTo.address_2, [draft.billTo.postcode, draft.billTo.city].filter(Boolean).join(' '), draft.billTo.country]
                          : billingLines(customerFull)}
                        onChange={() => set('customer', null)} />
                    ) : (
                      <>
                      <CustomerPicker token={token} value={null} onChange={c => set('customer', c)} />
                      <div className="grid grid-cols-2 gap-x-2 text-sm">
                        <div className="col-span-2">
                          <label htmlFor="bill-to-name" className="sr-only">{t('editor.billToName')}</label>
                          <input id="bill-to-name" value={draft.billTo.name} onChange={e => setBillTo('name', e.target.value)} placeholder={t('editor.billToName')}
                            aria-describedby="bill-to-name-help" className={clsx(paperInput, 'font-medium')} />
                          <p id="bill-to-name-help" className="text-2xs text-ink-4">{t('editor.billToNameHelp')}</p>
                        </div>
                        <PaperField id="bill-to-address" text={t('editor.address1')} value={draft.billTo.address_1} onChange={v => setBillTo('address_1', v)} span />
                        <PaperField id="bill-to-postcode" text={t('editor.postcode')} value={draft.billTo.postcode} onChange={v => setBillTo('postcode', v)} />
                        <PaperField id="bill-to-city" text={t('editor.city')} value={draft.billTo.city} onChange={v => setBillTo('city', v)} />
                        <PaperField id="bill-to-country" text={t('editor.country')} value={draft.billTo.country} onChange={v => setBillTo('country', v)} />
                        <PaperField id="bill-to-email" text={t('editor.email')} value={draft.billTo.email} onChange={v => setBillTo('email', v)} />
                      </div>
                      </>
                    )}
                  </section>
                )}
                meta={<>
                  <MetaRow label={t('editor.number')}>
                    {numberKept
                      ? <span className="inline-block py-1 font-mono text-ink">{invoice.number}</span>
                      : <span className="inline-block py-1 text-ink-4">{t('editor.setWhenIssued')}</span>}
                  </MetaRow>
                  <MetaRow label={t('editor.issueDate')} htmlFor="invoice-date">
                    <input id="invoice-date" type="date" value={draft.issueDate} onChange={e => set('issueDate', e.target.value)}
                      readOnly={numberKept} aria-describedby="invoice-date-help" className={clsx(paperInput, numberKept && 'text-ink-3')} />
                    <p id="invoice-date-help" className="text-2xs text-ink-4">{t(numberKept ? 'editor.issueDateKept' : 'editor.issueDateHelp')}</p>
                  </MetaRow>
                  {!isCreditNote && (
                    <MetaRow label={t('editor.paymentTerm')} htmlFor="invoice-term">
                      <input id="invoice-term" inputMode="numeric" value={draft.paymentTerm} onChange={e => set('paymentTerm', e.target.value)} placeholder={savedTerm}
                        aria-invalid={errors.paymentTerm || undefined} className={clsx(paperInput, errors.paymentTerm && 'border-danger')} />
                    </MetaRow>
                  )}
                  <MetaRow label={t('editor.reference')} htmlFor="invoice-reference">
                    <input id="invoice-reference" value={draft.reference} onChange={e => set('reference', e.target.value)} className={paperInput} />
                  </MetaRow>
                  <MetaRow label={t('editor.language')} htmlFor="invoice-language">
                    <select id="invoice-language" value={draft.language} onChange={e => set('language', e.target.value as InvoiceLanguage | '')}
                      className={paperInput}>
                      {!invoice && <option value="">—</option>}
                      {LANGUAGES.map(l => <option key={l} value={l}>{t(`editor.languages.${l}`)}</option>)}
                    </select>
                  </MetaRow>
                </>}
              />
              <InvoiceLinesEditor lines={draft.lines} onChange={l => set('lines', l)} vatCodes={vatCodes} accounts={revenue.on ? revenue.accounts : []} currency={currency} errors={errors.lines} pricesIncludeTax={draft.pricesIncludeTax} />
              <SummaryBlock currency={currency} net={live.net_minor} byRate={live.by_rate} gross={live.gross_minor}
                inclusive={draft.pricesIncludeTax} onInclusive={on => setDraft(d => withPricesIncludingVAT(d, on))} />
              <div>
                <label htmlFor="invoice-notes" className="sr-only">{t('editor.notes')}</label>
                <textarea id="invoice-notes" rows={3} value={draft.notes} onChange={e => set('notes', e.target.value)} placeholder={t('editor.notes')}
                  className={clsx(paperInput, 'text-sm resize-y')} />
              </div>
              {!isCreditNote && <PaymentText token={token} draft={input} />}
            </Sheet>
          }
          rail={<>
            {!isCreditNote && (
              <RailSection title={t('workflows:picker.label')}>
                <label htmlFor="invoice-workflow" className="sr-only">{t('workflows:picker.label')}</label>
                {numberKept
                  // Its number is of its workflow's series: it stays there until issued again.
                  ? <p className="text-2xs text-ink-4">{t('editor.workflowKept')}</p>
                  : <>
                    {/* A new workflow brings its own payment term. */}
                    <WorkflowSelect token={token} id="invoice-workflow" value={draft.workflowId} describedBy="invoice-workflow-help"
                      onChange={id => setDraft(d => ({ ...d, workflowId: id, paymentTerm: '' }))}
                      className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
                    <p id="invoice-workflow-help" className="mt-1 text-2xs text-ink-4">{t('workflows:picker.help')}</p>
                  </>}
              </RailSection>
            )}
            <RailSection title={t('documents:layoutSection')}>
              <LayoutPicker token={token} kind="invoice" value={draft.layoutId} onChange={id => set('layoutId', id)} />
            </RailSection>
            <RailSection title={t('senders:picker.label')}>
              <SenderPicker token={token} id="invoice-sender" value={senderId} disabled={!saved.current}
                emptyLabel={t('senders:picker.followWorkflow')}
                onSave={async id => {
                  const current = saved.current
                  if (!current) return
                  const inv = await setInvoiceSender(token, current.id, id) as Invoice
                  saved.current = inv
                  setSenderId(inv.sender_identity_id ?? null)
                  onSaved(inv)
                }} />
            </RailSection>
            {saved.current && <CustomFieldsPanel token={token} entity="invoice" entityId={saved.current.id} rail />}
            <RailSection title={t('documents:pdf.open')}>
              <button type="button" onClick={onPdf} disabled={busy !== null || !saved.current}
                className="flex items-center justify-center gap-1.5 w-full px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-40">
                <FileText size={13} /> {t('documents:pdf.view')}
              </button>
            </RailSection>
          </>}
        />
      </div>
    </div>
  )
}

function PaperField({ id, text, value, onChange, span }: { id: string; text: string; value: string; onChange: (v: string) => void; span?: boolean }) {
  return (
    <div className={span ? 'col-span-2' : undefined}>
      <label htmlFor={id} className="sr-only">{text}</label>
      <input id={id} value={value} onChange={e => onChange(e.target.value)} placeholder={text} className={paperInput} />
    </div>
  )
}
