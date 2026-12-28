import { useState, useEffect, useCallback } from 'react'
import { MarkPaidButton } from './MarkPaidButton'
import { ArrowLeft, Trash2, Printer, Edit3, Pencil, FileText } from 'lucide-react'
import { Link } from 'react-router-dom'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { activityText } from './activityText'
import { useAuth } from '../auth/AuthContext'
import { useSalesOrderDetail } from './hooks/useSalesOrderDetail'
import { getCustomer } from '../customers/api'
import { EntityLink } from '../entities/EntityLink'
import { orderCustomerChange } from './orderCustomer'
import { useSalesOrderActivities } from './hooks/useSalesOrderActivities'
import { useSalesOrderLineChanges } from './hooks/useSalesOrderLineChanges'
import { groupLineChanges } from './lineChanges/lineChanges'
import { NotAddedExtras } from './lineChanges/LineChangeNotes'
import { OrderSheet } from './OrderSheet'
import { useBolShipmentConfirmations } from './hooks/useBolShipmentConfirmations'
import type { SalesOrderStatus } from './types'
import { PickingListPrintView } from '../pages/print/PickingListPrintView'
import * as shippingApi from '../shipping/api'
import { LabelAddressStep } from '../shipping/LabelAddressStep'
import { printOwnDeliveryLabel } from '../shipping/printOwnDeliveryLabel'
import { LabelPreviewModal } from '../shipping/LabelPreviewModal'
import { ExistingShipmentConfirmModal } from '../shipping/ExistingShipmentConfirmModal'
import { loadShipmentLabelIntoTab, openShipmentLabel } from '../shipping/openLabel'
import { LabelOpenedNotice } from '../shipping/LabelOpenedNotice'
import { useLabelConnection } from '../shipping/useLabelConnection'
import { providerLabel } from '../webhooks/providerLabel'
import type { OwnLabelRequest, RecipientAddress, Shipment } from '../shipping/types'
import { useConfirm } from '../components/common/useConfirm'
import { STATUS_OPTIONS } from './salesOrderDisplay'
import { salesOrderStatusLabel } from './statusLabel'
import { canEditOrder } from './create/editDraft'
import { OrderPaymentCard } from './OrderPaymentCard'
import { SalesOrderPaymentsCard } from './SalesOrderPaymentsCard'
import { OrderRefundsCard } from './OrderRefundsCard'
import { UnfinishedPackingNotice } from './UnfinishedPackingNotice'
import { ShipmentTrackingSection } from './ShipmentTrackingSection'
import { BolConfirmationCard } from './BolConfirmationCard'
import { OrderInvoiceButton } from '../invoices/OrderInvoiceButton'
import { useRefundCreditNote } from '../invoices/useRefundCreditNote'
import { OrderDocumentMenus, OrderSends } from './OrderDocumentMenus'
import { OrderLayoutCard } from './OrderLayoutCard'
import { CustomFieldsPanel } from '../customfields/CustomFieldsPanel'
import { useDateFormat } from '../format/DateFormatProvider'
import { apiErrorText } from '../api/apiErrorText'
import { channelLabel } from '../dashboard/widgets'
import { FulfilmentLegs } from './FulfilmentLegs'
import { LocalDeliveryCard } from '../deliveries/LocalDeliveryCard'
import { SentMessagesCard } from '../messagecenter/sent/SentMessagesCard'

// ── Sales Order Detail Page ──────────────────────────────────────────────────

// Statuses at which a Bol order's shipment should have been sent to Bol --
// the Bol confirmation card shows from then on.
const BOL_SHIPPED_STATUSES: SalesOrderStatus[] = ['shipped', 'completed']

export function SalesOrderDetailPage({ salesOrderId, onClose }: { salesOrderId: string; onClose: () => void }) {
  const { formatDate, formatDateTime } = useDateFormat()
  const { t } = useTranslation(['orders', 'common'])
  const { confirm, confirmDialog } = useConfirm()
  const { token } = useAuth()
  const { detail, loading, error, refresh, update, remove, markPaid, removePayment, markRefundPaid } = useSalesOrderDetail(token ?? '', salesOrderId)
  // Bumped when the confirmation is sent, so its sends load again.
  const [sendsVersion, setSendsVersion] = useState(0)
  const { activities, refresh: refreshActivities } = useSalesOrderActivities(token ?? '', salesOrderId)
  const refundCredit = useRefundCreditNote(salesOrderId)
  const { changes: lineChanges, error: lineChangesError } = useSalesOrderLineChanges(token ?? '', salesOrderId)
  const changesByLine = groupLineChanges(lineChanges)
  const isBolOrder = detail?.sales_order.source === 'bol'
  const bolConfirmations = useBolShipmentConfirmations(token ?? '', salesOrderId, isBolOrder)
  const [savingStatus, setSavingStatus] = useState(false)
  const [actionError, setActionError] = useState('')
  const [deleting, setDeleting] = useState(false)
  const [editingNote, setEditingNote] = useState(false)
  const [noteDraft, setNoteDraft] = useState('')
  const [savingNote, setSavingNote] = useState(false)

  function startEditingNote() {
    setNoteDraft(detail?.sales_order.customer_note ?? '')
    setEditingNote(true)
  }

  async function saveNote() {
    setSavingNote(true)
    setActionError('')
    try {
      await update({ customer_note: noteDraft })
      setEditingNote(false)
    } catch (err) {
      setActionError(apiErrorText(err) ?? t('detail.failedSaveNote'))
    } finally {
      setSavingNote(false)
    }
  }
  // Full-screen overlay in place of the normal detail chrome, same pattern
  // as this page's own list<->detail<->create switch -- this app has no
  // router, so a one-off view is just a conditional render, not a route.
  const [printMode, setPrintMode] = useState<'picking-list' | null>(null)

  // "Create label" -- a second, independent entry point for creating a
  // shipment, alongside the one on the Packing page. Unlike Packing's
  // flow, a provider with its own order dashboard (MyParcel's Orders API,
  // ExportMyParcelOrderUseCase) gets the order exported first -- confirmed
  // address in hand from the same modal -- before the actual shipment.
  const shipping = useLabelConnection(token ?? '', detail?.sales_order)
  const { connection: shippingConnection, ownDelivery, labelSize, setLabelSize, autoPrintEnabled } = shipping
  const { hasCarrierChoice } = shipping.capabilities
  // Label creation is a 3-step flow: 'address' (AddressConfirmModal, no API
  // call) -> 'preview' (LabelPreviewModal, still no API call) -> Print
  // label actually creates the shipment (see handlePrintLabel). Same shape
  // as Picking.tsx's identical flow.
  const [labelStep, setLabelStep] = useState<'address' | 'preview' | null>(null)
  const [pendingRecipient, setPendingRecipient] = useState<RecipientAddress | null>(null)
  const [pendingCarrier, setPendingCarrier] = useState<number | null>(null)
  const [pendingPackageType, setPendingPackageType] = useState<number | null>(null)
  const [createdShipmentId, setCreatedShipmentId] = useState<string | null>(null)
  // See Picking.tsx's identical labelTab doc.
  const [labelTab, setLabelTab] = useState<Window | null>(null)
  // See Picking.tsx's identical existingShipment doc.
  const [existingShipment, setExistingShipment] = useState<Shipment | null>(null)
  // Every shipment ever created for this order -- normally one, but
  // nothing stops a second after a failed/lost first attempt (see
  // ShipmentRepository.FindBySalesOrderID's own doc comment). Each gets
  // its own tracking timeline below.
  const [shipments, setShipments] = useState<Shipment[]>([])
  const loadShipments = useCallback(() => {
    if (!token || !detail) return
    shippingApi.listShipmentsForOrder(token, detail.sales_order.id).then(setShipments).catch(() => setShipments([]))
  }, [token, detail])
  useEffect(() => { loadShipments() }, [loadShipments])
  // See Picking.tsx's identical handleCreateLabelClick doc.
  async function handleCreateLabelClick() {
    if (!token || !detail || !shipping.canCreateLabel) return
    const shipments = await shippingApi.listShipmentsForOrder(token, detail.sales_order.id)
    // A cancelled shipment (wrong carrier, "Delete & create new") no longer
    // blocks creating a fresh one -- same rule CreateShipmentUseCase's own
    // duplicate-guard applies server-side.
    const active = shipments.find(s => !s.cancelled_at)
    if (active) {
      setExistingShipment(active)
      return
    }
    setLabelStep('address')
  }

  // See Picking.tsx's identical handleOpenLabel doc.
  async function handleOpenLabel(shipmentId: string) {
    if (!token) return
    try {
      setLabelTab(await openShipmentLabel(token, shipmentId, labelSize))
    } catch (err) {
      setActionError(apiErrorText(err) ?? t('detail.failedLoadLabel'))
    }
  }

  // The actual shipment-creation call -- moved here from the old
  // AddressConfirmModal.onConfirm. Staff have already seen this exact data
  // laid out label-style in LabelPreviewModal and explicitly clicked "Print
  // label"; this is what that click does, then opens the label in a new
  // tab immediately (see Picking.tsx's identical handlePrintLabel doc on
  // why the blank tab opens synchronously, before either await).
  async function handlePrintLabel() {
    if (!token || !detail || !shippingConnection || !pendingRecipient) return
    const input = { carrier: shipping.carrierFor(pendingCarrier), recipient: pendingRecipient }
    const tab = window.open('', '_blank')
    let shipment
    try {
      if (shipping.capabilities.exportsOrders) {
        await shippingApi.exportMyParcelOrder(token, shippingConnection.id, detail.sales_order.id, input)
      }
      shipment = await shippingApi.createShipment(token, {
        ...input, package_type: pendingPackageType ?? shipping.defaultPackageType, connection_id: shippingConnection.id, sales_order_id: detail.sales_order.id,
        insure: shipping.insureChoice,
      })
    } catch (err) {
      tab?.close()
      throw err
    }
    setLabelStep(null)
    setCreatedShipmentId(shipment.id)
    try {
      setLabelTab(await loadShipmentLabelIntoTab(tab, token, shipment.id, labelSize))
    } catch (err) {
      setActionError(apiErrorText(err) ?? t('detail.failedLoadLabel'))
    }
    refreshActivities()
    loadShipments()
  }

  async function handlePrintOwnLabel(label?: OwnLabelRequest) {
    if (!token || !detail) return
    setLabelStep(null)
    await printOwnDeliveryLabel(token, detail.sales_order.id, labelSize, { onCreated: setCreatedShipmentId, onOpened: setLabelTab, onError: setActionError }, label)
    refreshActivities()
    loadShipments()
  }

  if (printMode && detail) {
    return <PickingListPrintView order={detail.sales_order} lineItems={detail.line_items} onClose={() => setPrintMode(null)} />
  }

  async function handleStatusChange(status: SalesOrderStatus) {
    setSavingStatus(true)
    setActionError('')
    try {
      await update({ status })
    } catch (err) {
      setActionError(apiErrorText(err) ?? t('detail.failedUpdateStatus'))
    } finally {
      setSavingStatus(false)
    }
  }

  async function handleDelete() {
    if (!detail) return
    if (!(await confirm({ title: t('detail.deleteTitle', { number: detail.sales_order.number || detail.sales_order.external_order_id }), message: t('detail.deleteMessage'), confirmLabel: t('detail.deleteConfirm'), destructive: true }))) return
    setDeleting(true)
    setActionError('')
    try {
      await remove()
      onClose()
    } catch (err) {
      setActionError(apiErrorText(err) ?? t('detail.failedDelete'))
      setDeleting(false)
    }
  }

  return (
    <div className="flex flex-col h-full">
      <div className="flex flex-wrap items-end justify-between gap-4 px-6 pt-4 pb-5 border-b border-line bg-surface shrink-0">
        <div>
          <button
            onClick={onClose}
            className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 transition-colors mb-1"
          >
            <ArrowLeft size={11} /> {t('detail.back')}
          </button>
          <h1 className="text-2xl font-bold tracking-tight text-ink leading-tight flex flex-wrap items-center gap-2.5">
            {detail ? `#${detail.sales_order.number || detail.sales_order.external_order_id}` : t('detail.title')}
            {detail && (
              <span className="px-2 py-0.5 rounded-md border border-line text-2xs font-semibold caps-label-wide text-ink-3">{channelLabel(detail.sales_order.source)}</span>
            )}
            {detail?.sales_order.needs_stock_review && (
              <span className="px-2 py-0.5 rounded-md text-2xs font-semibold bg-warning/10 text-warning">{t('detail.stockIssue')}</span>
            )}
            {detail?.sales_order.needs_sku_review && (
              <span className="px-2 py-0.5 rounded-md text-2xs font-semibold bg-warning/10 text-warning">{t('detail.unmatchedSku')}</span>
            )}
          </h1>
          {detail && (detail.sales_order.quote_id || detail.sales_order.ship_by_date) && (
            <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-2xs text-ink-3">
              {detail.sales_order.quote_id && (
                <EntityLink type="quote" id={detail.sales_order.quote_id} className="inline-flex items-center gap-1 text-accent hover:underline">
                  <FileText size={11} /> {t('detail.fromQuote')}
                </EntityLink>
              )}
              {detail.sales_order.ship_by_date && (
                <span><span className="font-semibold caps-label text-ink-4">{t('detail.shipBy')}</span> <span className="text-ink">{formatDate(detail.sales_order.ship_by_date)}</span></span>
              )}
            </div>
          )}
          <UnfinishedPackingNotice sessionId={detail?.unfinished_packing_id} />
        </div>
        {detail && (
          <div className="flex flex-wrap items-center gap-2">
            {canEditOrder(detail.sales_order) && (
              <Link
                to={`/sales-orders/${encodeURIComponent(detail.sales_order.id)}/edit`}
                className="flex items-center gap-1.5 h-8 px-3 whitespace-nowrap rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors"
              >
                <Pencil size={13} /> {t('detail.edit')}
              </Link>
            )}
            <MarkPaidButton order={detail.sales_order} onMarkPaid={async () => { await markPaid(); refreshActivities() }} onError={setActionError} />
            <OrderInvoiceButton salesOrderId={detail.sales_order.id} />
            <OrderDocumentMenus token={token ?? ''} order={detail.sales_order} onPickingList={() => setPrintMode('picking-list')}
              onCancel={['cancelled', 'completed', 'refunded'].includes(detail.sales_order.status) ? undefined : async () => { await update({ status: 'cancelled' }) }}
              onSent={() => setSendsVersion(v => v + 1)} />
            {shipping.canCreateLabel && !createdShipmentId && (
              <button
                onClick={handleCreateLabelClick}
                title={t('detail.createLabelTitle')}
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover text-xs font-semibold text-white transition-colors"
              >
                {t('detail.createLabel')}
              </button>
            )}
            {createdShipmentId && (
              <button
                onClick={() => createdShipmentId && handleOpenLabel(createdShipmentId)}
                title={t('detail.printLabelTitle')}
                className="flex items-center gap-1.5 h-8 px-3 whitespace-nowrap rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors"
              >
                {/* auto_print_enabled already opened the print view once on
                    creation -- this button is then for re-printing (paper
                    jam, dismissed dialog, etc), not the first print. */}
                <Printer size={13} /> {autoPrintEnabled ? t('detail.retryPrint') : t('detail.printLabel')}
              </button>
            )}
            <select
              value={detail.sales_order.status}
              disabled={savingStatus}
              onChange={e => handleStatusChange(e.target.value as SalesOrderStatus)}
              className={clsx(
                'h-8 px-2.5 rounded-md text-xs font-semibold border border-line outline-none focus-visible:ring-2 focus-visible:ring-focus/60 cursor-pointer disabled:opacity-50',
                'bg-raised text-ink',
              )}
            >
              {STATUS_OPTIONS.map(s => <option key={s} value={s}>{salesOrderStatusLabel(s)}</option>)}
            </select>
            {/* Destructive, so it stands apart from the everyday actions. */}
            <span aria-hidden className="w-px h-6 bg-line mx-2" />
            <button aria-label={t('detail.delete')}
              onClick={handleDelete}
              disabled={deleting}
              title={t('detail.delete')}
              className="group w-8 h-8 flex items-center justify-center rounded-md border border-line hover:border-danger/50 hover:bg-danger/10 disabled:opacity-50 transition-colors"
            >
              <Trash2 size={14} className="text-ink-3 group-hover:text-danger" />
            </button>
          </div>
        )}
      </div>

      <div className="flex-1 overflow-y-auto">
        <div className="max-w-6xl mx-auto p-6 space-y-6">
          {loading && <p className="text-xs text-ink-4">{t('common:status.loading')}</p>}
          {(error || actionError) && <p className="text-xs text-danger bg-red-50 dark:bg-red-500/10 rounded-lg px-2 py-1.5">{error || actionError}</p>}

          {detail && <FulfilmentLegs order={detail.sales_order} />}

          {detail && (
            <div className="grid grid-cols-1 lg:grid-cols-[minmax(0,1fr)_320px] gap-5 items-start">
              {/* Main column */}
              <div className="space-y-5 min-w-0">
                <OrderSheet token={token ?? ''} order={detail.sales_order} lines={detail.line_items} changesByLine={changesByLine.byLine}
                  onChangeCustomer={async id => { await update(orderCustomerChange(await getCustomer(token ?? '', id))) }}>
                  <NotAddedExtras changes={changesByLine.notAdded} />
                  {lineChangesError && <p className="text-2xs text-danger">{lineChangesError}</p>}
                </OrderSheet>

                {shipments.length > 0 && token && (
                  <div className="rounded-lg border border-line bg-raised shadow-panel p-4 space-y-3 text-xs">
                    <h3 className="caps-label-widest text-2xs font-bold text-ink">{t('detail.shipments')}</h3>
                    {shipments.map(s => <ShipmentTrackingSection key={s.id} token={token} shipment={s} onCancelled={loadShipments} />)}
                  </div>
                )}

                {isBolOrder && (BOL_SHIPPED_STATUSES.includes(detail.sales_order.status) || bolConfirmations.confirmations.length > 0) && (
                  <BolConfirmationCard confirmations={bolConfirmations.confirmations} error={bolConfirmations.error} />
                )}

                {activities.length > 0 && (
                  <div className="rounded-lg border border-line bg-raised shadow-panel p-4 space-y-2 text-xs">
                    <h3 className="caps-label-widest text-2xs font-bold text-ink">{t('detail.timeline')}</h3>
                    {activities.map(a => (
                      <div key={a.id} className="flex justify-between gap-3 text-ink-3">
                        <span className="text-ink">{activityText(t, a)}</span>
                        <span className="shrink-0">{formatDateTime(a.created_at)}</span>
                      </div>
                    ))}
                  </div>
                )}

                <SentMessagesCard filter={{ sales_order_id: detail.sales_order.id }} version={sendsVersion}
                  className="rounded-lg border border-line bg-raised shadow-panel p-4 space-y-2 text-xs" />
              </div>

              {/* Aside column: what the shop sees but the customer does not */}
              <div className="space-y-5 min-w-0 lg:sticky lg:top-0">
                <OrderPaymentCard order={detail.sales_order} onRemovePayment={async () => { await removePayment(); refreshActivities() }} onError={setActionError} />
                {ownDelivery && <LocalDeliveryCard delivery={detail.sales_order.local_delivery ?? null} />}
                <SalesOrderPaymentsCard payments={detail.payments ?? []} currency={detail.sales_order.currency_code} />
                <OrderRefundsCard order={detail.sales_order} refunds={detail.refunds ?? []}
                  onMarkPaid={async (refundId, input) => { await markRefundPaid(refundId, input); refreshActivities() }}
                  onChanged={async () => { await refresh(); refreshActivities() }}
                  invoiceIssued={refundCredit.invoiceIssued} onMakeCreditNote={refundCredit.make} />
                <OrderLayoutCard token={token ?? ''} order={detail.sales_order} />
                <CustomFieldsPanel token={token ?? ''} entity="sales_order" entityId={detail.sales_order.id}
                  className="rounded-lg border border-line bg-raised shadow-panel p-4" />
                <OrderSends token={token ?? ''} orderId={detail.sales_order.id} version={String(sendsVersion)} />
                <div className="rounded-lg border border-line bg-raised shadow-panel p-4 space-y-2 text-xs">
                  <div className="flex items-center justify-between">
                    <h3 className="caps-label-widest text-2xs font-bold text-ink">{t('detail.notes')}</h3>
                    {!editingNote && (
                      <button
                        onClick={startEditingNote}
                        title={t('detail.editNotes')}
                        aria-label={t('detail.editNotes')}
                        className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover transition-colors"
                      >
                        <Edit3 size={12} className="text-ink-3" />
                      </button>
                    )}
                  </div>
                  {editingNote ? (
                    <div className="space-y-2">
                      <label htmlFor="sales-order-note" className="sr-only">{t('detail.notes')}</label>
                      <textarea
                        id="sales-order-note"
                        value={noteDraft}
                        onChange={e => setNoteDraft(e.target.value)}
                        rows={3}
                        className="w-full px-2 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus"
                      />
                      <div className="flex items-center gap-2">
                        <button
                          onClick={saveNote}
                          disabled={savingNote}
                          className="px-2.5 py-1 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover transition-colors disabled:opacity-50"
                        >
                          {t('detail.saveNote')}
                        </button>
                        <button
                          onClick={() => setEditingNote(false)}
                          disabled={savingNote}
                          className="px-2.5 py-1 rounded-lg border border-line text-xs font-medium text-ink-2 hover:bg-hover transition-colors disabled:opacity-50"
                        >
                          {t('common:actions.cancel')}
                        </button>
                      </div>
                    </div>
                  ) : detail.sales_order.customer_note ? (
                    <p className="text-ink whitespace-pre-wrap">{detail.sales_order.customer_note}</p>
                  ) : (
                    <p className="text-ink-4">{t('detail.noNotes')}</p>
                  )}
                </div>
              </div>
            </div>
          )}
        </div>
      </div>

      {labelStep === 'address' && detail && (
        <LabelAddressStep
          shipping={shipping}
          onPrintOwn={handlePrintOwnLabel}
          token={token ?? ''}
          initialAddress={detail.sales_order.shipping}
          fallbackEmail={detail.sales_order.billing?.email}
          initialRecipient={pendingRecipient ?? undefined}
          initialCarrier={pendingCarrier ?? undefined}
          initialPackageType={pendingPackageType ?? undefined}
          defaultCarrier={shipping.defaultCarrier}
          defaultPackageType={shipping.defaultPackageType}
          onNext={({ carrier, packageType, recipient }) => { setPendingCarrier(carrier); setPendingPackageType(packageType); setPendingRecipient(recipient); setLabelStep('preview') }}
          onClose={() => setLabelStep(null)}
        />
      )}
      {labelStep === 'preview' && pendingRecipient && (
        <LabelPreviewModal
          recipient={pendingRecipient}
          carrier={shipping.carrierFor(pendingCarrier)}
          packageType={pendingPackageType ?? shipping.defaultPackageType}
          insured={shipping.insuranceFor(pendingCarrier, pendingPackageType ?? shipping.defaultPackageType).insured}
          providerName={shippingConnection ? providerLabel(shippingConnection.provider) : undefined}
          showCarrier={hasCarrierChoice}
          labelSize={labelSize}
          onLabelSizeChange={setLabelSize}
          onBack={() => setLabelStep('address')}
          onPrint={handlePrintLabel}
          onClose={() => setLabelStep(null)}
        />
      )}
      {labelTab && (
        <LabelOpenedNotice onPrint={() => labelTab.print()} onDismiss={() => setLabelTab(null)} />
      )}
      {existingShipment && token && (
        <ExistingShipmentConfirmModal
          token={token}
          shipment={existingShipment}
          onCancel={() => setExistingShipment(null)}
          onReprint={() => {
            setCreatedShipmentId(existingShipment.id)
            handleOpenLabel(existingShipment.id)
            setExistingShipment(null)
          }}
          onCreateNew={() => {
            setExistingShipment(null)
            setLabelStep('address')
          }}
        />
      )}
      {confirmDialog}
    </div>
  )
}
