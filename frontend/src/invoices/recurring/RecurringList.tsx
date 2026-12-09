import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useDateFormat } from '../../format/DateFormatProvider'
import { listRecurring } from './api'
import type { RecurringInvoice } from './types'
import { EntityHoverCard } from '../../entities/EntityHoverCard'

// The shop's recurring invoices: who, how often, the next date, and
// whether it runs, is paused or has ended.
export function RecurringList({ token, onOpen, onNew }: { token: string; onOpen: (id: string) => void; onNew: () => void }) {
  const { t } = useTranslation(['invoices', 'common'])
  const { formatDate } = useDateFormat()
  const [list, setList] = useState<RecurringInvoice[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listRecurring(token).then(l => { if (live) setList(l) }).catch(e => { if (live) setError(apiErrorText(e) ?? t('recurring.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  const status = (r: RecurringInvoice) => (r.ended ? 'ended' : r.active ? 'active' : 'paused')

  return (
    <>
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <p className="text-xs text-ink-3">{t('recurring.intro')}</p>
        {error && <span role="alert" className="text-xs text-danger">{error}</span>}
        <button onClick={onNew}
          className="ml-auto flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">
          <Plus size={13} /> {t('recurring.new')}
        </button>
      </div>
      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr className="text-left text-2xs font-semibold caps-label text-ink-4">
              <th className="px-3 py-2">{t('recurring.colCustomer')}</th>
              <th className="px-3 py-2">{t('recurring.colEvery')}</th>
              <th className="px-3 py-2">{t('recurring.colNext')}</th>
              <th className="px-3 py-2">{t('recurring.colStatus')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {list?.length === 0 && <tr><td colSpan={4} className="px-4 py-6 text-center text-ink-4">{t('recurring.empty')}</td></tr>}
            {list?.map(r => (
              <tr key={r.id} data-testid={`recurring-${r.id}`} onClick={() => onOpen(r.id)} className="cursor-pointer hover:bg-hover/60">
                <td className="px-3 py-2">
                  <button type="button" onClick={e => { e.stopPropagation(); onOpen(r.id) }} className="font-medium text-ink hover:underline text-left"><EntityHoverCard type="customer" id={r.customer_id}>{r.customer_name || '—'}</EntityHoverCard></button>
                  {r.reference && <span className="block text-2xs text-ink-4">{r.reference}</span>}
                </td>
                <td className="px-3 py-2 text-ink-2">{t('recurring.everyText', { count: r.every, unit: t(`recurring.units.${r.unit}`, { count: r.every }) })}</td>
                <td className="px-3 py-2 text-ink-2">{r.ended ? '—' : formatDate(r.next_date)}</td>
                <td className="px-3 py-2">
                  <span className={clsx('px-1.5 py-0.5 rounded text-2xs font-semibold', status(r) === 'active' ? 'bg-success/10 text-success' : 'bg-fill text-ink-3')}>
                    {t(`recurring.status.${status(r)}`)}
                  </span>
                  {r.auto_send && <span className="ml-1.5 text-2xs text-ink-4">{t('recurring.sendsItself')}</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}
