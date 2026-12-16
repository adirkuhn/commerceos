import { useEffect, useId, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatMoney } from '../format/money'
import { entityPath } from '../entities/entityTypes'
import { getPaymentMethod } from './api'
import type { PaymentMethod, RecentOrder } from './types'

const OPEN_DELAY = 300
const CLOSE_DELAY = 150

type Load = { state: 'loading' } | { state: 'ready'; orders: RecentOrder[] } | { state: 'failed' }

// A method's order count; resting the pointer on it, or focusing it, shows
// its last three orders with a link to each.
export function RecentOrders({ method: m }: { method: PaymentMethod }) {
  const { t } = useTranslation('paymentmethods')
  const { token } = useAuth()
  const { formatDate } = useDateFormat()
  const cardId = useId()
  const [open, setOpen] = useState(false)
  const [load, setLoad] = useState<Load | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const later = (fn: () => void, ms: number) => { clearTimeout(timer.current); timer.current = setTimeout(fn, ms) }
  const show = () => later(() => setOpen(true), OPEN_DELAY)
  const hide = () => later(() => setOpen(false), CLOSE_DELAY)
  const stay = () => clearTimeout(timer.current)

  // Asked once, the first time the card opens; kept while the row lives.
  const asked = useRef(false)
  const mounted = useRef(true)
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  useEffect(() => {
    if (!open || asked.current) return
    asked.current = true
    setLoad({ state: 'loading' })
    getPaymentMethod(token ?? '', m.channel, m.code).then(
      d => { if (mounted.current) setLoad({ state: 'ready', orders: d.recent_orders }) },
      () => { if (mounted.current) setLoad({ state: 'failed' }) },
    )
  }, [open, token, m.channel, m.code])

  const count = t('orders', { count: m.order_count })
  if (m.order_count === 0) return <span>{count}</span>
  return (
    <span className="relative" onMouseEnter={show} onMouseLeave={hide}>
      <button type="button" aria-expanded={open} aria-controls={cardId} onFocus={show} onBlur={hide}
        onClick={() => { stay(); setOpen(o => !o) }} onKeyDown={e => { if (e.key === 'Escape') setOpen(false) }}
        className="underline decoration-dotted underline-offset-2 hover:text-ink-2">
        {count}
      </button>
      {open && (
        <div id={cardId} role="dialog" aria-label={t('recent.title')} onMouseEnter={stay} onMouseLeave={hide}
          className="absolute left-0 top-full z-30 mt-1 w-64 rounded-lg border border-line bg-raised p-3 text-xs shadow-lg">
          <p className="mb-1.5 font-semibold text-ink">{t('recent.title')}</p>
          {(!load || load.state === 'loading') && <p className="text-ink-4">{t('loading')}</p>}
          {load?.state === 'failed' && <p className="text-danger">{t('recent.failed')}</p>}
          {load?.state === 'ready' && (
            <ul className="space-y-1">
              {load.orders.map(o => (
                <li key={o.id} className="flex items-center gap-2">
                  <Link to={entityPath('order', o.id)} className="font-medium text-accent hover:underline">{o.number || t('recent.noNumber')}</Link>
                  <span className="text-ink-4">{formatDate(o.occurred_at)}</span>
                  <span className="ml-auto tabular-nums text-ink-2">{formatMoney(o.total_minor, o.currency)}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </span>
  )
}
