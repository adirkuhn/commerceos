import { Fragment, useEffect, useMemo, useState, type ReactNode } from 'react'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, Download, Percent } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { input, secondary } from '../../bank/ui'
import { getPeriods } from '../api'
import { BooksHeader } from '../BooksHeader'
import { today } from '../lines'
import type { FinancialYear } from '../types'
import { DOC_LANGS, Empty, ReportPage, useReportFilter } from './ReportFrame'
import {
  CategoryRows, CollapseAll, CollapseProvider, PercentProvider, ReportCard, ReportTable, ReportTool, Section, TotalRow as ReportTotal,
  sectionTree, useCollapse, useReportAmount, type Column, type TreeNode,
} from './ReportTable'
import { useRangeName } from './periodNames'
import { balanceColumns, partsOf, profitColumns, spanOf, untilDate, type ReportFilter, type Span } from './reportFilter'
import {
  exportAgeing, exportAuditFile, exportBalanceSheet, exportProfitAndLoss, exportStockValuation, getAgeing, getBalanceSheet, getProfitAndLoss,
  getStockValuation,
} from './api'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { entityPath, type EntityType } from '../../entities/entityTypes'
import { INVOICE_DOC, type Ageing, type AgeingSide, type BalanceSheet, type DateRange, type DocLang, type FileFormat, type ProfitAndLoss, type StatementSection, type StockValuation } from './types'
import { EntityLink } from '../../entities/EntityLink'

export type ReportSub = 'balance' | 'profit' | 'debtors' | 'creditors' | 'stock' | 'auditfile'
const SUBS: ReportSub[] = ['balance', 'profit', 'debtors', 'creditors', 'stock', 'auditfile']
export { DOC_LANGS }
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
// The statements' sections in their order on each side.
const DEBIT_TYPES = ['fixed_assets', 'current_assets', 'liquid_assets']
const CREDIT_TYPES = ['equity', 'provisions', 'long_term_liabilities', 'current_liabilities']

type OpenAccount = (id: string, period: Span) => void

// BalanceSheetReport shows what the business owns (Debit) beside what it
// owes and its equity (Credit): at the start of the period and at the end
// of each part, or only at its end without comparison. The result not yet
// closed into equity shows under equity, a row per year.
function BalanceSheetReport({ token, currency, lang, setLang, onAccount }: ReportProps) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [filter, setFilter] = useReportFilter('granular')
  const cols = balanceColumns(filter)
  const dates = cols.map(c => c.date)
  const key = dates.join(',')
  const { data, error, setError } = useReport<BalanceSheet>(() => getBalanceSheet(token, dates), [token, key])
  const onExport = (f: FileFormat) => exportBalanceSheet(token, dates, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const shown = data && data.dates.length === dates.length ? data : null
  const open = (id: string, column?: number) => onAccount(id, column === undefined ? spanOf(filter.range) : cols[column].span)
  const sides = useMemo(() => (shown ? balanceSides(shown, filter, open, t('reports.openYears')) : null), [shown, filter.order, key])
  const all = useMemo(() => (sides ? [...sides.debit.flatMap(s => s.nodes), ...sides.credit.flatMap(s => s.nodes)] : []), [sides])
  const collapse = useCollapse(all)
  const columns: Column[] = cols.map(c => ({ key: c.date, label: formatDate(c.date) }))
  const empty = shown && all.length === 0 && shown.result.every(v => v === 0)
  return (
    <ReportPage filter={filter} setFilter={setFilter} name={t('reports.names.balance')} comparable orderable info="balance"
      lang={lang} setLang={setLang} onExport={onExport}>
      {error && <p role="alert" className="px-5 pt-3 text-xs text-danger">{error}</p>}
      {empty && <Empty filter={filter} />}
      {sides && !empty && (
        <ReportCard note={t('reports.amountsIn', { currency })}>
          <CollapseProvider value={collapse.context}>
            {/* The sides stand next to each other only where both fit whole
                (a name column and an amount column each take a fixed room);
                otherwise one under the other, each scrolling on its own. */}
            <div className={clsx('grid gap-x-6', columns.length === 1 && 'xl:grid-cols-2', columns.length === 2 && '2xl:grid-cols-2')}>
              {(['debit', 'credit'] as const).map(side => {
                const name = t(side === 'debit' ? 'reports.debitSide' : 'reports.creditSide')
                return (
                  <div key={side} className="min-w-0" data-testid={`balance-${side}`}>
                    <p className="px-4 pt-3 pb-1 text-right text-2xs caps-label text-ink-4">{name}</p>
                    <ReportTable label={name} columns={columns} tools={side === 'debit' ? <CollapseAll collapse={collapse} /> : undefined}>
                      {sides[side].map(s => (
                        <Section key={s.type} title={t(`reports.type.${s.type}` as 'reports.type.equity')} span={1 + columns.length}>
                          <CategoryRows nodes={s.nodes} />
                        </Section>
                      ))}
                      <tbody>
                        <ReportTotal label={t('reports.totalOf', { side: name.toLowerCase() })} grand testId={`report-total-${side}`}
                          values={side === 'debit' ? shown!.total_assets : shown!.total_liabilities} />
                      </tbody>
                    </ReportTable>
                  </div>
                )
              })}
            </div>
          </CollapseProvider>
          {!shown!.balanced && <p role="status" className="px-4 pt-3 text-xs text-danger">{t('reports.unbalanced')}</p>}
        </ReportCard>
      )}
    </ReportPage>
  )
}

interface SideSection {
  type: string
  nodes: TreeNode[]
}

// balanceSides sorts the sections onto their side, equity with the
// results of the years not closed yet as a heading of their own.
export function balanceSides(data: BalanceSheet, filter: ReportFilter, open: (id: string, column?: number) => void, openYears: string) {
  const side = (sections: StatementSection[], types: string[]): SideSection[] =>
    types.flatMap(type => {
      const s = sections.find(x => x.type === type)
      return s ? [{ type, nodes: sectionTree(s, filter.order, open) }] : []
    })
  const debit = side(data.assets, DEBIT_TYPES)
  const credit = side(data.liabilities, CREDIT_TYPES)
  if (data.result.some(v => v !== 0)) {
    const years: TreeNode = {
      key: 'year:open', name: openYears, values: data.result,
      children: (data.open_years ?? []).map(y => ({ key: `year:${y.year}`, name: y.year, values: y.amounts, children: [] })),
    }
    const equity = credit.find(s => s.type === 'equity')
    if (equity) equity.nodes = [...equity.nodes, years]
    else credit.unshift({ type: 'equity', nodes: [years] })
  }
  return { debit, credit }
}

// ProfitAndLossReport: revenue, cost of sales and gross profit, expenses
// and operating profit, then financial income and expenses and taxes down
// to the net profit, a column per part of the period.
function ProfitAndLossReport({ token, currency, lang, setLang, onAccount }: ReportProps) {
  const { t } = useTranslation('journal')
  const names = useRangeName()
  const [filter, setFilter] = useReportFilter('granular')
  const [percent, setPercent] = useState(false)
  const parts = partsOf(filter.range, filter.granularity ?? 'none')
  const ranges: DateRange[] = profitColumns(filter)
  const key = ranges.map(r => `${r.from}..${r.to}`).join(',')
  const { data, error, setError } = useReport<ProfitAndLoss>(() => getProfitAndLoss(token, ranges), [token, key])
  const onExport = (f: FileFormat) => exportProfitAndLoss(token, ranges, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const shown = data && data.ranges.length === ranges.length ? data : null
  const open = (id: string, column?: number) => onAccount(id, column === undefined ? spanOf(filter.range) : ranges[column])
  const trees = useMemo(() => (shown ? shown.sections.map(s => ({ s, nodes: sectionTree(s, filter.order, open) })) : []), [shown, filter.order, key])
  const collapse = useCollapse(useMemo(() => trees.flatMap(x => x.nodes), [trees]))
  const width = ranges.length
  const zero = Array<number>(width).fill(0)
  const totals = (type: string) => shown?.sections.find(s => s.type === type)?.totals ?? zero
  const has = (type: string) => trees.some(x => x.s.type === type)
  const minus = (a: number[], b: number[]) => a.map((v, i) => v - (b[i] ?? 0))
  const operating = minus(shown?.gross_margin ?? zero, totals('expenses'))
  const columns: Column[] = parts.map(p => ({ key: `${p.from}`, label: names.column(p) }))
  const section = (type: string, total: string) => has(type) && (
    <Section key={type} title={t(`reports.type.${type}` as 'reports.type.revenue')} span={1 + width * (percent ? 2 : 1)}>
      <CategoryRows nodes={trees.find(x => x.s.type === type)!.nodes} />
      <ReportTotal label={t(total as 'reports.totalRevenue')} values={totals(type)} />
    </Section>
  )
  const line = (label: string, values: number[], testId?: string) => (
    <tbody><ReportTotal label={t(label as 'reports.grossProfit')} values={values} grand testId={testId} /></tbody>
  )
  return (
    <ReportPage filter={filter} setFilter={setFilter} name={t('reports.names.profit')} orderable info="profit"
      lang={lang} setLang={setLang} onExport={onExport}>
      {error && <p role="alert" className="px-5 pt-3 text-xs text-danger">{error}</p>}
      {shown && shown.sections.length === 0 && <Empty filter={filter} />}
      {shown && shown.sections.length > 0 && (
        <ReportCard note={t('reports.excludingVat', { currency })}>
          <CollapseProvider value={collapse.context}>
            <PercentProvider revenue={percent ? totals('revenue') : null}>
              <div className="overflow-x-auto">
                <ReportTable label={t('reports.names.profit')} columns={columns} tools={(
                  <>
                    <CollapseAll collapse={collapse} />
                    <ReportTool pressed={percent} onClick={() => setPercent(p => !p)}><Percent size={13} />{t('reports.showPercentages')}</ReportTool>
                  </>
                )}>
                  {section('revenue', 'reports.totalRevenue')}
                  {section('cost_of_sales', 'reports.totalCostOfSales')}
                  {(has('revenue') || has('cost_of_sales')) && line('reports.grossProfit', shown.gross_margin)}
                  {section('expenses', 'reports.totalExpenses')}
                  {has('expenses') && line('reports.operatingProfit', operating)}
                  {section('financial', 'reports.totalFinancial')}
                  {section('taxes', 'reports.totalTaxes')}
                  {line('reports.netProfit', shown.result, 'report-net-result')}
                </ReportTable>
              </div>
            </PercentProvider>
          </CollapseProvider>
        </ReportCard>
      )}
    </ReportPage>
  )
}

// AgeingReport: what is open with each customer (debtors) or supplier
// (creditors) at the end of a month, by how old it is; a party unfolds
// into its documents.
// A party's own record, by the side of the ageing it is on.
const AGEING_PARTY: Record<AgeingSide, EntityType> = { debtors: 'customer', creditors: 'supplier' }

function AgeingReport({ token, currency, lang, setLang, side, navigate }: ReportProps & { side: AgeingSide }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const amount = useReportAmount()
  const [filter, setFilter] = useReportFilter('until')
  const date = untilDate(filter, today())
  const [open, setOpen] = useState<Set<string>>(new Set())
  const { data, error, setError } = useReport<Ageing>(() => getAgeing(token, side, date), [token, side, date])
  const onExport = (f: FileFormat) => exportAgeing(token, side, date, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const toggle = (id: string) => setOpen(s => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n })
  const docPath = (type: string, id: string) => (type === INVOICE_DOC ? entityPath('invoice', id) : `/incoming/${encodeURIComponent(id)}`)
  const buckets = [0, 1, 2, 3] as const
  const cell = 'px-4 py-1.5 text-right tabular-nums whitespace-nowrap'
  return (
    <ReportPage filter={filter} setFilter={setFilter} name={t(`reports.names.${side}`)} intro={t(`reports.${side}Intro`)}
      lang={lang} setLang={setLang} onExport={onExport}>
      {error && <p role="alert" className="px-5 pt-3 text-xs text-danger">{error}</p>}
      {data && data.parties.length === 0 && <Empty filter={filter} />}
      {data && data.parties.length > 0 && (
        <ReportCard note={t('reports.amountsIn', { currency })}>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[46rem] text-xs text-ink" aria-label={t(`reports.names.${side}`)}>
              <thead className="bg-sunken">
                <tr>
                  <th scope="col" className="px-4 py-2.5 text-left font-semibold">{t(`reports.party.${side}`)}</th>
                  {buckets.map(b => <th key={b} scope="col" className={`${cell} w-28 py-2.5 font-semibold`}>{t(`reports.bucket.${b}`)}</th>)}
                  <th scope="col" className={`${cell} w-32 py-2.5 font-semibold`}>{t('reports.total')}</th>
                </tr>
              </thead>
              <tbody>
                {data.parties.map(p => {
                  const key = p.party_id || '-'
                  const shown = open.has(key)
                  return (
                    <Fragment key={key}>
                      <tr className="hover:bg-hover/40">
                        <th scope="row" className="px-4 py-1.5 text-left font-normal">
                          <button type="button" aria-expanded={shown} className="inline-flex items-center gap-1 text-accent hover:underline" onClick={() => toggle(key)}>
                            {shown ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                            <EntityHoverCard type={AGEING_PARTY[side]} id={p.name ? p.party_id : null}>{p.name || t('reports.noParty')}</EntityHoverCard>
                          </button>
                        </th>
                        {p.buckets.map((a, i) => <td key={i} className={cell}>{a === 0 ? '' : amount(a)}</td>)}
                        <td className={`${cell} font-medium`}>{amount(p.total)}</td>
                      </tr>
                      {shown && p.items.map(it => (
                        <tr key={it.document_id} className="bg-sunken/40">
                          <td className="pl-10 pr-4 py-1.5">
                            <EntityHoverCard type="invoice" id={it.document_type === INVOICE_DOC ? it.document_id : null}>
                              <button type="button" onClick={() => navigate(docPath(it.document_type, it.document_id))} className="text-accent hover:underline">
                                {it.number || t('reports.noNumber')}
                              </button>
                            </EntityHoverCard>
                            <span className="ml-2 text-2xs text-ink-4">
                              {formatDate(it.date)}{it.due_date ? ` · ${t('reports.due', { date: formatDate(it.due_date) })}` : ''} · {t('reports.days', { count: it.days })}
                            </span>
                          </td>
                          {buckets.map(b => <td key={b} className={cell}>{b === it.bucket ? amount(it.open_minor) : null}</td>)}
                          <td />
                        </tr>
                      ))}
                    </Fragment>
                  )
                })}
              </tbody>
              <tfoot>
                <tr className="font-semibold [&>*]:pt-6" data-testid="ageing-totals">
                  <th scope="row" className="px-4 py-1.5 text-left">{t('reports.total')}</th>
                  {data.totals.map((a, i) => <td key={i} className={cell}>{amount(a)}</td>)}
                  <td className={cell}>{amount(data.total)}</td>
                </tr>
              </tfoot>
            </table>
          </div>
        </ReportCard>
      )}
    </ReportPage>
  )
}

// StockValuationReport: the stock on hand at the end of a month at cost,
// per product, against the stock account while the shop keeps stock in
// the books.
function StockValuationReport({ token, currency, lang, setLang }: ReportProps) {
  const { t } = useTranslation('journal')
  const amount = useReportAmount()
  const [filter, setFilter] = useReportFilter('until')
  const date = untilDate(filter, today())
  const { data, error, setError } = useReport<StockValuation>(() => getStockValuation(token, date), [token, date])
  const onExport = (f: FileFormat) => exportStockValuation(token, date, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const cell = 'px-4 py-1.5 text-right tabular-nums whitespace-nowrap'
  return (
    <ReportPage filter={filter} setFilter={setFilter} name={t('reports.names.stock')} intro={t('reports.stockIntro')}
      lang={lang} setLang={setLang} onExport={onExport}>
      {error && <p role="alert" className="px-5 pt-3 text-xs text-danger">{error}</p>}
      {data && (
        <ReportCard note={t('reports.amountsIn', { currency })}>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[40rem] text-xs text-ink" aria-label={t('reports.names.stock')}>
              <thead className="bg-sunken">
                <tr>
                  <th scope="col" className="px-4 py-2.5 text-left font-semibold w-32">{t('reports.sku')}</th>
                  <th scope="col" className="px-4 py-2.5 text-left font-semibold">{t('reports.product')}</th>
                  <th scope="col" className={`${cell} w-24 py-2.5 font-semibold`}>{t('reports.quantity')}</th>
                  <th scope="col" className={`${cell} w-32 py-2.5 font-semibold`}>{t('reports.unitCost')}</th>
                  <th scope="col" className={`${cell} w-36 py-2.5 font-semibold`}>{t('reports.value')}</th>
                </tr>
              </thead>
              <tbody>
                {data.rows.length === 0 && <tr><td colSpan={5} className="px-5 py-8 text-center text-ink-3">{t('reports.noStock')}</td></tr>}
                {data.rows.map(r => (
                  <tr key={r.sku_id} className="hover:bg-hover/40">
                    <td className="px-4 py-1.5 text-2xs text-ink-4"><EntityLink type="sku" id={r.sku_id} className="hover:underline">{r.sku_code}</EntityLink></td>
                    <td className="px-4 py-1.5">{r.name}</td>
                    <td className={cell}>{r.quantity}</td>
                    <td className={cell}>{r.unit_cost == null ? <span className="text-warning">{t('reports.noCost')}</span> : amount(r.unit_cost)}</td>
                    <td className={cell}>{amount(r.value)}</td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="font-semibold [&>*]:pt-6" data-testid="stock-total">
                  <th scope="row" colSpan={4} className="px-4 py-1.5 text-left">{t('reports.total')}</th>
                  <td className={cell}>{amount(data.total)}</td>
                </tr>
                {data.booked != null && (
                  <>
                    <tr>
                      <th scope="row" colSpan={4} className="px-4 py-1.5 text-left font-normal">{t('reports.booked')}</th>
                      <td className={cell}>{amount(data.booked)}</td>
                    </tr>
                    <tr className="font-medium" data-testid="stock-difference">
                      <th scope="row" colSpan={4} className="px-4 py-1.5 text-left">{t('reports.difference')}</th>
                      <td className={clsx(cell, data.difference ? 'text-warning' : 'text-success')}>{amount(data.difference ?? 0)}</td>
                    </tr>
                  </>
                )}
              </tfoot>
            </table>
          </div>
          {data.unvalued > 0 && <p className="px-4 pt-3 text-xs text-ink-3">{t('reports.unvalued', { count: data.unvalued })}</p>}
          {data.booked == null && <p className="px-4 pt-3 text-xs text-ink-4">{t('reports.stockOff')}</p>}
        </ReportCard>
      )}
    </ReportPage>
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
  // onAccount opens an account's bookings over a period.
  onAccount: OpenAccount
  navigate: (to: string) => void
}

// Reports (/bookkeeping/reports): the balance sheet, the profit and
// loss account, the ageing of debtors and creditors, the stock valuation
// (each at /bookkeeping/reports/<sub>) and the audit file of a financial
// year. They share one filter in the address, so moving between them
// keeps the period. Every report downloads as PDF or CSV in the language
// picked for files.
export function ReportsView({ token, currency, path, onAccount, navigate }: {
  token: string
  currency: string
  // path is what follows /bookkeeping/reports.
  path: string
  onAccount: OpenAccount
  navigate: (to: string) => void
}) {
  const sub: ReportSub = (SUBS as string[]).includes(path) ? (path as ReportSub) : 'balance'
  const [lang, setLang] = useState<DocLang>('nl')
  const props: ReportProps = { token, currency, lang, setLang, onAccount, navigate }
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
