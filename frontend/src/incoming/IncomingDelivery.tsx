import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useMoneyFormat } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listIncomingDeliveries, setIncomingDelivery } from './api'
import type { IncomingDelivery as Delivery, IncomingDocument } from './types'

interface Props {
  token: string
  doc: IncomingDocument
  draft: boolean
  /** Called with the linked delivery (null when unlinked) once saved. */
  onChange: (deliveryId: string | null) => void
}

/**
 * Which delivery of its purchase order an invoice is for. The books clear
 * goods received against that delivery alone, so a price charged over or
 * under what it came in at is a price difference on this invoice.
 */
export function IncomingDelivery({ token, doc, draft, onChange }: Props) {
  const { t } = useTranslation('incoming')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const [list, setList] = useState<Delivery[] | null>(null)
  const [error, setError] = useState('')
  const orderId = doc.purchase_order_id

  useEffect(() => {
    if (!orderId) return
    let live = true
    listIncomingDeliveries(token, doc.id).then(l => { if (live) setList(l) }).catch(() => { if (live) setList([]) })
    return () => { live = false }
  }, [token, doc.id, orderId])

  if (!orderId) return null

  const pick = async (value: string) => {
    setError('')
    try {
      const d = await setIncomingDelivery(token, doc.id, value || null)
      onChange(d.delivery_id ?? null)
    } catch (e) {
      setError(apiErrorText(e) ?? (e instanceof Error ? e.message : String(e)))
    }
  }

  const label = (d: Delivery) => {
    const text = t('doc.deliveryOption', {
      date: d.arrived_at ? formatDate(d.arrived_at) : '—', count: d.quantity, value: money(d.value_minor, doc.currency),
    })
    const elsewhere = d.invoice_ids.some(id => id !== doc.id)
    return elsewhere ? `${text} (${t('doc.deliveryTaken')})` : text
  }

  return (
    <div className="col-span-2 text-xs" data-testid="incoming-delivery">
      <label className="flex flex-col gap-1">
        <span className="text-ink-3">{t('doc.delivery')}</span>
        <select
          value={doc.delivery_id ?? ''}
          disabled={!draft || list === null}
          onChange={e => { void pick(e.target.value) }}
          className="rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink disabled:text-ink-3"
        >
          <option value="">{list && list.length === 0 ? t('doc.deliveryNoneYet') : t('doc.deliveryNone')}</option>
          {(list ?? []).map(d => <option key={d.id} value={d.id}>{label(d)}</option>)}
        </select>
      </label>
      {draft && <p className="mt-1 text-2xs text-ink-4">{t('doc.deliveryHint')}</p>}
      {error && <p role="alert" className="mt-1 text-2xs text-danger">{error}</p>}
    </div>
  )
}
