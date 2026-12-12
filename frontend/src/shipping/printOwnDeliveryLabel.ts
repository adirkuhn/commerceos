import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import * as shippingApi from './api'
import { loadShipmentLabelIntoTab } from './openLabel'
import type { OwnLabelRequest } from './types'
import type { LabelSize } from './useLabelConnection'

interface OwnLabelCallbacks {
  onCreated: (shipmentId: string) => void
  onOpened: (tab: Window | null) => void
  onError: (message: string) => void
}

// Makes the shop's own label for an order and opens it in a new tab. The
// label prints the address staff confirmed (label.recipient; the order's
// own without one) and the order's appointment, one page per package
// (label.packages); an order that already has one gets that one back. No
// carrier is called.
export async function printOwnDeliveryLabel(token: string, orderId: string, labelSize: LabelSize, { onCreated, onOpened, onError }: OwnLabelCallbacks, label?: OwnLabelRequest) {
  const tab = window.open('', '_blank')
  let shipment
  try {
    shipment = await shippingApi.createOwnDeliveryLabel(token, orderId, label)
  } catch (err) {
    tab?.close()
    onError(apiErrorText(err) ?? i18next.t('packing:errors.ownLabel'))
    return
  }
  onCreated(shipment.id)
  try {
    onOpened(await loadShipmentLabelIntoTab(tab, token, shipment.id, labelSize))
  } catch (err) {
    onError(apiErrorText(err) ?? i18next.t('packing:errors.loadLabel'))
  }
}
