import clsx from 'clsx'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { CopyPlus, Download, ExternalLink, FileSpreadsheet, FileText, Mail, MailCheck, MoreHorizontal, Plus, Send, ShoppingCart, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { downloadBlob } from '../newsletter/download'
import { useQueryString } from '../routing/useQueryState'
import { DiscountField } from '../pricelist/DiscountField'
import { CustomerPicker, type PickedCustomer } from '../customers/CustomerPicker'
import { useWarehouses } from '../inventory/hooks/useWarehouses'
import { ConvertQuoteDialog, orderLabel } from './ConvertQuoteDialog'
import { useQuoteOrders } from './hooks/useQuoteOrders'
import { usePriceList } from '../pricelist/hooks/usePriceList'
import { useQuoteLines } from './hooks/useQuoteLines'
import { useSavedQuote } from './hooks/useSavedQuotes'
import { parseDiscount, quoteTotals, type PricedLine } from '../pricelist/pricing'
import { productName, quoteCsv, type ExportLine } from './quoteCsv'
import { QuoteLineRow } from './QuoteLineRow'
import { QuoteSaveBar } from './QuoteSaveBar'
import { MissingVatWarning } from '../tax/MissingVatWarning'
import { ProductPriceSearch } from '../pricelist/ProductPriceSearch'
import { createQuote, deleteQuote, finaliseQuote, quotePdf, updateQuote } from './quotesApi'
import { openPdf } from '../documents/pdf'
import { SendQuoteForm, QuoteSends } from './SendQuoteForm'
import { QuoteAnsweringSection, useQuoteAnswering } from './QuoteAnswering'
import { QuoteOnlinePreview } from './QuoteOnlinePreview'
import type { DocumentSendMethod } from '../documents/DocumentSendForm'
import { MenuButton, type MenuItem } from '../components/common/MenuButton'
import { useConfirm } from '../components/common/useConfirm'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { SenderPicker } from '../senders/SenderPicker'
import { CustomFieldsPanel } from '../customfields/CustomFieldsPanel'
import { setQuoteSender } from '../senders/api'
import { useAutosave } from '../documents/useAutosave'
import { SaveStatus } from '../documents/SaveStatus'
import { DocumentLayout, LinesHeader, MetaRow, RailSection, Sheet, SheetCaption, SheetHead, lineGrid, paperInput } from '../documents/DocumentSheet'
import { buildQuoteInput, freeLinesOf, isSameQuote, newFreeLine, notSavableYet, quotedListPrice, savedQuoteInput, savedQuotePath, type EditorFreeLine, type QuoteDetails } from './savedQuote'
import { FreeLineRow } from '../documents/FreeLineRow'
import { useSalesVatCodes } from '../bookkeeping/useSalesVatCodes'
import { lineVatRate } from '../documents/lines/LineVatPicker'
import { useRevenueAccounts } from '../documents/lines/useRevenueAccounts'
import { useLineDefaults } from '../documents/lines/LineChoices'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { AddressBlock, SenderBlock, SummaryBlock } from '../documents/DocumentBlocks'
import { billingLines, useCustomerBilling } from '../documents/useCustomerBilling'
import { totals as vatTotals } from '../invoices/numbers'

const DEFAULT_VALID_DAYS = 14

function todayISO(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function addDays(iso: string, days: number): string {
  const d = new Date(`${iso}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}
import type { PriceListRow } from '../pricelist/types'
import type { SavedQuote } from './types'
import { EntityLink } from '../entities/EntityLink'
import { showApiError } from '../components/common/errorToast'

// A B2B quote, edited on its sheet as the customer will see it: lines at
// the discounted price (each one can be typed over) and the total; the
// rail holds what the customer does not see -- discount, margin, export
// and the sales order. /quotes/new is a new quote, /quotes/<id> a saved
// one at the prices it was saved with; lines and the discount live in the
// URL (?lines=, ?discount=). Every change is saved as it is made: a new
// quote is a draft (no number) until it is made final.
export function QuoteEditor({ token, quoteId: openedId, onClose, onCreated }: {
  token: string
  quoteId: string | null
  onClose: () => void
  // The first save of a new quote: it now has an id (the page keeps this
  // editor rather than loading the quote again).
  onCreated?: (id: string) => void
}) {
  const { t } = useTranslation(['quotes', 'priceList', 'common', 'documents', 'senders'])
  const navigate = useNavigate()
  const [discountRaw, setDiscount] = useQueryString('discount')
  const discount = parseDiscount(discountRaw)
  const quote = useQuoteLines()
  const productIds = useMemo(() => [...new Set(quote.lines.map(l => l.productId))].sort(), [quote.lines])
  const { data, loading, error, refresh } = usePriceList(token, { productIds, perPage: 200 }, productIds.length > 0)
  const rowBySku = useMemo(() => new Map((data?.rows ?? []).map(r => [r.sku_id, r])), [data])
  const pricesIncludeTax = data?.pricesIncludeTax ?? true

  const saved = useSavedQuote(token, openedId)
  // The quote as last saved here, or as loaded. The ref is read by saves,
  // which can run before the next render.
  const [doc, setDocState] = useState<SavedQuote | null>(null)
  const docRef = useRef<SavedQuote | null>(null)
  const setDoc = (q: SavedQuote | null) => { docRef.current = q; setDocState(q) }
  useEffect(() => { if (saved.data) setDoc(saved.data) }, [saved.data])
  const quoteId = doc?.id ?? openedId
  const [referenceText, setReferenceText] = useState('')
  const [customer, setCustomer] = useState<PickedCustomer | null>(null)
  const [quoteDate, setQuoteDate] = useState(todayISO)
  const [validUntil, setValidUntil] = useState(() => addDays(todayISO(), DEFAULT_VALID_DAYS))
  // The quote's VAT mode; until chosen or loaded, the shop's.
  const [inclChoice, setInclChoice] = useState<boolean | null>(null)
  const [layoutId, setLayoutId] = useState<string | null>(null)
  useEffect(() => {
    if (!saved.data) return
    setReferenceText(saved.data.reference_text)
    setCustomer(saved.data.customer)
    setQuoteDate(saved.data.quote_date)
    setValidUntil(saved.data.valid_until ?? '')
    setInclChoice(saved.data.prices_include_tax)
    setLayoutId(saved.data.layout_id ?? null)
    setFreeLines(freeLinesOf(saved.data))
  }, [saved.data])
  const [freeLines, setFreeLines] = useState<EditorFreeLine[]>([])
  const { codes: vatCodes, defaultCode } = useSalesVatCodes(token)
  const revenue = useRevenueAccounts(token)
  // A new free line starts at the most used VAT code and category.
  const lineDefaults = useLineDefaults(vatCodes)
  const startCategory = revenue.on && revenue.accounts.some(a => a.id === lineDefaults.ledgerAccountId) ? lineDefaults.ledgerAccountId : null
  const { settings } = useTenantSettings(token)
  const incl = inclChoice ?? pricesIncludeTax
  const billing = useCustomerBilling(token, customer?.id ?? null)
  // A bare /quotes/<id> link (the order page's "From quote") carries no
  // lines: open the quote as saved.
  const [searchParams] = useSearchParams()
  const bare = !searchParams.has('lines') && !searchParams.has('discount')
  useEffect(() => {
    if (saved.data && saved.data.id === quoteId && bare && saved.data.lines.length > 0) {
      navigate(savedQuotePath(saved.data), { replace: true })
    }
  }, [saved.data]) // eslint-disable-line react-hooks/exhaustive-deps
  const [finalising, setFinalising] = useState(false)
  // How the send form opens (email or mark as sent); null while closed.
  const [sending, setSending] = useState<DocumentSendMethod | null>(null)
  const [sentNote, setSentNote] = useState('')
  const [sendsVersion, setSendsVersion] = useState(0)
  const [previewing, setPreviewing] = useState(false)
  const { confirm, confirmDialog } = useConfirm()
  const [pdfError, setPdfError] = useState('')
  const [converting, setConverting] = useState(false)
  const { warehouses } = useWarehouses(token)
  const orders = useQuoteOrders(token, quoteId)
  const [saveError, setSaveError] = useState('')
  const details: QuoteDetails = { referenceText, customerId: customer?.id ?? null, quoteDate, validUntil, pricesIncludeTax: incl, layoutId }
  const input = buildQuoteInput(details, discount, quote.lines, rowBySku, pricesIncludeTax, doc?.currency_code || settings?.default_currency || 'EUR', freeLines)
  const dirty = doc
    ? !isSameQuote(input, savedQuoteInput(doc))
    : !openedId && (quote.lines.length > 0 || freeLines.length > 0 || referenceText.trim() !== '' || customer !== null)
  const blocked = notSavableYet(quote.lines, rowBySku, freeLines) ?? (loading ? 'pricesLoading' : null)
  const autosave = useAutosave({
    value: dirty && blocked === null ? input : null,
    baseline: null,
    save: async (inp) => {
      const current = docRef.current
      const q = current ? await updateQuote(token, current.id, inp) : await createQuote(token, inp)
      setDoc(q)
      if (!current) {
        onCreated?.(q.id)
        navigate(savedQuotePath(q), { replace: true })
      }
    },
  })
  const isDraft = !doc || doc.number === null

  // Saves a copy of the quote as it stands, as a new draft.
  async function saveAsNew() {
    setSaveError('')
    try {
      const q = await createQuote(token, input)
      onCreated?.(q.id)
      setDoc(q)
      navigate(savedQuotePath(q), { replace: true })
    } catch (e) {
      setSaveError(apiErrorText(e) ?? t('quote.saveFailed'))
    }
  }

  // Saves what is left, then gives the draft its number.
  async function finalise(): Promise<SavedQuote | null> {
    setFinalising(true)
    setSaveError('')
    try {
      await autosave.flush()
      const id = docRef.current?.id
      if (!id) return null
      const q = await finaliseQuote(token, id)
      setDoc(q)
      return q
    } catch (e) {
      setSaveError(apiErrorText(e) ?? t('quote.saveFailed'))
      return null
    } finally {
      setFinalising(false)
    }
  }

  // An order is made from a final quote: a draft is made final first.
  async function convert() {
    if (isDraft) {
      if (!(await finalise())) return
    } else {
      try {
        await autosave.flush()
      } catch {
        return
      }
    }
    setConverting(true)
  }

  async function startNew() {
    // What is still waiting belongs to the quote being left.
    await autosave.flush().catch(showApiError)
    navigate('/quotes/new')
    setReferenceText('')
    setCustomer(null)
    setQuoteDate(todayISO())
    setValidUntil(addDays(todayISO(), DEFAULT_VALID_DAYS))
    setInclChoice(null)
    setLayoutId(null)
    setFreeLines([])
    setSaveError('')
    setDoc(null)
  }

  const priced: (PricedLine & { skuId: string; vatCodeId?: string })[] = quote.lines.flatMap(line => {
    const row = rowBySku.get(line.skuId)
    return row ? [{ skuId: line.skuId, vatCodeId: line.vatCodeId, row, quantity: line.quantity, unitPrice: line.unitPrice ?? quotedListPrice(row, discount, pricesIncludeTax, incl) }] : []
  })
  const totals = quoteTotals(priced, incl)
  const rateOf = (id: string | null) => vatCodes.find(c => c.id === id)?.rate_basis_points ?? 0
  const summary = vatTotals([
    ...priced.map(l => ({ quantity_milli: l.quantity * 1000, unit_price_minor: l.unitPrice, vat_rate_basis_points: lineVatRate(vatCodes, l.vatCodeId, l.row.tax_rate_basis_points) })),
    ...freeLines.map(l => ({ quantity_milli: l.quantity * 1000, unit_price_minor: l.unitPrice, vat_rate_basis_points: rateOf(l.vatCodeId) })),
  ], incl)
  const currency = priced[0]?.row.currency_code || doc?.currency_code || settings?.default_currency || 'EUR'
  const setFree = (key: string, patch: Partial<EditorFreeLine>) => setFreeLines(ls => ls.map(l => (l.key === key ? { ...l, ...patch } : l)))

  const exportLines: ExportLine[] = [...priced.map(l => ({
    sku: l.row.sku_code, product: productName(l.row), quantity: l.quantity, unitPriceMinor: l.unitPrice,
  })), ...freeLines.map(l => ({ sku: '', product: l.description.trim(), quantity: l.quantity, unitPriceMinor: l.unitPrice }))]

  function exportCsv() {
    const csv = quoteCsv(exportLines, {
      sku: t('print.sku'), product: t('print.product'), quantity: t('quote.csvQuantity'),
      unitPrice: t('print.unitPrice'), lineTotal: t('print.lineTotal'), total: t('print.orderTotal'),
    }, navigator.language || i18next.language)
    const date = new Date().toISOString().slice(0, 10)
    downloadBlob(new Blob(['\uFEFF', csv], { type: 'text/csv;charset=utf-8' }), t('quote.fileName', { date }))
  }

  // The quote as it prints, saved first (a new one is saved as a draft).
  async function downloadPdf() {
    setPdfError('')
    try {
      // The tab opens on the click (a pop-up blocker allows that), then
      // shows the PDF once the quote is saved and drawn.
      await openPdf(async () => {
        await autosave.flush()
        const id = docRef.current?.id
        if (!id) throw new Error(t('documents:pdf.failed'))
        return quotePdf(token, id)
      })
    } catch (e) {
      setPdfError(apiErrorText(e) ?? t('documents:pdf.failed'))
    }
  }

  // Sending makes a draft final first, once the shop agrees: a customer
  // gets a numbered quote.
  async function startSend(method: DocumentSendMethod) {
    setPdfError('')
    setSentNote('')
    if (isDraft) {
      const ok = await confirm({ title: t('menu.finalFirstTitle'), message: t('menu.finalFirstMessage'), confirmLabel: t('menu.finalFirstConfirm') })
      if (!ok || !(await finalise())) return
    } else {
      try {
        await autosave.flush()
      } catch {
        return
      }
    }
    setSending(method)
  }

  // A draft can be deleted from its own page; the list opens again.
  async function deleteDraft() {
    const id = docRef.current?.id
    if (!id) return
    const ok = await confirm({ title: t('menu.deleteTitle'), message: t('menu.deleteMessage'), confirmLabel: t('menu.deleteDraft'), destructive: true })
    if (!ok) return
    try {
      await autosave.flush().catch(() => { /* the draft is deleted next */ })
      await deleteQuote(token, id)
      onClose()
    } catch (e) {
      setSaveError(apiErrorText(e) ?? t('list.deleteFailed'))
    }
  }

  const [answering, setAnswering] = useQuoteAnswering(token, doc && !isDraft ? doc.id : null, `${doc?.updated_at}/${sendsVersion}`)
  const printable = exportLines.length > 0 && blocked === null
  const sendItems: MenuItem[] = [
    { label: t('menu.email'), hint: t('menu.emailHint'), icon: <Mail size={13} />, disabled: !printable || finalising, onSelect: () => { startSend('email') } },
    { label: t('menu.markSent'), hint: t('menu.markSentHint'), icon: <MailCheck size={13} />, disabled: !printable || finalising, onSelect: () => { startSend('manual') } },
  ]
  const downloadItems: MenuItem[] = [
    { label: isDraft ? t('menu.pdfDraft') : t('menu.pdf'), icon: <FileText size={13} />, disabled: !printable, onSelect: () => { downloadPdf() } },
    { label: t('menu.csv'), icon: <FileSpreadsheet size={13} />, disabled: exportLines.length === 0, onSelect: exportCsv },
  ]
  const moreItems: MenuItem[] = [
    { label: t('menu.convert'), icon: <ShoppingCart size={13} />, disabled: !printable || finalising, onSelect: () => { convert() } },
    ...(doc ? [{ label: t('menu.copy'), icon: <CopyPlus size={13} />, onSelect: () => { saveAsNew() } }] : []),
    ...(doc && !isDraft && answering?.signing ? [{ label: t('menu.viewOnline'), icon: <ExternalLink size={13} />, onSelect: () => setPreviewing(true) }] : []),
    ...(doc && isDraft ? [{ label: t('menu.deleteDraft'), icon: <Trash2 size={13} />, onSelect: () => { deleteDraft() } }] : []),
  ]


  const waiting = blocked === 'freeLineIncomplete' && dirty ? t('documents:autosave.freeLineIncomplete') : undefined
  const action = 'flex items-center justify-center gap-1.5 w-full px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-40'

  return (
    <>
      {confirmDialog}
      {sending && doc && (
        <SendQuoteForm token={token} quoteId={doc.id} reference={doc.reference ?? ''} method={sending}
          signing={!!answering?.signing && !answering.answer}
          initialTo={[billing?.email || customer?.email || ''].filter(Boolean)}
          onClose={() => setSending(null)}
          onSent={s => {
            setSending(null)
            setSendsVersion(v => v + 1)
            setSentNote(s.waiting ? t('menu.planned') : s.method === 'manual' ? t('menu.marked') : t('menu.sent'))
          }} />
      )}
      {previewing && doc && <QuoteOnlinePreview token={token} quoteId={doc.id} onClose={() => setPreviewing(false)} />}
      {converting && quoteId && (
        <ConvertQuoteDialog token={token} quoteId={quoteId} customerId={doc?.customer?.id ?? null} warehouses={warehouses} existingOrders={orders.data ?? []}
          productName={skuId => { const row = rowBySku.get(skuId); return row ? productName(row) : skuId }}
          onClose={() => setConverting(false)}
          onCreated={r => navigate(r.needs_stock_review ? '/stock-issues' : `/sales-orders/${r.sales_order_id}`)} />
      )}
      <QuoteSaveBar
        reference={doc?.reference ?? null} saved={doc !== null} finalising={finalising}
        canFinalise={exportLines.length > 0 && blocked === null}
        status={<SaveStatus status={autosave.status} error={autosave.error} waiting={waiting} final={!isDraft} onRetry={() => { autosave.flush().catch(() => { /* SaveStatus shows the error */ }) }} />}
        error={saveError || (openedId && saved.error) || ''}
        onFinalise={() => { finalise() }} onNew={() => { startNew() }} onClose={onClose}
        actions={<>
          {sentNote && <span role="status" className="text-xs text-ink-3">{sentNote}</span>}
          <MenuButton label={t('menu.send')} icon={<Send size={13} />} items={sendItems} />
          <MenuButton label={t('menu.download')} icon={<Download size={13} />} items={downloadItems} />
          <MenuButton label={t('menu.more')} icon={<MoreHorizontal size={13} />} items={moreItems} />
        </>}
      />
      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            <MissingVatWarning products={quote.lines.flatMap(l => {
              const row = rowBySku.get(l.skuId)
              return row && row.tax_rate_configured === false ? [productName(row)] : []
            })} />
            {(error || pdfError) && <p role="alert" className="text-xs text-danger">{pdfError || error}</p>}
          </>}
          sheet={
            <Sheet label={t('sheet.label')}>
              <SheetHead
                sender={<SenderBlock token={token} />}
                title={[t('documents:kind.quote'), doc?.reference].filter(Boolean).join(' ')}
                recipient={<section aria-label={t('sheet.quoteFor')}>
                  <SheetCaption>{t('sheet.quoteFor')}</SheetCaption>
                  {customer
                    ? <AddressBlock name={customer.name} customerId={customer.id} lines={billingLines(billing)} onChange={() => setCustomer(null)} />
                    : <CustomerPicker token={token} value={null} onChange={setCustomer} />}
                </section>}
                meta={<>
                  {!doc?.reference && <MetaRow label={t('sheet.number')}>
                    <span className="inline-block py-1 text-ink-4">{t('sheet.setWhenSaved')}</span>
                  </MetaRow>}
                  <MetaRow label={t('sheet.date')} htmlFor="quote-date">
                    <input id="quote-date" type="date" required value={quoteDate} onChange={e => setQuoteDate(e.target.value)} className={paperInput} />
                  </MetaRow>
                  <MetaRow label={t('sheet.validUntil')} htmlFor="quote-valid-until">
                    <input id="quote-valid-until" type="date" min={quoteDate} value={validUntil} onChange={e => setValidUntil(e.target.value)} className={paperInput} />
                  </MetaRow>
                  <MetaRow label={t('sheet.reference')} htmlFor="quote-reference">
                    <input id="quote-reference" value={referenceText} maxLength={200} onChange={e => setReferenceText(e.target.value)}
                      placeholder={t('sheet.referencePlaceholder')} className={paperInput} />
                  </MetaRow>
                </>}
              />
              <div>
                <LinesHeader product={t('priceList:col.product')} quantity={t('priceList:col.quantity')}
                  unitPrice={t('priceList:col.unitPrice')} vat={t('documents:summary.vatColumn')} amount={t('priceList:col.lineTotal')} />
                {quote.lines.length === 0 && <p className="py-6 text-center text-xs text-ink-4">{t('quote.empty')}</p>}
                {quote.lines.map(line => {
                  const row = rowBySku.get(line.skuId)
                  if (!row) {
                    return (
                      <div key={line.skuId} className={clsx(lineGrid, 'py-3 border-b border-line/60')}>
                        <p className="col-span-3 sm:col-span-5 text-xs text-ink-4">{loading || !data ? t('quote.loadingLine') : t('quote.missingLine')}</p>
                        <div className="text-right">
                          <button onClick={() => quote.remove(line.skuId)} aria-label={t('quote.remove', { name: line.skuId })}
                            className="text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
                        </div>
                      </div>
                    )
                  }
                  return (
                    <QuoteLineRow key={line.skuId} token={token} line={line} onCostSaved={refresh} row={row} pricesIncludeTax={incl}
                      discountedPrice={quotedListPrice(row, discount, pricesIncludeTax, incl)}
                      onQuantity={q => quote.setQuantity(line.skuId, q)}
                      onUnitPrice={p => quote.setUnitPrice(line.skuId, p)}
                      vatCodes={vatCodes} accounts={revenue.on ? revenue.accounts : []}
                      onVatCode={id => quote.setVatCode(line.skuId, id)} onCategory={id => quote.setCategory(line.skuId, id)}
                      onRemove={() => quote.remove(line.skuId)} />
                  )
                })}
                {freeLines.map((l, i) => (
                  <FreeLineRow key={l.key} n={i + 1} line={l} codes={vatCodes} accounts={revenue.on ? revenue.accounts : []} currency={currency}
                    amount={Math.round(l.quantity * l.unitPrice)}
                    onChange={p => setFree(l.key, p)} onRemove={() => setFreeLines(ls => ls.filter(x => x.key !== l.key))} />
                ))}
                <div className="pt-3 flex flex-wrap items-center gap-3">
                  <div className="flex-1 min-w-56">
                    <ProductPriceSearch token={token} discount={discount}
                      isAdded={skuId => quote.lines.some(l => l.skuId === skuId)}
                      onAdd={(row: PriceListRow) => quote.add(row.product_id, row.sku_id)} />
                  </div>
                  <button type="button" onClick={() => setFreeLines(ls => [...ls, newFreeLine(lineDefaults.vatCode?.id ?? defaultCode?.id ?? null, startCategory)])}
                    className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium text-accent hover:bg-accent/10">
                    <Plus size={13} /> {t('documents:freeLine.add')}
                  </button>
                </div>
              </div>
              <SummaryBlock currency={currency} net={summary.net_minor} byRate={summary.by_rate} gross={summary.gross_minor}
                inclusive={incl} onInclusive={setInclChoice} testIds={{ total: 'quote-total' }} />
            </Sheet>
          }
          rail={<>
            <RailSection title={t('documents:layoutSection')}>
              <LayoutPicker token={token} kind="quote" value={layoutId} onChange={setLayoutId} id="quote-layout" />
            </RailSection>
            <RailSection title={t('senders:picker.label')}>
              <SenderPicker token={token} id="quote-sender" value={doc?.sender_identity_id ?? null} disabled={!doc}
                fixed={!!doc && !isDraft} emptyLabel={t(isDraft ? 'senders:picker.followWorkflow' : 'senders:picker.company')}
                onSave={async id => {
                  if (!doc) return
                  setDoc(await setQuoteSender(token, doc.id, id) as SavedQuote)
                }} />
            </RailSection>
            {doc && <CustomFieldsPanel token={token} entity="quote" entityId={doc.id} fixed={!isDraft} rail />}
            <RailSection title={t('sheet.pricing')}>
              <DiscountField value={discountRaw ?? ''} onChange={setDiscount} />
              <button onClick={quote.clear} disabled={quote.lines.length === 0} className={action}>
                <Trash2 size={13} /> {t('quote.clear')}
              </button>
            </RailSection>
            <RailSection title={t('sheet.marginTitle')}>
              <p className="flex items-baseline justify-between text-sm">
                <span className="text-ink-3">{t('quote.totalProfit')}</span>
                <span data-testid="quote-profit" className="tabular-nums font-semibold text-ink" title={totals.profitComplete ? undefined : t('quote.profitPartial')}>
                  <Money minor={totals.profit} currency={currency} />{!totals.profitComplete && ' *'}
                </span>
              </p>
              <p className="text-2xs text-ink-4">{t('priceList:profitNote')}{!totals.profitComplete && ` * ${t('quote.profitPartial')}`}</p>
            </RailSection>
            {doc && !isDraft && <QuoteSends token={token} quoteId={doc.id} version={`${doc.updated_at}/${sendsVersion}`} />}
            {doc && !isDraft && answering && (
              <QuoteAnsweringSection token={token} quoteId={doc.id} answering={answering} onSigned={setAnswering} onSignedPdf={() => { downloadPdf() }} />
            )}
            <RailSection title={t('sheet.order')}>
              <button onClick={() => { convert() }} disabled={exportLines.length === 0 || blocked !== null || finalising}
                className="flex items-center justify-center gap-1.5 w-full px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-40">
                <ShoppingCart size={13} /> {t('convert.button')}
              </button>
              {isDraft && exportLines.length > 0 && <p className="text-2xs text-ink-4">{t('convert.makesFinal')}</p>}
              {(orders.data?.length ?? 0) > 0 && (
                <p data-testid="quote-orders" className="text-2xs text-ink-3">
                  {t('convert.orders')}{' '}
                  {orders.data!.map((o, i) => (
                    <span key={o.id}>{i > 0 && ', '}<EntityLink type="order" id={o.id} className="text-accent hover:underline">{orderLabel(o)}</EntityLink></span>
                  ))}
                </p>
              )}
            </RailSection>
          </>}
        />
      </div>
    </>
  )
}
