import { useTranslation } from 'react-i18next'
import { Truck } from 'lucide-react'
import { useDateFormat } from '../format/DateFormatProvider'
import { deliveryDayText, deliverySlotText } from './localDelivery'
import type { LocalDelivery } from './types'

// The order detail's "Own delivery" card: the booked day and time range,
// whether the customer confirmed someone will be home, and why the order
// has no carrier label. delivery is null for an order delivered by an
// own-delivery shipping method without a booked day.
export function LocalDeliveryCard({ delivery }: { delivery: LocalDelivery | null }) {
  const { t, i18n } = useTranslation('deliveries')
  const { formatDateTime } = useDateFormat()
  const slot = delivery ? deliverySlotText(delivery) : ''

  return (
    <div className="rounded-xl border border-line p-4 space-y-1 text-xs" data-testid="local-delivery-card">
      <h3 className="text-xs font-semibold text-ink mb-2 flex items-center gap-1.5"><Truck size={13} aria-hidden /> {t('card.title')}</h3>
      {delivery && (
        <>
          <p className="text-ink-3">{t('card.day')} <span className="text-ink">{deliveryDayText(delivery.date, i18n.language)}</span></p>
          <p className="text-ink-3">{t('card.timeRange')} <span className="text-ink">{slot || t('card.anyTime')}</span></p>
          <p className="text-ink-3">
            {t('card.presence')}{' '}
            {delivery.presence_confirmed_at
              ? <span className="text-success">{t('card.presenceConfirmed', { when: formatDateTime(delivery.presence_confirmed_at) })}</span>
              : <span className="text-warning">{t('card.presenceNotConfirmed')}</span>}
          </p>
        </>
      )}
      <p className="text-ink-4 pt-1">{t('card.noCarrierLabel')}</p>
    </div>
  )
}
