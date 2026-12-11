import i18next from 'i18next'
import { CARRIERS } from './types'

// The shop's own delivery as a shipment carrier (backend
// shippingDomain.CarrierOwnDelivery): a reserved id MyParcel never uses.
// Not in CARRIERS, which lists the carriers a label can be bought from.
export const OWN_DELIVERY_CARRIER = 9001

// A shipment's carrier as people know it; null for an id not known here.
export function shipmentCarrierLabel(carrier: number): string | null {
  if (carrier === OWN_DELIVERY_CARRIER) return i18next.t('shipping:ownDeliveryCarrier')
  return CARRIERS.find(c => c.id === carrier)?.label ?? null
}
