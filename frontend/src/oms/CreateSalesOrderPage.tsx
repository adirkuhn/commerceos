import { useEffect, useMemo, useRef, useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import type { ContactPerson, Customer } from '../customers/types'
import { useWarehouses } from '../inventory/hooks/useWarehouses'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { useSalesVatCodes } from '../bookkeeping/useSalesVatCodes'
import { useRevenueAccounts } from '../documents/lines/useRevenueAccounts'
import { AddressFields } from './create/AddressFields'
import { OrderCustomerCard } from './create/OrderCustomerCard'
import { OrderSheetLines } from './create/OrderSheetLines'
import { OrderSheetTotals } from './create/OrderSheetTotals'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetHead, paperInput } from '../documents/DocumentSheet'
import { SenderBlock } from '../documents/DocumentBlocks'
import { convertPrice } from '../quotes/savedQuote'
import type { PriceListRow } from '../pricelist/types'
import { ShippingAddressPicker } from './create/ShippingAddressPicker'
import { MissingVatWarning } from '../tax/MissingVatWarning'
import { toEditInput } from './create/editDraft'
import { useEditDraft } from './hooks/useEditDraft'
import { draftTotals, pricesIncludeTax, toCreateInput, type OrderDraft } from './create/orderDraft'
import { STATUS_OPTIONS } from './salesOrderDisplay'
import { salesOrderStatusLabel } from './statusLabel'
import { useConfirm } from '../components/common/useConfirm'
import { SaveStatus } from '../documents/SaveStatus'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { toDraftContent } from './drafts/orderDraftContent'
import { useOpenOrderDraft } from './drafts/useOpenOrderDraft'
import { useOrderDraftAutosave } from './drafts/useOrderDraftAutosave'
import type { Address, CreateSalesOrderInput, EditSalesOrderInput, SalesOrderDetail } from './types'

const nowLocal = () => {
  const d = new Date()
  d.setMinutes(d.getMinutes() - d.getTimezoneOffset())
  return d.toISOString().slice(0, 16)
}

const emptyDraft = (): OrderDraft => ({
  warehouseId: '', status: 'processing', occurredAt: nowLocal(), number: '', note: '', customerId: null,
  billing: {}, shipping: {}, shippingSameAsBilling: true, lines: [], shipping_cost: 0, feeLabel: '', fee: 0, customerReference: '',
})

const hasAny = (a?: Address) => !!a && Object.values(a).some(v => typeof v === 'string' && v.trim() !== '')

// New sales order, edited on its sheet as the customer will see it: who
// it is billed to (picked, created or typed), its number and date, items
// at their current (sale) price, shipping, an extra fee and the totals.
// The rail holds what is not printed: warehouse, status, note and where
// the goods go.
// The currency is the shop's; totals use the shop's VAT setting.
//
// A new order is saved as a draft order while it is typed (no number, no
// stock, not picked) and becomes an order only when confirmed; draftId
// opens a saved draft again.
//
// With edit, the same form opens on an existing manual order (see
// canEditOrder) and saves it in place; its status is changed on the
// order page, not here.
export function CreateSalesOrderPage({ onCreate, onClose, edit, draftId = null, onDraftCreated }: {
  onCreate?: (input: CreateSalesOrderInput) => Promise<SalesOrderDetail>
  onClose: () => void
  edit?: { order: SalesOrderDetail; onSave: (input: EditSalesOrderInput) => Promise<SalesOrderDetail> }
  draftId?: string | null
  // The first save of a new order's draft.
  onDraftCreated?: (id: string) => void
}) {
  const { token } = useAuth()
  const { t } = useTranslation(['orders', 'common', 'documents'])
  const { warehouses } = useWarehouses(token ?? '')
  const { codes: vatCodes, defaultCode, loading: codesLoading } = useSalesVatCodes(token ?? '')
  const revenue = useRevenueAccounts(token ?? '')
  const { settings } = useTenantSettings(token ?? '')
  const [draft, setDraft] = useState<OrderDraft>(emptyDraft)
  const [customer, setCustomer] = useState<Customer | null>(null)
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState('')
  const set = <K extends keyof OrderDraft>(key: K, value: OrderDraft[K]) => setDraft(d => ({ ...d, [key]: value }))
  const { confirm, confirmDialog } = useConfirm()
  const editing = useEditDraft(token ?? '', edit?.order)
  useEffect(() => {
    if (!editing.draft) return
    setDraft(editing.draft)
    setCustomer(editing.customer)
  }, [editing.draft]) // eslint-disable-line react-hooks/exhaustive-deps
  const opened = useOpenOrderDraft(token ?? '', edit ? null : draftId)
  // The draft as opened, so opening it is not a change.
  const [baseline, setBaseline] = useState<string | null>(null)
  const restored = useRef(false)

  useEffect(() => {
    if (warehouses.length === 1 && !draft.warehouseId) set('warehouseId', warehouses[0].id)
  }, [warehouses]) // eslint-disable-line react-hooks/exhaustive-deps

  const currency = settings?.default_currency || 'EUR'
  const shopInclusive = pricesIncludeTax(settings)
  const inclusive = draft.pricesIncludeTax ?? shopInclusive
  // A product's list price (in the shop's VAT mode) in the order's.
  const priceOf = (row: PriceListRow) => convertPrice(row.sale_price_minor_units ?? row.price_minor_units, row.tax_rate_basis_points, shopInclusive, inclusive)
  const [editingAddress, setEditingAddress] = useState(false)
  const defaultRate = defaultCode?.rate_basis_points ?? 0
  // Without a default sales VAT code, products without their own and
  // shipping get no VAT: the shop has not imported its country's VAT yet.
  const noVat = !codesLoading && !defaultCode
  useEffect(() => {
    if (!opened.draft || restored.current) return
    restored.current = true
    setDraft(opened.draft)
    setCustomer(opened.customer)
    setBaseline(JSON.stringify(toDraftContent(opened.draft, { currency, defaultRateBasisPoints: defaultRate, pricesIncludeTax: opened.draft.pricesIncludeTax ?? shopInclusive, codes: vatCodes })))
  }, [opened.draft]) // eslint-disable-line react-hooks/exhaustive-deps
  const ctx = { currency, defaultRateBasisPoints: defaultRate, pricesIncludeTax: inclusive, codes: vatCodes }
  // Worth keeping as a draft once something is typed; an opened draft
  // waits until it is loaded.
  const typed = draft.lines.length > 0 || draft.customerId !== null || hasAny(draft.billing) || draft.note.trim() !== ''
    || draft.customerReference.trim() !== '' || draft.number.trim() !== ''
  const autosave = useOrderDraftAutosave({
    token: token ?? '', draftId, onCreated: onDraftCreated, baseline,
    content: !edit && typed && (!draftId || restored.current) ? toDraftContent(draft, ctx) : null,
  })

  const totals = useMemo(() => draftTotals({
    lines: draft.lines, shipping: draft.shipping_cost, fee: draft.fee, defaultRateBasisPoints: defaultRate, pricesIncludeTax: inclusive, codes: vatCodes,
  }), [draft.lines, draft.shipping_cost, draft.fee, defaultRate, inclusive, vatCodes])

  function chooseCustomer(c: Customer | null) {
    setCustomer(c)
    if (!c) {
      set('customerId', null)
      return
    }
    const billing: Address = { ...(c.billing ?? {}), email: c.billing?.email || c.email || '' }
    if (!billing.first_name && !billing.last_name) Object.assign(billing, { first_name: c.first_name, last_name: c.last_name })
    const shipping = hasAny(c.shipping) ? c.shipping! : {}
    setDraft(d => ({
      ...d, customerId: c.id, billing, shipping,
      shippingSameAsBilling: !hasAny(shipping) || JSON.stringify(shipping) === JSON.stringify(c.billing),
    }))
  }

  // A company order is addressed to its contact person: the billing name
  // (printed as "Attn." under the company) and, when known, their email.
  function chooseContactPerson(p: ContactPerson | null) {
    if (!p) return
    setDraft(d => ({
      ...d, billing: { ...d.billing, first_name: p.first_name, last_name: p.last_name, email: p.email || d.billing.email },
    }))
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!draft.warehouseId) return setFormError(t('form.needWarehouse'))
    if (draft.lines.length === 0) return setFormError(t('form.needItems'))
    if (draft.lines.some(l => l.free && (!l.label.trim() || !l.vatCodeId))) return setFormError(t('form.freeLineIncomplete'))
    setSaving(true)
    setFormError('')
    try {
      if (edit) await edit.onSave(toEditInput(draft, ctx))
      else {
        // Confirming the draft removes it with the order's creation.
        // A failed last save still confirms the draft as it was saved.
        const id = await autosave.settle().catch(() => autosave.currentId())
        const input = toCreateInput(draft, ctx)
        if (id) input.draft_id = id
        await onCreate?.(input)
      }
      onClose()
    } catch (err) {
      setFormError(apiErrorText(err) ?? t(edit ? 'edit.failed' : 'create.failed'))
    } finally {
      setSaving(false)
    }
  }

  async function discard() {
    if (edit) return onClose()
    if (!autosave.currentId()) {
      await autosave.discard()
      return onClose()
    }
    const ok = await confirm({ title: t('draft.discardTitle'), message: t('draft.discardMessage'), confirmLabel: t('draft.discardConfirm'), destructive: true })
    if (!ok) return
    try {
      await autosave.discard()
      onClose()
    } catch (err) {
      setFormError(apiErrorText(err) ?? t('draft.discardFailed'))
    }
  }

  const label = 'block text-2xs font-medium text-ink-4 mb-1'
  const input = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button type="button" onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('detail.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight flex flex-wrap items-center gap-2">
            {edit ? t('edit.title', { number: edit.order.sales_order.number || edit.order.sales_order.external_order_id }) : t('create.title')}
            {!edit && (draftId || autosave.status !== 'idle') && (
              <span className="px-1.5 py-0.5 rounded bg-fill text-2xs font-semibold text-ink-3">{t('documents:draft')}</span>
            )}
            {!edit && <SaveStatus status={autosave.status} error={autosave.error} onRetry={() => { autosave.flush().catch(() => {}) }} />}
          </h1>
          {!edit && <p className="text-2xs text-ink-4">{t('draft.inert')}</p>}
        </div>
        <div className="flex items-center gap-2">
          <button type="button" onClick={() => { discard() }} className="px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover">
            {edit ? t('create.discard') : t('draft.discard')}
          </button>
          <button type="submit" form="create-sales-order-form" disabled={saving || (!!edit && !editing.draft)}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {edit ? (saving ? t('edit.saving') : t('edit.submit')) : (saving ? t('create.creating') : t('create.submit'))}
          </button>
        </div>
      </div>

      {edit && !editing.draft ? (
        <p role={editing.error ? 'alert' : 'status'} className={editing.error ? 'm-6 text-xs text-danger' : 'm-6 text-xs text-ink-4'}>
          {editing.error ? (apiErrorText(editing.error) ?? t('edit.loadFailed')) : t('edit.loading')}
        </p>
      ) : !edit && draftId && !restored.current ? (
        <p role={opened.error ? 'alert' : 'status'} className={opened.error ? 'm-6 text-xs text-danger' : 'm-6 text-xs text-ink-4'}>
          {opened.error ? (apiErrorText(opened.error) ?? t('draft.loadFailed')) : t('edit.loading')}
        </p>
      ) : (
      <div className="flex-1 overflow-y-auto">
        <form id="create-sales-order-form" onSubmit={submit}>
          <DocumentLayout
            notices={<>
              {formError && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{formError}</p>}
              {noVat && (
                <p role="status" className="text-xs text-ink-2 bg-warning/10 rounded-lg px-3 py-2">
                  {t('form.noVat')}{' '}
                  <Link to="/settings/vat-codes" className="underline">{t('form.noVatFix')}</Link>
                </p>
              )}
              {!noVat && <MissingVatWarning products={draft.lines.filter(l => l.vatMissing).map(l => l.label)} />}
            </>}
            sheet={
              <Sheet label={t('form.sheet')}>
                <SheetHead
                  sender={<SenderBlock token={token ?? ''} />}
                  title={t('documents:kind.order')}
                  recipient={<div className="space-y-2">
                    <OrderCustomerCard token={token ?? ''} customer={customer} billing={draft.billing}
                      onEditAddress={editingAddress ? undefined : () => setEditingAddress(true)}
                      onChange={c => { setEditingAddress(false); chooseCustomer(c) }} onContactPerson={chooseContactPerson}
                      current={edit ? edit.order.sales_order.billing : undefined} />
                    {(!customer || editingAddress) && <AddressFields paper prefix="billing" value={draft.billing} onChange={a => set('billing', a)} />}
                    {customer && editingAddress && (
                      <button type="button" onClick={() => setEditingAddress(false)} className="text-2xs text-accent hover:underline">{t('documents:contact.doneEditing')}</button>
                    )}
                  </div>}
                  meta={<>
                    <MetaRow label={t('form.number')} htmlFor="so-number">
                      <input id="so-number" value={draft.number} onChange={e => set('number', e.target.value)} placeholder={t('form.numberPlaceholder')} maxLength={64}
                        className={clsx(paperInput, 'font-mono')} />
                    </MetaRow>
                    <MetaRow label={t('form.date')} htmlFor="so-date">
                      <input id="so-date" type="datetime-local" value={draft.occurredAt} onChange={e => set('occurredAt', e.target.value)}
                        className={paperInput} />
                    </MetaRow>
                    <MetaRow label={t('form.customerReference')} htmlFor="so-reference">
                      <input id="so-reference" value={draft.customerReference} maxLength={200} onChange={e => set('customerReference', e.target.value)}
                        placeholder={t('form.customerReferencePlaceholder')} className={paperInput} />
                    </MetaRow>
                  </>}
                />
                <OrderSheetLines token={token ?? ''} lines={draft.lines} lineTotals={totals.lineTotals} currency={currency} onChange={l => set('lines', l)} priceOf={priceOf}
                  vatCodes={vatCodes} defaultCode={defaultCode} accounts={revenue.on ? revenue.accounts : []} />
                <OrderSheetTotals totals={totals} currency={currency} pricesIncludeTax={inclusive} onPricesIncludeTax={on => set('pricesIncludeTax', on)}
                  shipping={draft.shipping_cost} feeLabel={draft.feeLabel} fee={draft.fee}
                  onShipping={v => set('shipping_cost', v)} onFeeLabel={v => set('feeLabel', v)} onFee={v => set('fee', v)} />
              </Sheet>
            }
            rail={<>
              <RailSection title={t('form.order')}>
                <div>
                  <label htmlFor="so-warehouse" className={label}>{t('form.warehouse')}</label>
                  <select id="so-warehouse" value={draft.warehouseId} onChange={e => set('warehouseId', e.target.value)} className={input}>
                    <option value="">{t('create.select')}</option>
                    {warehouses.map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
                  </select>
                </div>
                {!edit && (
                  <div>
                    <label htmlFor="so-status" className={label}>{t('form.status')}</label>
                    <select id="so-status" value={draft.status} onChange={e => set('status', e.target.value as OrderDraft['status'])} className={input}>
                      {STATUS_OPTIONS.map(s => <option key={s} value={s}>{salesOrderStatusLabel(s)}</option>)}
                    </select>
                  </div>
                )}
                <div>
                  <label htmlFor="so-note" className={label}>{t('form.note')}</label>
                  <textarea id="so-note" rows={2} value={draft.note} onChange={e => set('note', e.target.value)} className={input} />
                </div>
              </RailSection>
              {!edit && (
                <RailSection title={t('documents:layoutSection')}>
                  <LayoutPicker token={token ?? ''} kind="order" value={draft.layoutId ?? null} onChange={id => set('layoutId', id)} id="so-layout" />
                </RailSection>
              )}
              <RailSection title={t('form.shippingAddress')}>
                <label className="flex items-center gap-1.5 text-xs text-ink-2">
                  <input type="checkbox" checked={draft.shippingSameAsBilling} onChange={e => set('shippingSameAsBilling', e.target.checked)} />
                  {t('form.sameAsBilling')}
                </label>
                <ShippingAddressPicker token={token ?? ''} customerId={customer?.id ?? null}
                  value={draft.shippingSameAsBilling ? draft.billing : draft.shipping}
                  onPick={a => setDraft(d => ({ ...d, shipping: a, shippingSameAsBilling: false }))} />
                {!draft.shippingSameAsBilling && <AddressFields prefix="shipping" value={draft.shipping} onChange={a => set('shipping', a)} />}
              </RailSection>
            </>}
          />
        </form>
      </div>
      )}
    </div>
  )
}
