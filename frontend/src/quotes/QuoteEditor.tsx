import clsx from 'clsx'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Download, FileText, ShoppingCart, Trash2 } from 'lucide-react'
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
import { applyDiscount, listPrice, parseDiscount, quoteTotals, type PricedLine } from '../pricelist/pricing'
import { productName, quoteCsv, type ExportLine } from './quoteCsv'
import { QuoteLineRow } from './QuoteLineRow'
import { openQuoteDocument } from './openQuoteDocument'
import { useDateFormat } from '../format/DateFormatProvider'
import { QuoteSaveBar } from './QuoteSaveBar'
import { MoneybirdDocumentCard } from '../moneybird/MoneybirdDocumentCard'
import { MissingVatWarning } from '../tax/MissingVatWarning'
import { ProductPriceSearch } from '../pricelist/ProductPriceSearch'
import { createQuote, updateQuote } from './quotesApi'
import { DocumentLayout, LinesHeader, MetaRow, RailSection, Sheet, SheetCaption, SheetHead, SheetTotals, TotalRow, lineGrid, paperInput } from '../documents/DocumentSheet'
import { buildQuoteInput, isSameQuote, savedQuoteInput, savedQuotePath } from './savedQuote'
import type { PriceListRow } from '../pricelist/types'

// A B2B quote, edited on its sheet as the customer will see it: lines at
// the discounted price (each one can be typed over) and the total; the
// rail holds what the customer does not see -- discount, margin, export
// and the sales order. /quotes/new is an unsaved quote,
// /quotes/<id> a saved one at the prices it was saved with; lines and the
// discount live in the URL (?lines=, ?discount=).
export function QuoteEditor({ token, quoteId, onClose }: { token: string; quoteId: string | null; onClose: () => void }) {
  const { t } = useTranslation(['quotes', 'priceList', 'common'])
  const navigate = useNavigate()
  const [discountRaw, setDiscount] = useQueryString('discount')
  const discount = parseDiscount(discountRaw)
  const quote = useQuoteLines()
  const productIds = useMemo(() => [...new Set(quote.lines.map(l => l.productId))].sort(), [quote.lines])
  const { data, loading, error, refresh } = usePriceList(token, { productIds, perPage: 200 }, productIds.length > 0)
  const rowBySku = useMemo(() => new Map((data?.rows ?? []).map(r => [r.sku_id, r])), [data])
  const pricesIncludeTax = data?.pricesIncludeTax ?? true

  const saved = useSavedQuote(token, quoteId)
  const [name, setName] = useState('')
  const [customer, setCustomer] = useState<PickedCustomer | null>(null)
  useEffect(() => {
    if (!saved.data) return
    setName(saved.data.name)
    setCustomer(saved.data.customer)
  }, [saved.data])
  // A bare /quotes/<id> link (the order page's "From quote") carries no
  // lines: open the quote as saved.
  const [searchParams] = useSearchParams()
  const bare = !searchParams.has('lines') && !searchParams.has('discount')
  useEffect(() => {
    if (saved.data && saved.data.id === quoteId && bare && saved.data.lines.length > 0) {
      navigate(savedQuotePath(saved.data), { replace: true })
    }
  }, [saved.data]) // eslint-disable-line react-hooks/exhaustive-deps
  const [saving, setSaving] = useState(false)
  const [pdfError, setPdfError] = useState('')
  const { formatDate } = useDateFormat()
  const [converting, setConverting] = useState(false)
  const { warehouses } = useWarehouses(token)
  const orders = useQuoteOrders(token, quoteId)
  const [saveError, setSaveError] = useState('')
  const input = buildQuoteInput(name, customer?.id ?? null, discount, quote.lines, rowBySku, saved.data?.currency_code)
  const dirty = quoteId
    ? saved.data !== null && !isSameQuote(input, savedQuoteInput(saved.data))
    : quote.lines.length > 0 || name.trim() !== '' || customer !== null

  async function persist(asNew: boolean) {
    setSaving(true)
    setSaveError('')
    try {
      const q = quoteId && !asNew ? await updateQuote(token, quoteId, input) : await createQuote(token, input)
      navigate(savedQuotePath(q), { replace: true })
      if (q.id === quoteId) saved.refresh()
    } catch (e) {
      setSaveError(apiErrorText(e) ?? t('quote.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  function startNew() {
    navigate('/quotes/new')
    setName('')
    setCustomer(null)
    setSaveError('')
  }

  const priced: (PricedLine & { skuId: string })[] = quote.lines.flatMap(line => {
    const row = rowBySku.get(line.skuId)
    return row ? [{ skuId: line.skuId, row, quantity: line.quantity, unitPrice: line.unitPrice ?? applyDiscount(listPrice(row), discount) }] : []
  })
  const totals = quoteTotals(priced, pricesIncludeTax)
  const currency = priced[0]?.row.currency_code ?? ''

  const exportLines: ExportLine[] = priced.map(l => ({
    sku: l.row.sku_code, product: productName(l.row), quantity: l.quantity, unitPriceMinor: l.unitPrice,
  }))

  function exportCsv() {
    const csv = quoteCsv(exportLines, {
      sku: t('print.sku'), product: t('print.product'), quantity: t('quote.csvQuantity'),
      unitPrice: t('print.unitPrice'), lineTotal: t('print.lineTotal'), total: t('print.orderTotal'),
    }, navigator.language || i18next.language)
    const date = new Date().toISOString().slice(0, 10)
    downloadBlob(new Blob(['\uFEFF', csv], { type: 'text/csv;charset=utf-8' }), t('quote.fileName', { date }))
  }

  async function downloadPdf() {
    setPdfError('')
    try {
      await openQuoteDocument(token, {
        reference: saved.data && saved.data.id === quoteId ? saved.data.reference : null,
        name, customerName: customer?.name ?? null, date: formatDate(new Date().toISOString()), currency, lines: exportLines,
      })
    } catch (e) {
      setPdfError(apiErrorText(e) ?? t('quote.saveFailed'))
    }
  }

  const savedHere = saved.data && saved.data.id === quoteId ? saved.data : null
  const action = 'flex items-center justify-center gap-1.5 w-full px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-40'

  return (
    <>
      {converting && quoteId && (
        <ConvertQuoteDialog token={token} quoteId={quoteId} customerId={saved.data?.customer?.id ?? null} warehouses={warehouses} existingOrders={orders.data ?? []}
          productName={skuId => { const row = rowBySku.get(skuId); return row ? productName(row) : skuId }}
          onClose={() => setConverting(false)}
          onCreated={r => navigate(r.needs_stock_review ? '/stock-issues' : `/sales-orders/${r.sales_order_id}`)} />
      )}
      <QuoteSaveBar
        reference={savedHere?.reference ?? null}
        name={name} dirty={dirty} saving={saving}
        error={saveError || (quoteId && saved.error) || ''}
        onSave={() => persist(false)} onSaveAsNew={() => persist(true)} onNew={startNew} onClose={onClose}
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
                recipient={<>
                  <SheetCaption>{t('sheet.quoteFor')}</SheetCaption>
                  <CustomerPicker token={token} value={customer} onChange={setCustomer} />
                </>}
                meta={<>
                  <MetaRow label={t('sheet.number')}>
                    <span className="inline-block py-1 font-mono text-ink">{savedHere?.reference ?? <span className="font-sans text-ink-4">{t('sheet.setWhenSaved')}</span>}</span>
                  </MetaRow>
                  <MetaRow label={t('sheet.date')}>
                    <span className="inline-block py-1 text-ink">{formatDate(savedHere?.created_at ?? new Date().toISOString())}</span>
                  </MetaRow>
                </>}
              />
              <input
                value={name}
                onChange={e => setName(e.target.value)}
                onKeyDown={e => { if (e.key === 'Enter' && name.trim() !== '') void persist(false) }}
                placeholder={t('quote.namePlaceholder')}
                aria-label={t('quote.name')}
                maxLength={200}
                className={clsx(paperInput, 'text-lg font-semibold')}
              />
              <div>
                <LinesHeader product={t('priceList:col.product')} quantity={t('priceList:col.quantity')}
                  unitPrice={t('priceList:col.unitPrice')} amount={t('priceList:col.lineTotal')} />
                {quote.lines.length === 0 && <p className="py-6 text-center text-xs text-ink-4">{t('quote.empty')}</p>}
                {quote.lines.map(line => {
                  const row = rowBySku.get(line.skuId)
                  if (!row) {
                    return (
                      <div key={line.skuId} className={clsx(lineGrid, 'py-3 border-b border-line/60')}>
                        <p className="col-span-1 sm:col-span-4 text-xs text-ink-4">{loading || !data ? t('quote.loadingLine') : t('quote.missingLine')}</p>
                        <div className="text-right">
                          <button onClick={() => quote.remove(line.skuId)} aria-label={t('quote.remove', { name: line.skuId })}
                            className="text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
                        </div>
                      </div>
                    )
                  }
                  return (
                    <QuoteLineRow key={line.skuId} token={token} line={line} onCostSaved={refresh} row={row} pricesIncludeTax={pricesIncludeTax}
                      discountedPrice={applyDiscount(listPrice(row), discount)}
                      onQuantity={q => quote.setQuantity(line.skuId, q)}
                      onUnitPrice={p => quote.setUnitPrice(line.skuId, p)}
                      onRemove={() => quote.remove(line.skuId)} />
                  )
                })}
                <div className="pt-3">
                  <ProductPriceSearch token={token} discount={discount}
                    isAdded={skuId => quote.lines.some(l => l.skuId === skuId)}
                    onAdd={(row: PriceListRow) => quote.add(row.product_id, row.sku_id)} />
                </div>
              </div>
              <SheetTotals>
                <TotalRow label={t('quote.total')} grand testId="quote-total"><Money minor={totals.total} currency={currency} /></TotalRow>
                <dd className="col-span-2 text-right text-2xs text-ink-4">{pricesIncludeTax ? t('sheet.pricesInclude') : t('sheet.pricesExclude')}</dd>
              </SheetTotals>
            </Sheet>
          }
          rail={<>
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
            <RailSection title={t('sheet.share')}>
              <button onClick={downloadPdf} disabled={priced.length === 0} className={action}>
                <FileText size={13} /> {t('print.button')}
              </button>
              <button onClick={exportCsv} disabled={priced.length === 0} className={action}>
                <Download size={13} /> {t('quote.export')}
              </button>
            </RailSection>
            <RailSection title={t('sheet.order')}>
              <button onClick={() => setConverting(true)} disabled={!quoteId || dirty || priced.length === 0}
                title={!quoteId || dirty ? t('convert.saveFirst') : undefined}
                className="flex items-center justify-center gap-1.5 w-full px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-40">
                <ShoppingCart size={13} /> {t('convert.button')}
              </button>
              {(!quoteId || dirty) && <p className="text-2xs text-ink-4">{t('convert.saveFirst')}</p>}
              {(orders.data?.length ?? 0) > 0 && (
                <p data-testid="quote-orders" className="text-2xs text-ink-3">
                  {t('convert.orders')}{' '}
                  {orders.data!.map((o, i) => (
                    <span key={o.id}>{i > 0 && ', '}<Link to={`/sales-orders/${o.id}`} className="text-accent hover:underline">{orderLabel(o)}</Link></span>
                  ))}
                </p>
              )}
            </RailSection>
            {quoteId && <MoneybirdDocumentCard sourceType="quote" sourceId={quoteId} blockedReason={dirty ? t('convert.saveFirst') : undefined} />}
          </>}
        />
      </div>
    </>
  )
}
