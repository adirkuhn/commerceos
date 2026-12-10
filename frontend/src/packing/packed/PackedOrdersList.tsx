import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { ChevronLeft, ChevronRight, Home, Tag, TriangleAlert } from 'lucide-react'
import type { PackedOrder, PackedOrders } from '../../oms/types'
import { orderNumber } from '../orderDisplay'
import { customerName } from '../../oms/salesOrderDisplay'
import { useDateFormat } from '../../format/DateFormatProvider'
import { addDays, formatShortCalendarDay } from '../../format/calendarDay'
import { packedLabelText } from './packedLabel'

interface Props {
  packed: PackedOrders | null
  loading: boolean
  error: string
  // Whether the order goes out as an own delivery (no carrier label).
  isOwnDelivery: (entry: PackedOrder) => boolean
  selectedId: string | null
  nameFor: (userId: string) => string
  onDay: (day: string | null) => void
  onSelect: (salesOrderId: string) => void
}

const DAY_BUTTON = 'p-1.5 rounded-md text-ink-3 hover:bg-hover hover:text-ink'

// The Packed tab's list: the orders packed on one day, newest first, each
// with when and by whom, and its label -- or that it has none yet.
export function PackedOrdersList({ packed, loading, error, isOwnDelivery, selectedId, nameFor, onDay, onSelect }: Props) {
  const { t, i18n } = useTranslation(['packing', 'common'])
  const dates = useDateFormat()
  const day = packed?.day ?? null
  const today = dates.today()

  return (
    <>
      <div className="flex items-center gap-1 px-3 py-2 border-b border-line">
        <button type="button" className={DAY_BUTTON} disabled={!day} onClick={() => day && onDay(addDays(day, -1))} aria-label={t('packed.prevDay')}><ChevronLeft size={14} /></button>
        <span className="flex-1 text-center text-xs font-semibold text-ink">{day ? formatShortCalendarDay(day, i18n.language) : '…'}</span>
        <button type="button" className={DAY_BUTTON} disabled={!day || day >= today} onClick={() => day && onDay(addDays(day, 1) >= today ? null : addDays(day, 1))} aria-label={t('packed.nextDay')}><ChevronRight size={14} /></button>
        {day && day !== today && (
          <button type="button" onClick={() => onDay(null)} className="px-2 py-1 rounded-md text-2xs font-semibold text-accent hover:bg-hover">{t('packed.today')}</button>
        )}
      </div>
      <ul className="flex-1 overflow-y-auto py-2" aria-label={t('packed.title')}>
        {loading && !packed && <li className="px-4 py-3 text-2xs text-ink-4">{t('common:status.loading')}</li>}
        {error && <li className="px-4 py-3 text-2xs text-danger">{error}</li>}
        {packed && packed.entries.length === 0 && <li className="px-4 py-3 text-2xs text-ink-4">{t('packed.empty')}</li>}
        {packed?.entries.map(entry => {
          const o = entry.sales_order
          const own = !entry.label && isOwnDelivery(entry)
          return (
            <li key={o.id} className="border-b border-line">
              <button type="button" aria-pressed={selectedId === o.id} onClick={() => onSelect(o.id)} data-testid="packed-order"
                className={clsx('w-full text-left px-4 py-3 transition-colors', selectedId === o.id ? 'bg-accent/10 ring-1 ring-inset ring-accent' : 'hover:bg-raised')}>
                <span className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-ink tabular-nums truncate">#{orderNumber(o)}</span>
                  <span className="text-2xs text-ink-4 tabular-nums">{dates.formatTime(entry.packed_at)}</span>
                </span>
                <span className="block text-2xs text-ink-3 truncate">{customerName(o)} · {t('packed.by', { name: nameFor(entry.packed_by) })}</span>
                <span className={clsx('mt-1 flex items-center gap-1 text-2xs', entry.label ? 'text-success' : own ? 'text-ink-3' : 'text-warning')}>
                  {entry.label ? <Tag size={10} aria-hidden /> : own ? <Home size={10} aria-hidden /> : <TriangleAlert size={10} aria-hidden />}
                  <span className="truncate">{entry.label ? packedLabelText(entry.label) : own ? t('packed.ownDelivery') : t('packed.noLabel')}</span>
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </>
  )
}
