import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import * as shippingApi from './api'
import { cancelOutcomeText, outcomeOfCancelResult } from './cancelOutcomeText'
import { shipmentCarrierCapabilities } from './carrierLabel'
import { useConfirm } from '../components/common/useConfirm'
import { apiErrorText } from '../api/apiErrorText'

// The label a Delete label button acts on.
export interface ActiveLabel {
  id: string
  carrier: number
}

interface Options {
  token: string
  // Called once the label is cancelled: the caller forgets it (and reads
  // its list again), so Create label makes a new one straight away.
  onDeleted: () => void
}

// Delete label: asks first ("Cancel this label?"), cancels the shipment
// (on the carrier too when it allows), then says what happened the same
// way the order page does (own delivery: "Label cancelled.").
export function useDeleteLabel({ token, onDeleted }: Options) {
  const { t } = useTranslation('shipping')
  const { confirm, confirmDialog } = useConfirm()
  const [deleting, setDeleting] = useState(false)
  const [outcome, setOutcome] = useState('')
  const [error, setError] = useState('')

  const deleteLabel = useCallback(async (label: ActiveLabel) => {
    const own = !shipmentCarrierCapabilities(label.carrier).outside
    const ok = await confirm({
      title: t('deleteLabel.title'), message: own ? t('deleteLabel.messageOwn') : t('deleteLabel.message'),
      confirmLabel: t('deleteLabel.confirm'), destructive: true,
    })
    if (!ok) return
    setDeleting(true)
    setError('')
    setOutcome('')
    try {
      const result = await shippingApi.cancelShipment(token, label.id)
      setOutcome(cancelOutcomeText(t, outcomeOfCancelResult(result), result.message, label.carrier))
      onDeleted()
    } catch (err) {
      setError(apiErrorText(err) ?? t('deleteLabel.failed'))
    } finally {
      setDeleting(false)
    }
  }, [token, confirm, t, onDeleted])

  const reset = useCallback(() => { setOutcome(''); setError('') }, [])

  return { deleteLabel, deleting, outcome, error, reset, confirmDialog }
}

// The order's active label (not cancelled), read again whenever version
// changes; null while unknown or when it has none.
export function useActiveLabel(token: string, salesOrderId: string | null, version: unknown): ActiveLabel | null {
  const [active, setActive] = useState<ActiveLabel | null>(null)
  useEffect(() => {
    setActive(null)
    if (!token || !salesOrderId) return
    let cancelled = false
    Promise.resolve()
      .then(() => shippingApi.listShipmentsForOrder(token, salesOrderId))
      .then(list => {
        const s = list.find(x => !x.cancelled_at)
        if (!cancelled) setActive(s ? { id: s.id, carrier: s.carrier } : null)
      })
      .catch(err => { console.warn('useActiveLabel: shipments lookup failed, no Delete label button', err) })
    return () => { cancelled = true }
  }, [token, salesOrderId, version])
  return active
}
