import { useTranslation } from 'react-i18next'
import { Truck } from 'lucide-react'
import { ownDeliveryText } from './localDelivery'
import type { LocalDelivery } from './types'

// The orders list's marker for an order the shop delivers itself: the
// booked day and time range, or just "Own delivery" when none was booked.
export function OwnDeliveryBadge({ delivery }: { delivery: LocalDelivery | null | undefined }) {
  const { t, i18n } = useTranslation('deliveries')
  const text = delivery ? t('badge.ownDeliveryOn', { when: ownDeliveryText(delivery, i18n.language) }) : t('badge.ownDelivery')
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-accent/10 px-2 py-0.5 text-2xs font-semibold text-accent whitespace-nowrap" title={text}>
      <Truck size={11} aria-hidden /> {text}
    </span>
  )
}
