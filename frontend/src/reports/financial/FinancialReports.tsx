import { Fragment, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import clsx from 'clsx'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useAuth } from '../../auth/AuthContext'
import { useDateFormat } from '../../format/DateFormatProvider'
import { Money } from '../../format/amountVisibility'
import { today, yearOf } from '../../journal/lines'
import { useBooks } from '../../journal/useBooks'
import {
  exportAssetRegister, exportCashFlow, exportPartyTotals, exportRevenueAndCosts, exportVatByCode, getAssetRegister, getCashFlow, getPartyTotals,
  getRevenueAndCosts, getVatByCode,
} from '../../journal/reports/api'
import { Amount, Compare, DateField, Sections, StatementTable, TH, Toolbar, TotalRow, useReport } from '../../journal/reports/ReportsView'
import type {
  AssetRegister, AssetRegisterAmounts, CashAccount, CashFlow, DateRange, DocLang, FileFormat, Grain, PartySide, PartyTotals, RevenueAndCosts, StatementSection, VatByCode,
} from '../../journal/reports/types'
import { INVOICE_DOC } from '../../journal/reports/types'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { EntityLink } from '../../entities/EntityLink'
import { entityPath, type EntityType } from '../../entities/entityTypes'

// The financial reports under Reports: each reads the books (Financial ▸
// Bookkeeping) and needs a chart of accounts.

const thisYear = (): DateRange => ({ from: yearOf(today()).from, to: today() })

// Frame is a financial report's page: its title, and -- without a chart of
// accounts -- where to set one up instead of the report.
function Frame({ title, children }: { title: string; children: (props: { token: string; currency: string }) => ReactNode }) {
  const { t } = useTranslation('journal')
  const { token } = useAuth()
  const books = useBooks(token ?? '')
  return (
    <div className="flex flex-col h-full overflow-auto">
      <h2 className="px-5 pt-5 text-sm font-semibold text-ink">{title}</h2>
      {books.accounts !== null && books.accounts.length === 0 ? (
        <div className="px-5 py-3 space-y-2">
          <p className="text-xs text-ink-3">{t('noChart')}</p>
          <Link to="/settings/chart" className="inline-block text-xs text-accent hover:underline">{t('noChartLink')}</Link>
        </div>
      ) : books.accounts !== null && children({ token: token ?? '', currency: books.currency })}
    </div>
  )
}

function RangeFields({ range, setRange }: { range: DateRange; setRange: (f: (r: DateRange) => DateRange) => void }) {
  const { t } = useTranslation('journal')
  return (
    <>
      <DateField label={t('period.from')} value={range.from} onChange={from => setRange(r => ({ ...r, from }))} />
      <DateField label={t('period.to')} value={range.to} onChange={to => setRange(r => ({ ...r, to }))} />
    </>
  )
}

function useFileLang() {
  return useState<DocLang>('nl')
}

const accountPath = (id: string, r: DateRange) => `/bookkeeping/accounts/${encodeURIComponent(id)}?${new URLSearchParams({ from: r.from, to: r.to })}`

// CashFlowPage: each cash and bank account's money in and out over a
// period, by where it came from and went to.
export function CashFlowPage() {
  const { t } = useTranslation('journal')
  return <Frame title={t('fin.cashFlow.title')}>{p => <CashFlowReport {...p} />}</Frame>
}

function CashFlowReport({ token, currency }: { token: string; currency: string }) {
  const { t } = useTranslation('journal')
  const navigate = useNavigate()
  const [range, setRange] = useState<DateRange>(thisYear)
  const [lang, setLang] = useFileLang()
  const { data, error, setError } = useReport<CashFlow>(() => getCashFlow(token, range), [token, range.from, range.to])
  const onExport = (f: FileFormat) => exportCashFlow(token, range, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const account = (a: CashAccount, total: boolean) => (
    <Fragment key={a.account_id || 'total'}>
      <tr className={clsx(total ? 'border-t-2 border-line' : 'border-t border-line')}>
        <td className="px-3 pt-3 pb-1 font-mono text-ink-3 w-24">{a.code}</td>
        <td className="px-3 pt-3 pb-1 font-semibold text-ink">
          {total ? t('fin.cashFlow.allAccounts') : (
            <button type="button" className="hover:underline" onClick={() => navigate(accountPath(a.account_id, range))}>{a.name}</button>
          )}
        </td>
        <td colSpan={2} />
        <td className="px-3 pt-3 pb-1 text-right tabular-nums text-ink-3">
          <span className="mr-2 text-2xs">{t('fin.cashFlow.opening')}</span><Money minor={a.opening} currency={currency} />
        </td>
      </tr>
      {a.lines.map(l => (
        <tr key={l.category} className="border-b border-line/40" data-testid={total ? undefined : `cash-${a.code}-${l.category}`}>
          <td />
          <td className="px-3 py-1.5 text-ink-2">{t(`fin.cashFlow.category.${l.category}`)}</td>
          <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={l.in} currency={currency} /></td>
          <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={l.out} currency={currency} /></td>
          <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={l.in - l.out} currency={currency} /></td>
        </tr>
      ))}
      <tr className="font-medium" data-testid={total ? 'cash-total' : undefined}>
        <td />
        <td className="px-3 py-1.5 text-ink-2">{t('fin.cashFlow.closing')}</td>
        <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={a.in} currency={currency} /></td>
        <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={a.out} currency={currency} /></td>
        <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={a.closing} currency={currency} /></td>
      </tr>
    </Fragment>
  )
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('fin.cashFlow.intro')}</p>
        <RangeFields range={range} setRange={setRange} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left w-24`} />
              <th className={`${TH} text-left`} />
              <th className={`${TH} text-right w-32`}>{t('fin.cashFlow.in')}</th>
              <th className={`${TH} text-right w-32`}>{t('fin.cashFlow.out')}</th>
              <th className={`${TH} text-right w-40`}>{t('reports.total')}</th>
            </tr>
          </thead>
          <tbody>
            {data.accounts.length === 0 && <tr><td colSpan={5} className="px-5 py-8 text-center text-ink-3">{t('fin.cashFlow.noAccounts')}</td></tr>}
            {data.accounts.map(a => account(a, false))}
            {data.accounts.length > 1 && account(data.total, true)}
          </tbody>
        </table>
      )}
    </>
  )
}

// columnsOf picks the current buckets' amounts (the first n) or the
// compared ones (the rest) of every row, total and result.
function columnsOf(sections: StatementSection[], from: number, to: number): StatementSection[] {
  const cut = (a: number[]) => a.slice(from, to)
  return sections.map(s => ({
    ...s, totals: cut(s.totals),
    groups: s.groups.map(g => ({ ...g, totals: cut(g.totals), rows: g.rows.map(r => ({ ...r, amounts: cut(r.amounts) })) })),
  }))
}

const sum = (a: number[]) => a.reduce((x, y) => x + y, 0)

// withTotals adds a total column, and the previous year's total when
// compared, to every row.
function withTotals(sections: StatementSection[], n: number, compared: boolean): StatementSection[] {
  const row = (a: number[]) => [...a.slice(0, n), sum(a.slice(0, n)), ...(compared ? [sum(a.slice(n))] : [])]
  return sections.map(s => ({
    ...s, totals: row(s.totals),
    groups: s.groups.map(g => ({ ...g, totals: row(g.totals), rows: g.rows.map(r => ({ ...r, amounts: row(r.amounts) })) })),
  }))
}

// RevenueCostsPage: revenue and costs per account per month or quarter,
// with the totals and the previous year's.
export function RevenueCostsPage() {
  const { t } = useTranslation('journal')
  return <Frame title={t('fin.trend.title')}>{p => <RevenueCostsReport {...p} />}</Frame>
}

function RevenueCostsReport({ token, currency }: { token: string; currency: string }) {
  const { t } = useTranslation('journal')
  const navigate = useNavigate()
  const { formatMonthYear } = useDateFormat()
  const [range, setRange] = useState<DateRange>(() => ({ from: yearOf(today()).from, to: yearOf(today()).to }))
  const [grain, setGrain] = useState<Grain>('month')
  const [compare, setCompare] = useState(false)
  const [lang, setLang] = useFileLang()
  const { data, error, setError } = useReport<RevenueAndCosts>(() => getRevenueAndCosts(token, range, grain, compare),
    [token, range.from, range.to, grain, compare])
  const onExport = (f: FileFormat) => exportRevenueAndCosts(token, range, grain, compare, f, lang)
    .catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const n = data?.buckets.length ?? 0
  const compared = (data?.compare.length ?? 0) > 0
  const label = (r: DateRange) => data?.grain === 'quarter'
    ? t('fin.trend.quarter', { q: Math.floor((Number(r.from.slice(5, 7)) - 1) / 3) + 1, year: r.from.slice(0, 4) })
    : formatMonthYear(r.to, { shortYear: true })
  const columns = data ? [...data.buckets.map(label), t('reports.total'), ...(compared ? [t('fin.trend.lastYear')] : [])] : []
  const totals = (a: number[]) => withTotals([{ type: 'revenue', groups: [], totals: a }], n, compared)[0].totals
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('fin.trend.intro')}</p>
        <RangeFields range={range} setRange={setRange} />
        <label className="text-2xs text-ink-4">{t('fin.trend.grain')}
          <select value={grain} onChange={e => setGrain(e.target.value as Grain)} className="mt-0.5 block w-28 rounded-md border border-line bg-raised px-2 py-1.5 text-xs text-ink">
            <option value="month">{t('fin.trend.month')}</option>
            <option value="quarter">{t('fin.trend.quarterly')}</option>
          </select>
        </label>
        <Compare on={compare} setOn={setCompare} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <div className="overflow-x-auto">
          <StatementTable columns={columns}>
            {data.sections.length === 0 && <tr><td colSpan={2 + columns.length} className="px-5 py-8 text-center text-ink-3">{t('reports.empty')}</td></tr>}
            <Sections sections={withTotals(columnsOf(data.sections, 0, n * (compared ? 2 : 1)), n, compared)} currency={currency}
              onAccount={id => navigate(accountPath(id, range))} />
            <TotalRow label={t('reports.grossMargin')} amounts={totals(data.gross_margin)} currency={currency} />
            <TotalRow label={t('reports.netResult')} amounts={totals(data.result)} currency={currency} grand testId="trend-net-result" />
          </StatementTable>
        </div>
      )}
    </>
  )
}

// A party's own record, by the side it is on.
const PARTY_ENTITY: Record<PartySide, EntityType> = { customers: 'customer', suppliers: 'supplier' }

const docPath = (type: string, id: string): string | null => {
  switch (type) {
    case INVOICE_DOC: return entityPath('invoice', id)
    case 'incoming_document': return `/incoming/${encodeURIComponent(id)}`
    case 'journal_entry': return `/bookkeeping/entries/${encodeURIComponent(id)}`
  }
  return null
}

// PartyTotalsPage: revenue per customer or costs per supplier, largest
// first, each with the documents it came from.
export function PartyTotalsPage() {
  const { t } = useTranslation('journal')
  return <Frame title={t('fin.parties.title')}>{p => <PartyTotalsReport {...p} />}</Frame>
}

const TOP = 10

function PartyTotalsReport({ token, currency }: { token: string; currency: string }) {
  const { t } = useTranslation('journal')
  const navigate = useNavigate()
  const { formatDate } = useDateFormat()
  const [side, setSide] = useState<PartySide>('customers')
  const [range, setRange] = useState<DateRange>(thisYear)
  const [all, setAll] = useState(false)
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [lang, setLang] = useFileLang()
  const { data, error, setError } = useReport<PartyTotals>(() => getPartyTotals(token, side, range), [token, side, range.from, range.to])
  const onExport = (f: FileFormat) => exportPartyTotals(token, side, range, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  const toggle = (id: string) => setOpen(s => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n })
  const shown = data ? (all ? data.parties : data.parties.slice(0, TOP)) : []
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t(`fin.parties.intro.${side}`)}</p>
        <div role="group" aria-label={t('fin.parties.side')} className="flex items-center gap-0.5 bg-raised border border-line rounded-lg p-0.5 mb-0.5">
          {(['customers', 'suppliers'] as const).map(s => (
            <button key={s} type="button" aria-pressed={side === s} onClick={() => { setSide(s); setOpen(new Set()) }}
              className={clsx('px-3 py-1 rounded-md text-xs font-medium', side === s ? 'bg-accent-solid text-white' : 'text-ink-3 hover:text-ink-2')}>
              {t(`fin.parties.${s}`)}
            </button>
          ))}
        </div>
        <RangeFields range={range} setRange={setRange} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left`}>{t(`fin.parties.party.${side}`)}</th>
              <th className={`${TH} text-right w-24`}>{t('fin.parties.share')}</th>
              <th className={`${TH} text-right w-36`}>{t(`fin.parties.amount.${side}`)}</th>
            </tr>
          </thead>
          <tbody>
            {data.parties.length === 0 && <tr><td colSpan={3} className="px-5 py-8 text-center text-ink-3">{t('reports.empty')}</td></tr>}
            {shown.map(p => {
              const expanded = open.has(p.party_id)
              return (
                <Fragment key={p.party_id}>
                  <tr className="border-b border-line/60 hover:bg-hover/50 cursor-pointer" onClick={() => toggle(p.party_id)}>
                    <td className="px-3 py-2">
                      <button type="button" aria-expanded={expanded} className="flex items-center gap-1 text-ink" onClick={e => { e.stopPropagation(); toggle(p.party_id) }}>
                        {expanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                        <EntityHoverCard type={PARTY_ENTITY[side]} id={p.name ? p.party_id : null}>{p.name || t('fin.parties.removed')}</EntityHoverCard>
                      </button>
                    </td>
                    <td className="px-3 py-2 text-right tabular-nums text-ink-3">
                      {data.total !== 0 ? `${Math.round((p.amount / data.total) * 1000) / 10}%` : ''}
                    </td>
                    <td className="px-3 py-2 text-right tabular-nums font-medium"><Money minor={p.amount} currency={currency} /></td>
                  </tr>
                  {expanded && p.documents.map(d => {
                    const to = docPath(d.type, d.id)
                    return (
                      <tr key={`${d.type}-${d.id}`} className="border-b border-line/30 bg-sunken/40">
                        <td className="pl-9 pr-3 py-1.5">
                          {to ? (
                            <EntityHoverCard type="invoice" id={d.type === INVOICE_DOC ? d.id : null}>
                              <button type="button" onClick={() => navigate(to)} className="text-accent hover:underline">{t(`fin.parties.doc.${d.type}`, { defaultValue: d.type })}</button>
                            </EntityHoverCard>
                          ) : t(`fin.parties.doc.${d.type}`, { defaultValue: d.type })}
                          <span className="ml-2 text-2xs text-ink-4">{formatDate(d.date)}</span>
                        </td>
                        <td />
                        <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={d.amount} currency={currency} /></td>
                      </tr>
                    )
                  })}
                </Fragment>
              )
            })}
          </tbody>
          {data.parties.length > 0 && (
            <tfoot>
              <tr className="font-semibold text-ink border-t-2 border-line" data-testid="party-total">
                <td className="px-3 py-2">{t('reports.total')}</td>
                <td />
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.total} currency={currency} /></td>
              </tr>
            </tfoot>
          )}
        </table>
      )}
      {data && data.parties.length > TOP && (
        <button type="button" className="mx-5 my-3 self-start text-xs text-accent hover:underline" onClick={() => setAll(a => !a)}>
          {all ? t('fin.parties.showTop', { count: TOP }) : t('fin.parties.showAll', { count: data.parties.length })}
        </button>
      )}
    </>
  )
}

// VatByCodePage: each VAT code's turnover or costs, VAT owed and VAT to
// reclaim over a period.
export function VatByCodePage() {
  const { t } = useTranslation('journal')
  return <Frame title={t('fin.vat.title')}>{p => <VatByCodeReport {...p} />}</Frame>
}

function rate(bp: number, language: string): string {
  return `${(bp / 100).toLocaleString(language, { maximumFractionDigits: 2 })}%`
}

function VatByCodeReport({ token, currency }: { token: string; currency: string }) {
  const { t, i18n } = useTranslation('journal')
  const [range, setRange] = useState<DateRange>(thisYear)
  const [lang, setLang] = useFileLang()
  const { data, error, setError } = useReport<VatByCode>(() => getVatByCode(token, range), [token, range.from, range.to])
  const onExport = (f: FileFormat) => exportVatByCode(token, range, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('fin.vat.intro')}</p>
        <RangeFields range={range} setRange={setRange} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left`}>{t('fin.vat.code')}</th>
              <th className={`${TH} text-right w-20`}>{t('fin.vat.rate')}</th>
              <th className={`${TH} text-left w-28`}>{t('fin.vat.boxes')}</th>
              <th className={`${TH} text-right w-36`}>{t('fin.vat.base')}</th>
              <th className={`${TH} text-right w-32`}>{t('fin.vat.owed')}</th>
              <th className={`${TH} text-right w-32`}>{t('fin.vat.reclaim')}</th>
            </tr>
          </thead>
          <tbody>
            {data.rows.length === 0 && <tr><td colSpan={6} className="px-5 py-8 text-center text-ink-3">{t('reports.empty')}</td></tr>}
            {data.rows.map(r => (
              <tr key={r.code_id} className="border-b border-line/40">
                <td className="px-3 py-1.5 text-ink">
                  {r.name}
                  {r.country && <span className="ml-2 rounded bg-sunken px-1.5 py-0.5 text-2xs text-ink-3">{t('fin.vat.oss', { country: r.country })}</span>}
                </td>
                <td className="px-3 py-1.5 text-right tabular-nums text-ink-3">{rate(r.rate_basis_points, i18n.language)}</td>
                <td className="px-3 py-1.5 text-ink-3">{r.boxes.join(', ')}</td>
                <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={r.base} currency={currency} /></td>
                <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={r.owed} currency={currency} /></td>
                <td className="px-3 py-1.5 text-right tabular-nums"><Amount minor={r.reclaim} currency={currency} /></td>
              </tr>
            ))}
          </tbody>
          {data.rows.length > 0 && (
            <tfoot>
              <tr className="font-semibold text-ink border-t-2 border-line" data-testid="vat-totals">
                <td className="px-3 py-2" colSpan={4}>{t('reports.total')}</td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.owed} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={data.reclaim} currency={currency} /></td>
              </tr>
            </tfoot>
          )}
        </table>
      )}
      {data && <p className="px-5 py-3 text-2xs text-ink-4">{t('fin.vat.note')}</p>}
    </>
  )
}

// AssetRegisterPage: every fixed asset the shop had in a period -- its
// cost, what was written off before and in the period, what left with a
// disposal, and what stands at the end.
export function AssetRegisterPage() {
  const { t } = useTranslation('journal')
  return <Frame title={t('fin.assetRegister.title')}>{p => <AssetRegisterReport {...p} />}</Frame>
}

const REGISTER_COLUMNS = ['costStart', 'additions', 'accumulatedStart', 'depreciation', 'disposed', 'costEnd', 'accumulatedEnd', 'bookValue'] as const

function registerAmounts(a: AssetRegisterAmounts): number[] {
  return [a.cost_start, a.additions, a.accumulated_start, a.depreciation, a.disposed_cost - a.disposed_accumulated,
    a.cost_end, a.accumulated_end, a.book_value_end]
}

function AssetRegisterReport({ token, currency }: { token: string; currency: string }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [range, setRange] = useState<DateRange>(thisYear)
  const [lang, setLang] = useFileLang()
  const { data, error, setError } = useReport<AssetRegister>(() => getAssetRegister(token, range), [token, range.from, range.to])
  const onExport = (f: FileFormat) => exportAssetRegister(token, range, f, lang).catch(e => setError(apiErrorText(e) ?? t('reports.exportFailed')))
  return (
    <>
      <Toolbar lang={lang} setLang={setLang} onExport={onExport}>
        <p className="text-xs text-ink-4 basis-full">{t('fin.assetRegister.intro')}</p>
        <RangeFields range={range} setRange={setRange} />
      </Toolbar>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && data.rows.length === 0 && <p className="px-5 py-3 text-xs text-ink-3">{t('fin.assetRegister.empty')}</p>}
      {data && data.rows.length > 0 && (
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className={`${TH} text-left w-24`}>{t('fin.assetRegister.bought')}</th>
              <th className={`${TH} text-left`}>{t('fin.assetRegister.asset')}</th>
              {REGISTER_COLUMNS.map(c => <th key={c} className={`${TH} text-right`}>{t(`fin.assetRegister.col.${c}`)}</th>)}
            </tr>
          </thead>
          <tbody>
            {data.rows.map(r => (
              <tr key={r.asset_id} className="border-b border-line/40" data-testid={`register-${r.asset_id}`}>
                <td className="px-3 py-1.5 text-ink-3 tabular-nums">{formatDate(r.purchase_date)}</td>
                <td className="px-3 py-1.5">
                  <EntityLink type="fixed-asset" id={r.asset_id} className="text-ink hover:underline">{r.name}</EntityLink>
                  {r.disposed_on && <span className="ml-2 text-2xs text-ink-4">{t('fin.assetRegister.disposedOn', { date: formatDate(r.disposed_on) })}</span>}
                </td>
                {registerAmounts(r).map((a, i) => <td key={i} className="px-3 py-1.5 text-right tabular-nums"><Amount minor={a} currency={currency} /></td>)}
              </tr>
            ))}
            <TotalRow label={t('fin.assetRegister.total')} amounts={registerAmounts(data.totals)} currency={currency} grand testId="register-total" />
          </tbody>
        </table>
      )}
    </>
  )
}
