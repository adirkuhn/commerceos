import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'
import type { Handover } from './types'

interface Props {
  handover: Handover
  handlerName: string
  byName: string
}

// The handover list as printed (hidden on screen): who took the packages,
// when, every package, and lines to sign.
export function HandoverPrint({ handover, handlerName, byName }: Props) {
  const { t } = useTranslation('shipping')
  const dates = useDateFormat()
  return (
    <div className="hidden print:block text-black bg-white p-6 text-xs" data-testid="handover-print">
      <h1 className="text-lg font-bold mb-1">{t('handover.printTitle', { name: handlerName })}</h1>
      <p className="mb-4">{t('handover.printMeta', { time: dates.formatDateTime(handover.created_at), name: byName, count: handover.items.length })}</p>
      <table className="w-full border-collapse">
        <thead>
          <tr className="border-b border-black text-left">
            <th className="py-1 pr-2">#</th>
            <th className="py-1 pr-2">{t('handover.colOrder')}</th>
            <th className="py-1 pr-2">{t('handover.colRecipient')}</th>
            <th className="py-1 pr-2">{t('handover.colAddress')}</th>
            <th className="py-1">{t('handover.colBarcode')}</th>
          </tr>
        </thead>
        <tbody>
          {handover.items.map((it, i) => (
            <tr key={it.shipment_id} className="border-b border-gray-300">
              <td className="py-1 pr-2 tabular-nums">{i + 1}</td>
              <td className="py-1 pr-2 tabular-nums">{it.order_number}</td>
              <td className="py-1 pr-2">{it.recipient_name}</td>
              <td className="py-1 pr-2">{[it.postal_code, it.city].filter(Boolean).join(' ')}</td>
              <td className="py-1 font-mono">{it.barcode}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="mt-10 grid grid-cols-2 gap-10">
        <p className="border-t border-black pt-1">{t('handover.signHandedBy')}</p>
        <p className="border-t border-black pt-1">{t('handover.signTakenBy')}</p>
      </div>
    </div>
  )
}
