import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { errorCodeText, input, primary, secondary } from '../bank/ui'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { getProfitSplit, setProfitSplit } from './api'
import { PARTNERS_PATH } from './ownersPaths'
import { draftFrom, percentText, sharesOf, sumPercent, type SplitRow } from './splitForm'
import type { ProfitSplit } from './types'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'
const NUM = `${input} text-right tabular-nums w-28`

// ProfitSplitPage (/bookkeeping/profit-split/<yearId>): how a financial
// year's result is split over its partners, and what that gives each of
// the result so far. Booked when the year is closed.
export function ProfitSplitPage({ token, yearId, currency, canPost }: { token: string; yearId: string; currency: string; canPost: boolean }) {
  const { t } = useTranslation('owners')
  const { formatDate } = useDateFormat()
  const navigate = useNavigate()
  const [split, setSplit] = useState<ProfitSplit | null>(null)
  const [rows, setRows] = useState<SplitRow[]>([])
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let live = true
    getProfitSplit(token, yearId).then(s => { if (live) { setSplit(s); setRows(draftFrom(s)) } },
      e => { if (live) setError(apiErrorText(e) ?? t('failed')) })
    return () => { live = false }
  }, [token, yearId, t])

  const edit = (i: number, field: 'fee' | 'interest' | 'share', value: string) =>
    setRows(rs => rs.map((r, j) => (j === i ? { ...r, [field]: value } : r)))

  const shares = sharesOf(rows)
  const sum = sumPercent(rows)
  const save = async () => {
    if (!shares) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const s = await setProfitSplit(token, yearId, shares)
      setSplit(s)
      setRows(draftFrom(s))
      setNotice(t('split.saved'))
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }

  const editable = !!split && canPost && !split.closed && split.partners.length > 1
  const allocation = (partnerId: string) => split?.allocations.find(a => a.partner_id === partnerId)
  const period = split ? `${formatDate(split.start_date)} – ${formatDate(split.end_date)}` : ''

  return (
    <div className="flex flex-col h-full overflow-auto">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={() => navigate(PARTNERS_PATH)} className={secondary} aria-label={t('split.back')}><ArrowLeft size={13} /></button>
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('split.title', { period })}</h1>
          <p className="text-xs text-ink-4">{t('split.intro')}</p>
        </div>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {notice && <p role="status" className="px-5 py-2 text-xs text-ink-3">{notice}</p>}
      {split && (
        <div className="p-5 space-y-4 max-w-4xl text-xs">
          <p className="text-sm">
            <span className="text-ink-4">{t('split.result')}: </span>
            <span className="font-semibold tabular-nums">{split.result_minor >= 0 ? t('split.profit') : t('split.loss')}{' '}
              <Money minor={Math.abs(split.result_minor)} currency={currency} /></span>
          </p>
          {split.closed && <p className="text-ink-3">{t('split.closed')}</p>}
          {!split.closed && split.partners.length === 1 && <p className="text-ink-3">{t('split.oneTakesAll')}</p>}
          {split.problem && <p role="alert" className="text-warning">{errorCodeText(split.problem.code)}</p>}
          {split.partners.length > 0 && (
            <table className="w-full">
              <thead className="border-b border-line">
                <tr>
                  <th className={TH}>{t('split.partner')}</th>
                  <th className={`${TH} text-right`}>{t('split.capital')}</th>
                  <th className={`${TH} text-right`}>{t('split.fee')}</th>
                  <th className={`${TH} text-right`}>{t('split.interest')}</th>
                  <th className={`${TH} text-right`}>{t('split.share')}</th>
                  <th className={`${TH} text-right`}>{t('split.allocation')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r, i) => {
                  const p = split.partners.find(x => x.partner_id === r.partnerId)!
                  const a = allocation(r.partnerId)
                  return (
                    <tr key={r.partnerId} className="border-b border-line/60">
                      <td className="px-3 py-2">{r.name}</td>
                      <td className="px-3 py-2 text-right tabular-nums"><Money minor={p.capital_at_start_minor} currency={currency} /></td>
                      {(['fee', 'interest', 'share'] as const).map(f => (
                        <td key={f} className="px-3 py-1.5 text-right">
                          {editable
                            ? <input aria-label={`${t(`split.${f}`)} ${r.name}`} inputMode="decimal" value={r[f]} onChange={e => edit(i, f, e.target.value)} className={NUM} />
                            : <span className="tabular-nums">{r[f] || '—'}</span>}
                        </td>
                      ))}
                      <td className="px-3 py-2 text-right tabular-nums font-medium">{a ? <Money minor={a.total_minor} currency={currency} /> : '—'}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
          {editable && (
            <div className="flex items-center gap-3">
              {sum !== 10000 && <p className="text-warning">{t('split.sharesSum', { sum: percentText(sum) })}</p>}
              <button type="button" onClick={save} disabled={busy || !shares || sum !== 10000} className={`${primary} ml-auto`}>{t('split.save')}</button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
