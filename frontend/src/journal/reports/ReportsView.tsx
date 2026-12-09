import { Fragment, useEffect, useState, type ReactNode } from 'react'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { input, secondary } from '../../bank/ui'
import { getPeriods } from '../api'
import { BooksHeader } from '../BooksHeader'
import { today } from '../lines'
import type { FinancialYear } from '../types'
import { PeriodPicker, usePeriodNames, usePeriodState } from './PeriodPicker'
import { asOf, balanceColumns, comparePeriod, profitColumns, type PeriodState } from './reportPeriod'
import {
  exportAgeing, exportAuditFile, exportBalanceSheet, exportProfitAndLoss, exportStockValuation, getAgeing, getBalanceSheet, getProfitAndLoss,
  getStockValuation,
} from './api'
import type { Ageing, AgeingSide, BalanceSheet, DateRange, DocLang, FileFormat, ProfitAndLoss, StatementSection, StockValuation } from './types'

export type ReportSub = 'balance' | 'profit' | 'debtors' | 'creditors' | 'stock' | 'auditfile'
const SUBS: ReportSub[] = ['balance', 'profit', 'debtors', 'creditors', 'stock', 'auditfile']
export const DOC_LANGS: DocLang[] = ['nl', 'en', 'pt-BR']
export const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// Toolbar is a report's controls with the file language and downloads.
export function Toolbar({ children, onExport, lang, setLang }: {
  children: ReactNode
  onExport?: (format: FileFormat) => void
  lang: DocLang
  setLang: (l: DocLang) => void
}) {
  const { t } = useTranslation('journal')
  return (
    <div className="flex flex-wrap items-end gap-3 px-5 py-3 border-b border-line">
      {children}
      <div className="ml-auto flex flex-wrap items-end gap-2">
        <label className="text-2xs text-ink-4">{t('reports.docLang')}
          <select value={lang} onChange={e => setLang(e.target.value as DocLang)} className={`${input} mt-0.5 w-28 block`}>
            {DOC_LANGS.map(l => <option key={l} value={l}>{t(`vat.lang.${l}`)}</option>)}
          </select>
        </label>
        {onExport && (
          <>
            <button type="button" className={secondary} onClick={() => onExport('pdf')}><Download size={13} /> PDF</button>
            <button type="button" className={secondary} onClick={() => onExport('csv')}><Download size={13} /> CSV</button>
          </>
        )}
      </div>
    </div>
  )
}

export function DateField({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <label className="text-2xs text-ink-4">{label}
      <input type="date" value={value} onChange={e => onChange(e.target.value)} className={`${input} mt-0.5 w-36 block`} />
    </label>
  )
}

export function Compare({ on, setOn }: { on: boolean; setOn: (v: boolean) => void }) {
  const { t } = useTranslation('journal')
  return (
    <label className="flex items-center gap-1.5 text-xs text-ink-3 pb-1.5">
      <input type="checkbox" checked={on} onChange={e => setOn(e.target.checked)} /> {t('reports.compare')}
    </label>
  )
}

export function Amount({ minor, currency }: { minor: number; currency: string }) {
  return minor === 0 ? <span className="text-ink-4">–</span> : <Money minor={minor} currency={currency} />
}

// Sections renders statement sections as table rows: a heading per
// account type, a sub-heading per chart heading when there are several,
// the accounts and a total.
export function Sections({ sections, currency, onAccount }: { sections: StatementSection[]; currency: string; onAccount: (id: string) => void }) {
  const { t } = useTranslation('journal')
  return (
    <>
      {sections.map(s => (
        <Fragment key={s.type}>
          <tr><td colSpan={2 + s.totals.length} className="px-3 pt-3 pb-1 font-semibold text-ink">{t(`reports.type.${s.type}`)}</td></tr>
          {s.groups.map(g => (
            <Fragment key={g.heading_code || '-'}>
              {g.heading_name && s.groups.length > 1 && (
                <tr><td colSpan={2 + s.totals.length} className="px-3 pt-1.5 text-2xs italic text-ink-4">{g.heading_name}</td></tr>
              )}
              {g.rows.map(r => (
                <tr key={r.account_id} className="border-b border-line/40 hover:bg-hover/50">
                  <td className="px-3 py-1.5 font-mono text-ink-3 w-24">{r.code}</td>
                  <td className="px-3 py-1.5">
                    <button type="button" onClick={() => onAccount(r.account_id)} className="text-left text-ink hover:underline">{r.name}</button>
                  </td>
                  {r.amounts.map((a, i) => <td key={i} className="px-3 py-1.5 text-right tabular-nums"><Amount minor={a} currency={currency} /></td>)}
                </tr>
              ))}
            </Fragment>
          ))}
          <tr className="border-t border-line font-medium">
            <td />
            <td className="px-3 py-1.5 text-ink-2">{t('reports.sectionTotal', { name: t(`reports.type.${s.type}`).toLowerCase() })}</td>
            {s.totals.map((a, i) => <td key={i} className="px-3 py-1.5 text-right tabular-nums"><Money minor={a} currency={currency} /></td>)}
          </tr>
        </Fragment>
      ))}
    </>
  )
}

export function TotalRow({ label, amounts, currency, grand = false, testId }: { label: string; amounts: number[]; currency: string; grand?: boolean; testId?: string }) {
  return (
    <tr className={clsx('font-semibold text-ink', grand ? 'border-y-2 border-line' : 'border-t border-line')} data-testid={testId}>
      <td />
      <td className="px-3 py-2">{label}</td>
      {amounts.map((a, i) => <td key={i} className="px-3 py-2 text-right tabular-nums"><Money minor={a} currency={currency} /></td>)}
    </tr>
  )
}

// StatementTable is a statement with a column per amount; muted marks
// the columns of the period compared with.
export function StatementTable({ columns, muted = [], children }: { columns: string[]; muted?: boolean[]; children: ReactNode }) {
  return (
    <table className="w-full text-xs">
      <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
        <tr>
          <th className={`${TH} text-left w-24`} />
          <th className={`${TH} text-left`} />
          {columns.map((c, i) => <th key={`${i}-${c}`} className={clsx(TH, 'text-right w-36 whitespace-nowrap', muted[i] && 'italic')}>{c}</th>)}
        </tr>
      </thead>
      <tbody>{children}</tbody>
    </table>
  )
}

// useReport loads a report whenever its inputs change.
export function useReport<T>(load: () => Promise<T>, deps: unknown[]) {
  const { t } = useTranslation('journal')
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let live = true
    load().then(d => { if (live) { setData(d); setError('') } }).catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, deps)
  return { data, error, setError }
}

function BalanceSheetReport({ token, currency, lang, setLang, onAccount, period, setPeriod }: ReportProps) {
  const { t } = useTranslation('journal')
  const names = usePeriodNames()
  const cols = balanceColumns(period)
  const dates = cols.map(c => c.date)
  const key = dates.join(',')
  const { data, error, setError } = useReport<BalanceSheet>(() => getBalanceSheet(token, dates), [token, key])
  const onExport = (f: FileFormat) => exportBalanceSheet(token, dates, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const shown = data && data.dates.length === dates.length
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('reports.balanceIntro')}</p>
        <PeriodPicker state={period} onChange={setPeriod} columns />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && shown && (
        <div className="overflow-x-auto">
          <StatementTable columns={cols.map(c => names.date(c.date))} muted={cols.map(c => c.compared)}>
            <tr><td colSpan={2 + data.dates.length} className="px-3 pt-3 text-2xs caps-label text-ink-4">{t('reports.assets')}</td></tr>
            <Sections sections={data.assets} currency={currency} onAccount={onAccount} />
            <TotalRow label={t('reports.totalAssets')} amounts={data.total_assets} currency={currency} grand testId="report-total-assets" />
            <tr><td colSpan={2 + data.dates.length} className="px-3 pt-5 text-2xs caps-label text-ink-4">{t('reports.liabilities')}</td></tr>
            <Sections sections={data.liabilities} currency={currency} onAccount={onAccount} />
            <TotalRow label={t('reports.result')} amounts={data.result} currency={currency} />
            <TotalRow label={t('reports.totalLiabilities')} amounts={data.total_liabilities} currency={currency} grand />
          </StatementTable>
        </div>
      )}
      {data && shown && (
        <p role="status" className={clsx('px-5 py-3 text-xs', data.balanced ? 'text-success' : 'text-danger')}>
          {data.balanced ? t('reports.balanced') : t('reports.unbalanced')}
        </p>
      )}
    </>
  )
}

function ProfitAndLossReport({ token, currency, lang, setLang, onAccount, period, setPeriod }: ReportProps) {
  const { t } = useTranslation('journal')
  const names = usePeriodNames()
  const cols = profitColumns(period)
  const ranges: DateRange[] = cols.map(c => ({ from: c.from, to: c.to }))
  const key = ranges.map(r => `${r.from}..${r.to}`).join(',')
  const { data, error, setError } = useReport<ProfitAndLoss>(() => getProfitAndLoss(token, ranges), [token, key])
  const onExport = (f: FileFormat) => exportProfitAndLoss(token, ranges, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const shown = data && data.ranges.length === ranges.length
  const compared = period.compare === 'none' ? null : comparePeriod(period.period, period.compare)
  const label = (c: (typeof cols)[number]) => {
    const whole = c.compared && compared ? compared : period.period
    if (c.total) return t('reports.picker.totalOf', { period: names.period(whole) })
    return c.from === whole.from && c.to === whole.to ? names.period(whole) : names.column(c)
  }
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('reports.profitIntro')}</p>
        <PeriodPicker state={period} onChange={setPeriod} columns />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && shown && (
        <div className="overflow-x-auto">
          <StatementTable columns={cols.map(label)} muted={cols.map(c => c.compared)}>
            {data.sections.length === 0 && <tr><td colSpan={2 + cols.length} className="px-5 py-8 text-center text-ink-3">{t('reports.empty')}</td></tr>}
            <Sections sections={data.sections} currency={currency} onAccount={onAccount} />
            <TotalRow label={t('reports.grossMargin')} amounts={data.gross_margin} currency={currency} />
            <TotalRow label={t('reports.netResult')} amounts={data.result} currency={currency} grand testId="report-net-result" />
          </StatementTable>
        </div>
      )}
    </>
  )
}

function AgeingReport({ token, currency, lang, setLang, side, navigate, period, setPeriod }: ReportProps & { side: AgeingSide }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const date = asOf(period.period, today())
  const [open, setOpen] = useState<Set<string>>(new Set())
  const { data, error, setError } = useReport<Ageing>(() => getAgeing(token, side, date), [token, side, date])
  const onExport = (f: FileFormat) => exportAgeing(token, side, date, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const toggle = (id: string) => setOpen(s => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n })
  const docPath = (type: string, id: string) => (type === 'invoice' ? `/invoices/${encodeURIComponent(id)}` : `/incoming/${encodeURIComponent(id)}`)
  const buckets = [0, 1, 2, 3] as const
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t(`reports.${side}Intro`)}</p>
        <PeriodPicker state={period} onChange={setPeriod} columns={false} asOfDay={date} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left`}>{t(`reports.party.${side}`)}</th>
              {buckets.map(b => <th key={b} className={`${TH} text-right w-28`}>{t(`reports.bucket.${b}`)}</th>)}
              <th className={`${TH} text-right w-28`}>{t('reports.total')}</th>
            </tr>
          </thead>
          <tbody>
            {data.parties.length === 0 && <tr><td colSpan={6} className="px-5 py-8 text-center text-ink-3">{t('reports.nothingOpen')}</td></tr>}
            {data.parties.map(p => {
              const key = p.party_id || '-'
              const shown = open.has(key)
              return (
                <Fragment key={key}>
                  <tr className="border-b border-line/60 hover:bg-hover/50 cursor-pointer" onClick={() => toggle(key)}>
                    <td className="px-3 py-2">
                      <button type="button" aria-expanded={shown} className="flex items-center gap-1 text-ink" onClick={e => { e.stopPropagation(); toggle(key) }}>
                        {shown ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                        {p.name || t('reports.noParty')}
                      </button>
                    </td>
                    {p.buckets.map((a, i) => <td key={i} className="px-3 py-2 text-right tabular-nums"><Amount minor={a} currency={currency} /></td>)}
                    <td className="px-3 py-2 text-right tabular-nums font-medium"><Money minor={p.total} currency={currency} /></td>
                  </tr>
                  {shown && p.items.map(it => (
                    <tr key={it.document_id} className="border-b border-line/30 bg-sunken/40">
                      <td className="pl-9 pr-3 py-1.5">
                        <button type="button" onClick={() => navigate(docPath(it.document_type, it.document_id))} className="text-accent hover:underline">
                          {it.number || t('reports.noNumber')}
                        </button>
                        <span className="ml-2 text-2xs text-ink-4">
                          {formatDate(it.date)}{it.due_date ? ` · ${t('reports.due', { date: formatDate(it.due_date) })}` : ''} · {t('reports.days', { count: it.days })}
                        </span>
                      </td>
                      {buckets.map(b => (
                        <td key={b} className="px-3 py-1.5 text-right tabular-nums">{b === it.bucket ? <Money minor={it.open_minor} currency={currency} /> : null}</td>
                      ))}
                      <td />
                    </tr>
                  ))}
                </Fragment>
              )
            })}
          </tbody>
          {data.parties.length > 0 && (
            <tfoot>
              <tr className="font-semibold text-ink border-t-2 border-line" data-testid="ageing-totals">
                <td className="px-3 py-2">{t('reports.total')}</td>
                {data.totals.map((a, i) => <td key={i} className="px-3 py-2 text-right tabular-nums"><Money minor={a} currency={currency} /></td>)}
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.total} currency={currency} /></td>
              </tr>
            </tfoot>
          )}
        </table>
      )}
    </>
  )
}

// StockValuationReport: the stock on hand on a date at cost, per product,
// against the stock account while the shop keeps stock in the books.
function StockValuationReport({ token, currency, lang, setLang, period, setPeriod }: ReportProps) {
  const { t } = useTranslation('journal')
  const date = asOf(period.period, today())
  const { data, error, setError } = useReport<StockValuation>(() => getStockValuation(token, date), [token, date])
  const onExport = (f: FileFormat) => exportStockValuation(token, date, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('reports.stockIntro')}</p>
        <PeriodPicker state={period} onChange={setPeriod} columns={false} asOfDay={date} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left w-32`}>{t('reports.sku')}</th>
              <th className={`${TH} text-left`}>{t('reports.product')}</th>
              <th className={`${TH} text-right w-24`}>{t('reports.quantity')}</th>
              <th className={`${TH} text-right w-32`}>{t('reports.unitCost')}</th>
              <th className={`${TH} text-right w-36`}>{t('reports.value')}</th>
            </tr>
          </thead>
          <tbody>
            {data.rows.length === 0 && <tr><td colSpan={5} className="px-5 py-8 text-center text-ink-3">{t('reports.noStock')}</td></tr>}
            {data.rows.map(r => (
              <tr key={r.sku_id} className="border-b border-line/40 hover:bg-hover/50">
                <td className="px-3 py-1.5 font-mono text-ink-3">{r.sku_code}</td>
                <td className="px-3 py-1.5 text-ink">{r.name}</td>
                <td className="px-3 py-1.5 text-right tabular-nums">{r.quantity}</td>
                <td className="px-3 py-1.5 text-right tabular-nums">
                  {r.unit_cost == null ? <span className="text-warning">{t('reports.noCost')}</span> : <Money minor={r.unit_cost} currency={currency} />}
                </td>
                <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={r.value} currency={currency} /></td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="font-semibold text-ink border-t-2 border-line" data-testid="stock-total">
              <td colSpan={4} className="px-3 py-2">{t('reports.total')}</td>
              <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.total} currency={currency} /></td>
            </tr>
            {data.booked != null && (
              <>
                <tr className="text-ink-2">
                  <td colSpan={4} className="px-3 py-1.5">{t('reports.booked')}</td>
                  <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={data.booked} currency={currency} /></td>
                </tr>
                <tr className="font-medium" data-testid="stock-difference">
                  <td colSpan={4} className="px-3 py-1.5">{t('reports.difference')}</td>
                  <td className={clsx('px-3 py-1.5 text-right tabular-nums', data.difference ? 'text-warning' : 'text-success')}>
                    <Money minor={data.difference ?? 0} currency={currency} />
                  </td>
                </tr>
              </>
            )}
          </tfoot>
        </table>
      )}
      {data && data.unvalued > 0 && <p className="px-5 py-2 text-xs text-ink-3">{t('reports.unvalued', { count: data.unvalued })}</p>}
      {data && data.booked == null && <p className="px-5 py-2 text-xs text-ink-4">{t('reports.stockOff')}</p>}
    </>
  )
}

function AuditFileReport({ token, lang, setLang }: ReportProps) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const { data, error, setError } = useReport<FinancialYear[]>(() => getPeriods(token).then(p => p.years), [token])
  const [busy, setBusy] = useState('')
  async function download(id: string) {
    setBusy(id)
    try {
      await exportAuditFile(token, id, lang)
      setError('')
    } catch (e) {
      setError(apiErrorText(e) ?? t('reports.exportFailed'))
    } finally {
      setBusy('')
    }
  }
  return (
    <>
      <Toolbar lang={lang} setLang={setLang}>
        <p className="text-xs text-ink-4 basis-full">{t('reports.auditIntro')}</p>
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <ul className="divide-y divide-line">
          {data.length === 0 && <li className="px-5 py-8 text-center text-xs text-ink-3">{t('reports.noYears')}</li>}
          {[...data].reverse().map(y => (
            <li key={y.id} className="flex items-center gap-3 px-5 py-2.5 text-xs">
              <span className="text-ink font-medium">{formatDate(y.start_date)} – {formatDate(y.end_date)}</span>
              <span className="text-2xs text-ink-4">{t(`reports.year.${y.status}`)}</span>
              <button type="button" className={`${secondary} ml-auto`} disabled={busy === y.id} onClick={() => download(y.id)}>
                <Download size={13} /> {t('reports.downloadXaf')}
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}

interface ReportProps {
  token: string
  currency: string
  lang: DocLang
  setLang: (l: DocLang) => void
  onAccount: (id: string) => void
  navigate: (to: string) => void
  // period is the reports' period, shared by every report and kept in
  // the query string.
  period: PeriodState
  setPeriod: (s: PeriodState) => void
}

// Reports (/bookkeeping/reports): the balance sheet, the profit and
// loss account, the ageing of debtors and creditors (each at
// /bookkeeping/reports/<sub>) and the audit file of a financial year.
// Every report downloads as PDF or CSV in the language picked for files.
export function ReportsView({ token, currency, path, onAccount, navigate }: {
  token: string
  currency: string
  // path is what follows /bookkeeping/reports.
  path: string
  onAccount: (id: string) => void
  navigate: (to: string) => void
}) {
  const sub: ReportSub = (SUBS as string[]).includes(path) ? (path as ReportSub) : 'balance'
  const [lang, setLang] = useState<DocLang>('nl')
  const [period, setPeriod] = usePeriodState()
  const props: ReportProps = { token, currency, lang, setLang, onAccount, navigate, period, setPeriod }
  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader page={sub} />
      {sub === 'balance' && <BalanceSheetReport {...props} />}
      {sub === 'profit' && <ProfitAndLossReport {...props} />}
      {(sub === 'debtors' || sub === 'creditors') && <AgeingReport key={sub} {...props} side={sub} />}
      {sub === 'stock' && <StockValuationReport {...props} />}
      {sub === 'auditfile' && <AuditFileReport {...props} />}
    </div>
  )
}
