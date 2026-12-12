import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { guessCarrierFromShippingMethod } from '../shipping/carrierGuess'
import { LabelAddressStep } from '../shipping/LabelAddressStep'
import { LabelPreviewModal } from '../shipping/LabelPreviewModal'
import { ExistingShipmentConfirmModal } from '../shipping/ExistingShipmentConfirmModal'
import { LabelOpenedNotice } from '../shipping/LabelOpenedNotice'
import { providerLabel } from '../webhooks/providerLabel'
import type { SalesOrder } from '../oms/types'
import type { PackingLabelFlow } from './usePackingLabel'
import { useActiveLabel, useDeleteLabel } from '../shipping/useDeleteLabel'
import { DeleteLabelButton, DeleteLabelOutcome } from '../packing/DeleteLabelButton'

interface PackingLabelModalsProps {
  token: string
  order: SalesOrder
  label: PackingLabelFlow
}

// Whichever step of the label flow is open: address, preview, the
// "label opened" notice, or the already-has-a-shipment confirm.
export function PackingLabelModals({ token, order, label }: PackingLabelModalsProps) {
  const { labelStep, pendingRecipient, pendingCarrier, pendingPackageType, labelTab, existingShipment, shipping } = label
  const { hasCarrierChoice } = shipping.capabilities
  return (
    <>
      {labelStep === 'address' && (
        <LabelAddressStep
          shipping={shipping}
          onPrintOwn={label.printOwnLabel}
          token={token}
          initialAddress={order.shipping}
          fallbackEmail={order.billing?.email}
          connectionId={shipping.connection?.id}
          initialRecipient={pendingRecipient ?? undefined}
          initialCarrier={pendingCarrier ?? undefined}
          initialPackageType={pendingPackageType ?? undefined}
          defaultCarrier={hasCarrierChoice ? guessCarrierFromShippingMethod(order.shipping_method_title, order.shipping_method, shipping.defaultCarrier) : shipping.defaultCarrier}
          defaultPackageType={shipping.defaultPackageType}
          onNext={label.confirmAddress}
          onClose={() => label.setLabelStep(null)}
        />
      )}
      {labelStep === 'preview' && pendingRecipient && (
        <LabelPreviewModal
          recipient={pendingRecipient}
          carrier={shipping.carrierFor(pendingCarrier)}
          packageType={pendingPackageType ?? shipping.defaultPackageType}
          insured={shipping.insuranceFor(pendingCarrier, pendingPackageType ?? shipping.defaultPackageType).insured}
          providerName={shipping.connection ? providerLabel(shipping.connection.provider) : undefined}
          showCarrier={hasCarrierChoice}
          labelSize={label.labelSize}
          onLabelSizeChange={label.setLabelSize}
          onBack={() => label.setLabelStep('address')}
          onPrint={label.printLabel}
          onClose={() => label.setLabelStep(null)}
        />
      )}
      {labelTab && (
        <LabelOpenedNotice onPrint={() => labelTab.print()} onDismiss={() => label.setLabelTab(null)} />
      )}
      {existingShipment && (
        <ExistingShipmentConfirmModal
          token={token}
          shipment={existingShipment}
          onCancel={() => label.setExistingShipment(null)}
          onReprint={label.reprintExisting}
          onCreateNew={label.createNewOverExisting}
        />
      )}
    </>
  )
}

const labelButtonClass = 'w-full py-2.5 rounded-xl bg-night-800 border border-night-700 text-gray-200 text-sm font-medium hover:border-accent transition-colors'

// The label buttons shared by the review and done screens: create one, or
// print the order's active label (made now or before) and delete it.
export function PackingLabelButton({ token, orderId, label }: { token: string; orderId: string; label: PackingLabelFlow }) {
  const { t } = useTranslation('scanner')
  const [version, setVersion] = useState(0)
  const active = useActiveLabel(token, orderId, `${label.createdShipmentId}|${version}`)
  const del = useDeleteLabel({ token, onDeleted: () => { label.forget(); setVersion(v => v + 1) } })
  const shipmentId = label.createdShipmentId ?? active?.id ?? null
  return (
    <>
      {shipmentId ? (
        <button type="button" onClick={() => label.openLabel(shipmentId)} className={labelButtonClass}>
          {label.autoPrintEnabled && label.createdShipmentId ? t('label.retryPrint') : t('label.print')}
        </button>
      ) : label.canCreateLabel ? (
        <button type="button" onClick={() => { del.reset(); void label.createLabel() }} className={labelButtonClass}>
          {t('label.create')}
        </button>
      ) : null}
      {active && <DeleteLabelButton onClick={() => void del.deleteLabel(active)} busy={del.deleting} className={`${labelButtonClass} !text-red-400`} />}
      <DeleteLabelOutcome outcome={del.outcome} error={del.error} />
      {del.confirmDialog}
    </>
  )
}
