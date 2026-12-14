import { useTranslation } from 'react-i18next'
import { EntityHoverCard } from '../../entities/EntityHoverCard'

// Names the courier an order is given to, under the order in a list; the
// courier's card shows on it (no link: the row itself opens the order).
export function CourierTag({ name, courierId }: { name: string; courierId?: string | null }) {
  const { t } = useTranslation('deliveries')
  return <p className="text-2xs text-ink-3 truncate"><EntityHoverCard type="courier" id={courierId}>{t('couriers.assign.courierOf', { name })}</EntityHoverCard></p>
}
