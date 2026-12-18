import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { listOrderDrafts, type OrderDraftSummary } from './draftsApi'
import { showApiError } from '../../components/common/errorToast'

// The draft orders at the top of the orders list, marked Draft: orders
// still being typed. They have no number and no stock yet; a click opens
// one to go on with it. A failed load shows nothing -- the orders below
// still matter more.
export function DraftOrderRows({ token, columns, onOpen }: { token: string; columns: number; onOpen: (id: string) => void }) {
  const { t } = useTranslation(['orders', 'documents'])
  const { formatDateTime } = useDateFormat()
  const [drafts, setDrafts] = useState<OrderDraftSummary[]>([])

  useEffect(() => {
    let live = true
    listOrderDrafts(token).then(d => { if (live) setDrafts(d) }).catch(showApiError)
    return () => { live = false }
  }, [token])

  if (drafts.length === 0) return null
  return (
    <>
      {drafts.map(d => (
        <tr key={d.id} data-testid={`order-draft-${d.id}`} onClick={() => onOpen(d.id)}
          className="group bg-fill/40 hover:bg-hover/60 transition-colors cursor-pointer">
          <td className="px-3 py-2.5" />
          <td className="px-2 py-2.5" />
          <td className="px-3 py-2.5">
            <button type="button" onClick={e => { e.stopPropagation(); onOpen(d.id) }} className="font-semibold text-ink hover:underline text-left">
              {t('draft.open')}
            </button>
            <p className="text-2xs text-ink-4">{formatDateTime(d.updated_at)} · {t('draft.lines', { count: d.line_count })}</p>
          </td>
          <td className="px-3 py-2.5 text-ink-3 max-w-[220px] truncate">{d.customer_name || <span className="text-ink-4">{t('draft.noCustomer')}</span>}</td>
          <td className="px-3 py-2.5" />
          <td className="px-3 py-2.5">
            <span className="px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-fill text-ink-3">{t('documents:draft')}</span>
          </td>
          <td className="px-3 py-2.5 text-right tabular-nums font-medium text-ink" colSpan={Math.max(1, columns - 6)}>
            {d.currency_code ? <Money minor={d.total_minor_units} currency={d.currency_code} /> : '—'}
          </td>
        </tr>
      ))}
    </>
  )
}
