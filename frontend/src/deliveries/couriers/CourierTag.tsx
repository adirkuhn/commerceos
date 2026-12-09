import { useTranslation } from 'react-i18next'

// Names the courier an order is given to, under the order in a list.
export function CourierTag({ name }: { name: string }) {
  const { t } = useTranslation('deliveries')
  return <p className="text-2xs text-ink-3 truncate">{t('couriers.assign.courierOf', { name })}</p>
}
