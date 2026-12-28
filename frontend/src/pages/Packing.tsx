import { useState } from 'react'
import { Package } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { SessionErrorPanel } from '../oms/SessionErrorPanel'
import { PackingOrderQueue } from '../packing/PackingOrderQueue'
import { PackedOrdersSection } from '../packing/packed/PackedOrdersSection'
import { PickListPrintView } from '../packing/PickListPrintView'
import { canTakeOverLocks } from '../packing/lockDisplay'
import { usePackingQueue } from '../oms/hooks/usePackingQueue'
import { useQueueView, type QueueTab } from '../oms/queueView/useQueueView'
import { QUEUE_PARAM } from '../oms/queueView/queueView'
import { useMemberNames } from '../team/hooks/useMemberNames'
import { useOrderCouriers } from '../deliveries/couriers/useOrderCouriers'
import { useQueryString } from '../routing/useQueryState'
import * as packingApi from '../scanner/api'
import { StockShortfallDialog } from '../scanner/StockShortfallDialog'
import { LineChangePanel } from '../packing/LineChangePanel'
import { AddItemPanel } from '../packing/AddItemPanel'
import { PACKING_PATH, usePackingSession } from '../packing/usePackingSession'
import { usePackActions } from '../packing/usePackActions'
import { usePackingFinish } from '../packing/usePackingFinish'
import { usePackingCustomerMessage } from '../packing/customerMessage/usePackingCustomerMessage'
import { useShippingLabel } from '../packing/useShippingLabel'
import { packProgress } from '../packing/packProgress'
import { ShippingLabelButton } from '../packing/ShippingLabelButton'
import { DeleteLabelButton, DeleteLabelOutcome } from '../packing/DeleteLabelButton'
import { useActiveLabel, useDeleteLabel } from '../shipping/useDeleteLabel'
import { ShippingLabelFlow } from '../packing/ShippingLabelFlow'
import { PackingDoneView } from '../packing/PackingDoneView'
import { PackingReviewView } from '../packing/PackingReviewView'
import { PackingSessionHeader } from '../packing/PackingSessionHeader'
import { PackingLockBanner } from '../packing/PackingLockBanner'
import { PackScanInput } from '../packing/PackScanInput'
import { PackProgressBar } from '../packing/PackProgressBar'
import { PackLineItemList } from '../packing/PackLineItemList'
import { packingChanges, settlesMoney } from '../scanner/packLineBreakdown'
import { PackAddedItemsList } from '../packing/PackAddedItemsList'
import { searchSKUCandidates } from '../pms/searchCandidates'
import { PackScanLog } from '../packing/PackScanLog'
import { ScanErrorDialog, ResetSessionDialog } from '../packing/PackingDialogs'

// Each open session has its own URL (/packing/:sessionId) -- see
// usePackingSession. The page wires the session, its actions, finishing and
// the shipping label flow into the queue + pack area + side panels.
export default function Packing() {
  const { token, user } = useAuth()
  const navigate = useNavigate()
  const { t } = useTranslation(['packing', 'common'])
  // ?pick=<id,id> shows the multi-order pick list. Opening pushes (Back
  // closes it, refresh keeps it); the Close button replaces, so closing
  // doesn't leave a Back step that reopens it.
  const [pickParam, setPickParam] = useQueryString('pick', { history: 'push' })
  const [, clearPickParam] = useQueryString('pick')
  const pickIds = pickParam ? pickParam.split(',').filter(Boolean) : []

  // Regular / Frozen queue tabs (?queue=frozen), split while the shop has
  // Deliveries (cold chain) on; Packed (?queue=packed) lists what's done.
  const queueView = useQueueView({ withPacked: true })
  const showPacked = queueView.tab === 'packed'
  // No token: the queue isn't read while the Packed tab shows.
  const queue = usePackingQueue(showPacked ? '' : token ?? '', queueView.view, queueView.day)
  const nameFor = useMemberNames(token ?? '')
  // Frozen tab (only offered with Deliveries on): who delivers each order.
  const onFrozen = queueView.view === 'frozen' && !showPacked
  const orderCouriers = useOrderCouriers(token ?? '', onFrozen ? queue.entries.map(e => e.sales_order.id) : [], onFrozen)
  const isAdmin = canTakeOverLocks(user?.role)

  // The hooks below reference each other's state; these run from event
  // handlers/effects only, after every hook has been called.
  const pack = usePackingSession({
    token, me: user?.user_id ?? '',
    onSelect: () => { finish.clearResult(); actions.closeLine() },
    onCleared: () => { finish.clear(); actions.closeLine(); label.clear() },
  })
  const { activeOrder, session, error, readOnly } = pack
  // The Packed tab is a list of its own: it closes the open order.
  function setTab(tab: QueueTab) {
    if (tab === 'packed' && pack.urlSessionId) navigate(`${PACKING_PATH}?${QUEUE_PARAM}=${tab}`)
    else queueView.setTab(tab)
  }
  const actions = usePackActions({ token, session, loadSession: pack.loadSession, setError: pack.setError })
  const finish = usePackingFinish({
    token, session, loadSession: pack.loadSession, setError: pack.setError,
    // Reload the session too: the done view lists the changes as applied
    // -- a replacement shipped without is not one.
    closePanels: actions.closePanels,
    onCompleted: async () => { await Promise.all([queue.refresh(), session ? pack.loadSession(session.session.id) : undefined]) },
    customerMessage: () => customerMessage.choice(),
  })
  const reviewChanges = packingChanges(session?.line_items ?? [], session?.scans ?? [], session?.skus)
  const customerMessage = usePackingCustomerMessage(
    token ?? '', session?.session.id ?? '',
    !!session && finish.confirmingFinish && !finish.completeResult && (reviewChanges.replaced.length > 0 || settlesMoney(reviewChanges)),
  )
  // Before packing is finished, making the label is working the order --
  // take the lock first. Once packing is complete there's no session left
  // to claim (completeResult is set but the loaded session still says
  // in_progress).
  const label = useShippingLabel({
    token, activeOrder, onError: pack.setError,
    beforeCreate: async () => (session && !finish.completeResult && session.session.status !== 'completed') ? pack.claim() : true,
  })

  // The order's active label (made now or before): Print label prints it,
  // Delete label cancels it so Create label makes a new one.
  const [labelVersion, setLabelVersion] = useState(0)
  const activeLabel = useActiveLabel(token ?? '', activeOrder?.id ?? null, `${label.createdShipmentId}|${labelVersion}`)
  const deleteLabel = useDeleteLabel({ token: token ?? '', onDeleted: () => { label.clear(); setLabelVersion(v => v + 1) } })

  function labelButton(className: string) {
    return (
      <>
        <ShippingLabelButton
          createdShipmentId={label.createdShipmentId ?? activeLabel?.id ?? null} autoPrintEnabled={label.autoPrintEnabled && !!label.createdShipmentId} canCreate={label.canCreateLabel}
          onOpen={label.openLabel} onCreate={() => { deleteLabel.reset(); void label.createLabel() }} className={className}
        />
        {activeLabel && <DeleteLabelButton onClick={() => void deleteLabel.deleteLabel(activeLabel)} busy={deleteLabel.deleting} className={`${className} !text-danger`} />}
        <DeleteLabelOutcome outcome={deleteLabel.outcome} error={deleteLabel.error} />
      </>
    )
  }

  const progress = packProgress(session)
  const { completeResult, confirmingFinish } = finish
  const packLine = actions.packLine

  if (token && pickIds.length > 0) {
    return <PickListPrintView token={token} orderIds={pickIds} onClose={() => clearPickParam(null)} />
  }

  if (token && showPacked && !pack.urlSessionId) {
    return <PackedOrdersSection token={token} queueView={queueView} nameFor={nameFor} />
  }

  return (
    <div className="flex h-full">
      <PackingOrderQueue
        entries={queue.entries} loading={queue.loading} error={queue.error}
        currentUserId={user?.user_id ?? ''} isAdmin={isAdmin} nameFor={nameFor}
        activeOrderId={activeOrder?.id ?? null} activeInProgress={session?.session.status === 'in_progress'}
        onSelect={pack.selectOrder} onOpenPickList={ids => setPickParam(ids.join(','))} queueView={{ ...queueView, setTab }}
        couriers={onFrozen ? { token: token ?? '', ...orderCouriers } : undefined} summary={queue}
      />

      {/* Main pack area */}
      <div className="flex-1 flex flex-col overflow-hidden">
        {!activeOrder && !((pack.urlSessionId || pack.orderToStart) && (pack.sessionLoading || error)) && (
          <div className="flex-1 flex flex-col items-center justify-center text-ink-4">
            <Package size={32} className="mb-3 opacity-40" />
            <p className="text-sm">{t('page.selectOrder')}</p>
          </div>
        )}

        {!session && !pack.sessionLoading && error && <SessionErrorPanel error={error} onBack={pack.backToOrders} />}

        {(activeOrder || pack.urlSessionId || pack.orderToStart) && pack.sessionLoading && !session && (
          <div className="flex-1 flex items-center justify-center text-ink-4 text-sm">{t('common:status.loading')}</div>
        )}

        {activeOrder && completeResult && (
          <PackingDoneView
            token={token ?? ''} order={activeOrder} missingItems={completeResult.missing_items} onBack={pack.backToOrders}
            changes={packingChanges(session?.line_items ?? [], session?.scans ?? [], session?.skus)}
            labelAction={labelButton('mt-5 px-4 py-2 rounded-lg bg-fill text-ink-2 text-xs font-medium hover:bg-hover transition-colors')}
          />
        )}

        <ShippingLabelFlow token={token} activeOrder={activeOrder} label={label} />
        {deleteLabel.confirmDialog}

        {activeOrder && session && confirmingFinish && !completeResult && (
          <PackingReviewView
            token={token ?? ''} order={activeOrder} session={session} error={error} completing={finish.completing} customerMessage={customerMessage}
            labelAction={labelButton('w-full py-2.5 rounded-xl bg-fill text-ink-2 text-sm font-medium hover:bg-hover transition-colors')}
            onConfirm={() => finish.complete()} onBack={finish.cancelFinish}
          />
        )}

        {activeOrder && session && !completeResult && !confirmingFinish && (
          <>
            <PackingSessionHeader
              order={activeOrder} readOnly={readOnly}
              showCreateLabel={label.canCreateLabel && !label.createdShipmentId} onCreateLabel={label.createLabel}
              onAddItem={actions.openAddItem} onStartOver={finish.openResetConfirm} onComplete={finish.startFinish}
            />

            {pack.heldByOther && (
              <PackingLockBanner
                holderId={pack.heldByOther} holderName={nameFor(pack.heldByOther)} lockedSince={session.session.locked_since}
                canTakeOver={isAdmin} onTakeOver={pack.takeOver}
              />
            )}

            <PackScanInput
              inputRef={actions.codeRef} code={actions.code} onChange={actions.setCode} onSubmit={actions.submitScan} error={error}
              disabled={actions.busy || readOnly || !!packLine || actions.addItemOpen || !!actions.scanErrorAlert}
            />

            <PackProgressBar packedItems={progress.packedItems} totalItems={progress.totalItems} percent={progress.percent} allPacked={progress.allPacked} />

            <PackLineItemList
              token={token ?? ''} sessionId={session.session.id} lineItems={session.line_items} packedByLineItem={progress.packedByLineItem}
              scans={session.scans} skus={session.skus} readOnly={readOnly} onOpenLine={actions.openLine}
            />
            <PackAddedItemsList
              token={token ?? ''} scans={session.scans} skus={session.skus ?? []} currency={activeOrder?.currency_code ?? 'EUR'}
              readOnly={readOnly} onRemove={actions.deleteScan}
            />

            <PackScanLog scans={session.scans} onDelete={actions.deleteScan} />
          </>
        )}
      </div>

      {packLine && (
        <LineChangePanel
          key={packLine.lineItem.id}
          lineItem={packLine.lineItem} coveredSoFar={packLine.packedSoFar} busy={actions.busy}
          scans={(session?.scans ?? []).filter(sc => sc.line_item_id === packLine.lineItem.id)}
          onDeleteScan={id => { actions.closeLine(); actions.deleteScan(id) }}
          onPack={actions.confirmPack} onSubstitute={actions.confirmSubstitute} onRefund={actions.confirmRefund} onClose={actions.closeLine}
        />
      )}

      {actions.addItemOpen && session && token && (
        <AddItemPanel
          busy={actions.busy}
          resolveCode={c => packingApi.resolvePackScanCode(token, session.session.id, c)}
          search={q => searchSKUCandidates(token ?? '', q)}
          onAdd={actions.confirmAddItem} onClose={actions.closeAddItem}
        />
      )}

      {finish.stockShortfalls && (
        <StockShortfallDialog
          shortfalls={finish.stockShortfalls} submitting={finish.completing}
          onConfirm={resolutions => finish.complete(resolutions)} onCancel={finish.cancelShortfalls}
        />
      )}

      {actions.scanErrorAlert && <ScanErrorDialog message={actions.scanErrorAlert} onDismiss={actions.dismissScanError} />}

      {finish.resetConfirmOpen && (
        <ResetSessionDialog resetting={finish.resetting} onCancel={finish.closeResetConfirm} onConfirm={finish.resetSession} />
      )}
    </div>
  )
}
