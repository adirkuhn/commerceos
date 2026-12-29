import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import Pagination from '../../components/common/Pagination'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { entityPath } from '../../entities/entityTypes'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { sourceEntity } from '../posting'
import type { PostingSourceType } from '../types'
import { getVatReturn, listBoxLines } from './api'
import { Euros } from './Euros'
import { TURNOVER_ONLY, VAT_ONLY, type VatBoxLine, type VatBoxLinesPage, type VatBoxName, type VatReturn } from './types'

const PER_PAGE = 50
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'

// VatBoxPage (/bookkeeping/vat/<period>/boxes/<box>): the records counted
// in a box, oldest first; ?correction=true those of the period's pending
// correction. Records that cancel out (an entry and its reversal) are left
// out unless ?cancelled=true. The page and the switch are in the URL, so
// Back from a record returns to where the reader was.
export function VatBoxPage({ token, periodId, box, navigate }: {
  token: string
  periodId: string
  box: VatBoxName
  navigate: (to: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [params, setParams] = useSearchParams()
  const correction = params.get('correction') === 'true'
  const cancelled = params.get('cancelled') === 'true'
  const page = Math.max(1, Math.floor(Number(params.get('page'))) || 1)
  const [ret, setRet] = useState<VatReturn | null>(null)
  const [lines, setLines] = useState<VatBoxLinesPage | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getVatReturn(token, periodId)
      .then(r => { if (live) setRet(r) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, periodId, t])

  useEffect(() => {
    let live = true
    listBoxLines(token, periodId, box, { correction, include_cancelled: cancelled, page, per_page: PER_PAGE })
      .then(p => { if (live) { setLines(p); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, periodId, box, correction, cancelled, page, t])

  // change sets or (undefined) clears parameters of the URL.
  function change(patch: Record<string, string | undefined>) {
    setParams(prev => {
      const next = new URLSearchParams(prev)
      for (const [k, v] of Object.entries(patch)) {
        if (v === undefined) next.delete(k)
        else next.set(k, v)
      }
      return next
    }, { replace: true })
  }

  const amounts = (correction ? ret?.correction?.boxes : ret?.boxes)?.boxes.find(b => b.box === box)
  return (
    <div className="p-5 space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <Link to={`/bookkeeping/vat/${encodeURIComponent(periodId)}`} className="text-xs text-accent hover:underline">← {t('vat.records.back')}</Link>
        <h2 className="text-sm font-semibold text-ink"><span className="font-mono">{box}</span> {t(`vat.boxes.${box}`)}</h2>
        {ret && <span className="text-xs text-ink-4">{formatDate(ret.period.start_date)} – {formatDate(ret.period.end_date)}</span>}
      </div>
      {correction && <p className="text-xs text-ink-3">{t('vat.records.correction')}</p>}
      {amounts && (
        <dl className="flex flex-wrap gap-x-6 gap-y-1 text-xs">
          {!VAT_ONLY.includes(box) && <div className="flex gap-1.5"><dt className="text-ink-4">{t('vat.turnover')}</dt><dd className="tabular-nums text-ink"><Euros n={amounts.turnover} /></dd></div>}
          {!TURNOVER_ONLY.includes(box) && <div className="flex gap-1.5"><dt className="text-ink-4">{t('vat.vat')}</dt><dd className="tabular-nums text-ink"><Euros n={amounts.vat} /></dd></div>}
        </dl>
      )}
      {lines && lines.meta.cancelled > 0 && (
        <label className="flex items-center gap-1.5 text-xs text-ink-3" title={t('vat.records.cancelledHint')}>
          <input type="checkbox" checked={cancelled} onChange={e => change({ cancelled: e.target.checked ? 'true' : undefined, page: undefined })} />
          {t('vat.records.showCancelled', { count: lines.meta.cancelled })}
        </label>
      )}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {!lines && !error && <p className="text-xs text-ink-4">{t('vat.loadingLines')}</p>}
      {lines && lines.data.length === 0 && (
        <p className="py-8 text-center text-xs text-ink-3">{t(lines.meta.cancelled > 0 ? 'vat.records.allCancelled' : 'vat.noLines')}</p>
      )}
      {lines && lines.data.length > 0 && (
        <div className="rounded-xl border border-line bg-raised overflow-x-auto">
          <table className="w-full text-xs">
            <thead className="border-b border-line bg-sunken">
              <tr>
                <th className={TH}>{t('list.date')}</th>
                <th className={TH}>{t('vat.records.record')}</th>
                <th className={TH}>{t('list.account')}</th>
                <th className={TH}>{t('vat.records.code')}</th>
                <th className={`${TH} text-right`}>{t('list.amount')}</th>
              </tr>
            </thead>
            <tbody>
              {lines.data.map((l, i) => <BoxLine key={`${l.entry_id}-${i}`} line={l} navigate={navigate} />)}
            </tbody>
          </table>
          <Pagination page={page} pageSize={PER_PAGE} totalItems={lines.meta.total} onPageChange={p => change({ page: p > 1 ? String(p) : undefined })} />
        </div>
      )}
    </div>
  )
}

function BoxLine({ line: l, navigate }: { line: VatBoxLine; navigate: (to: string) => void }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  // The document the line was booked from, else its entry.
  const record = (l.source_type && l.source_id ? sourceEntity(l.source_type as PostingSourceType, l.source_id) : null)
    ?? { type: 'journal-entry' as const, id: l.entry_id }
  return (
    <tr className="border-b border-line/60 last:border-0">
      <td className="px-3 py-1.5 whitespace-nowrap text-ink-3">{formatDate(l.entry_date)}</td>
      <td className="px-3 py-1.5">
        <EntityHoverCard type={record.type} id={record.id}>
          <button type="button" className="text-accent hover:underline" onClick={() => navigate(entityPath(record.type, record.id))}>
            {l.description || t('vat.entry')}
          </button>
        </EntityHoverCard>
      </td>
      <td className="px-3 py-1.5 text-ink-3"><span className="font-mono">{l.account_code}</span> {l.account_name}</td>
      <td className="px-3 py-1.5 text-ink-3">{l.vat_code_name}</td>
      <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={l.amount_minor} currency="EUR" /></td>
    </tr>
  )
}
