import { shipmentCarrierLabel } from '../../shipping/carrierLabel'
import type { PackedLabel } from '../../oms/types'

// A label's carrier as people know it; the id for one this frontend
// doesn't list.
export function carrierLabel(carrier: number): string {
  return shipmentCarrierLabel(carrier) ?? `#${carrier}`
}

// What a packed order's label row says: carrier and barcode, the carrier
// alone while the barcode isn't in yet.
export function packedLabelText(label: PackedLabel): string {
  const carrier = carrierLabel(label.carrier)
  return label.barcode ? `${carrier} · ${label.barcode}` : carrier
}
