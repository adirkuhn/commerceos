import { useTranslation } from 'react-i18next'
import type { SalesOrderStatus } from '../types'

// The three ways an order made here starts. Awaiting payment is the
// default: the stock is taken, and it turns paid when marked paid or its
// invoice is paid. Pending takes no stock until it moves on.
export const NEW_ORDER_STATUSES = ['awaiting_payment', 'processing', 'pending'] as const satisfies readonly SalesOrderStatus[]
export type NewOrderStatus = typeof NEW_ORDER_STATUSES[number]
export const DEFAULT_NEW_ORDER_STATUS: NewOrderStatus = 'awaiting_payment'

const LABEL_KEY = {
  awaiting_payment: 'create.startAwaitingPayment',
  processing: 'create.startPaid',
  pending: 'create.startPending',
} as const satisfies Record<NewOrderStatus, string>

export function NewOrderStatusSelect({ value, onChange, className, labelClassName }: {
  value: SalesOrderStatus
  onChange: (status: NewOrderStatus) => void
  className?: string
  labelClassName?: string
}) {
  const { t } = useTranslation('orders')
  return (
    <div>
      <label htmlFor="so-status" className={labelClassName}>{t('form.status')}</label>
      <select id="so-status" value={value} onChange={e => onChange(e.target.value as NewOrderStatus)} className={className}>
        {NEW_ORDER_STATUSES.map(s => <option key={s} value={s}>{t(LABEL_KEY[s])}</option>)}
      </select>
    </div>
  )
}
