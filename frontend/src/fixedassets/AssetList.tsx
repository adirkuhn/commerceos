import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { primary } from '../bank/ui'
import { useDateFormat } from '../format/DateFormatProvider'
import { Money } from '../format/amountVisibility'
import { listAssets, type AssetStatus, type FixedAsset } from './api'

const STATUSES: AssetStatus[] = ['active', 'disposed', 'all']

// AssetList: the shop's fixed assets with what each is worth today.
export function AssetList({ token, currency, canEdit, onOpen, onNew }: {
  token: string
  currency: string
  canEdit: boolean
  onOpen: (id: string) => void
  onNew?: () => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [status, setStatus] = useState<AssetStatus>('active')
  const [list, setList] = useState<FixedAsset[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listAssets(token, status)
      .then(l => { if (live) { setList(l); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, status, t])

  const total = (key: 'cost_minor' | 'accumulated_minor' | 'book_value_minor') => (list ?? []).reduce((s, a) => s + a[key], 0)

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <div role="tablist" className="flex gap-1">
          {STATUSES.map(s => (
            <button key={s} role="tab" aria-selected={status === s} type="button" onClick={() => setStatus(s)}
              className={clsx('px-2.5 py-1 rounded-md text-xs', status === s ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:bg-hover')}>
              {t(`assets.status.${s}`)}
            </button>
          ))}
        </div>
        {canEdit && onNew && <button type="button" className={`${primary} ml-auto`} onClick={onNew}>{t('assets.new')}</button>}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {list && list.length === 0 && <p className="text-xs text-ink-3">{t('assets.empty')}</p>}
      {list && list.length > 0 && (
        <table className="w-full text-xs" data-testid="asset-list">
          <thead className="border-b border-line">
            <tr className="text-ink-4">
              <th className="px-3 py-2 text-left font-medium">{t('assets.col.name')}</th>
              <th className="px-3 py-2 text-left font-medium">{t('assets.col.bought')}</th>
              <th className="px-3 py-2 text-right font-medium">{t('assets.col.cost')}</th>
              <th className="px-3 py-2 text-right font-medium">{t('assets.col.monthly')}</th>
              <th className="px-3 py-2 text-right font-medium">{t('assets.col.writtenOff')}</th>
              <th className="px-3 py-2 text-right font-medium">{t('assets.col.bookValue')}</th>
            </tr>
          </thead>
          <tbody>
            {list.map(a => (
              <tr key={a.id} className="border-b border-line/40 hover:bg-hover cursor-pointer" onClick={() => onOpen(a.id)} data-testid={`asset-${a.id}`}>
                <td className="px-3 py-2">
                  <button type="button" className="text-ink font-medium hover:underline text-left" onClick={e => { e.stopPropagation(); onOpen(a.id) }}>{a.name}</button>
                  {a.disposed_on && <span className="ml-2 text-2xs text-ink-4">{t('assets.disposedOn', { date: formatDate(a.disposed_on) })}</span>}
                </td>
                <td className="px-3 py-2 text-ink-3 tabular-nums">{formatDate(a.purchase_date)}</td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={a.cost_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={a.monthly_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={a.accumulated_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums font-medium"><Money minor={a.book_value_minor} currency={currency} /></td>
              </tr>
            ))}
            <tr className="font-semibold border-t-2 border-line" data-testid="asset-total">
              <td className="px-3 py-2" colSpan={2}>{t('assets.total')}</td>
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={total('cost_minor')} currency={currency} /></td>
              <td />
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={total('accumulated_minor')} currency={currency} /></td>
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={total('book_value_minor')} currency={currency} /></td>
            </tr>
          </tbody>
        </table>
      )}
    </div>
  )
}
