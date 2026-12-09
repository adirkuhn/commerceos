import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import clsx from 'clsx'
import { BarChart3, ChevronDown, ChevronLeft, ChevronRight, Download, Info, Landmark, Receipt, Scale, Wallet } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { MenuButton } from '../../components/common/MenuButton'
import { input, primary, secondary } from '../../bank/ui'
import { today as todayOf } from '../lines'
import { MonthRangePicker } from './MonthRangePicker'
import { useRangeName } from './periodNames'
import {
  GRANULARITIES, ORDERS, readFilter, shiftRange, writeFilter, yearOfMonth, type FilterKind, type Granularity, type MonthRange, type Order,
  type ReportFilter,
} from './reportFilter'
import type { DocLang, FileFormat } from './types'

export const DOC_LANGS: DocLang[] = ['nl', 'en', 'pt-BR']

// useReportFilter is the report's filter from the address, with the
// defaults where it says nothing (this quarter per month); setFilter
// writes it back as a step Back undoes.
export function useReportFilter(kind: FilterKind): [ReportFilter, (f: ReportFilter) => void] {
  const [params, setParams] = useSearchParams()
  const today = todayOf()
  const raw = params.toString()
  const filter = useMemo(() => readFilter(new URLSearchParams(raw), kind, today), [raw, kind, today])
  const set = useCallback((f: ReportFilter) => setParams(prev => writeFilter(prev, f, today)), [setParams, today])
  return [filter, set]
}

// useFilterLabel is what the filter button says: "Balance sheet for
// quarter 4 2026 per month".
export function useFilterLabel(filter: ReportFilter, name: string) {
  const { t } = useTranslation('journal')
  const names = useRangeName()
  const period = names.range(filter.range)
  if (filter.kind === 'until') return t('reports.filter.label.until', { name, period })
  if (!filter.granularity || filter.granularity === 'none') return t('reports.filter.label.period', { name, period })
  return t('reports.filter.label.granular', { name, period, per: t(`reports.filter.per.${filter.granularity}`) })
}

export type InfoKey = 'balance' | 'profit'
const INFO_ICONS: Record<InfoKey, ReactNode[]> = {
  balance: [<Landmark key="0" size={16} />, <Scale key="1" size={16} />, <Wallet key="2" size={16} />],
  profit: [<BarChart3 key="0" size={16} />, <Receipt key="1" size={16} />, <Wallet key="2" size={16} />],
}

interface PageProps {
  filter: ReportFilter
  setFilter: (f: ReportFilter) => void
  // name is the report's name in its filter button.
  name: string
  // comparable offers the columns as "Compare periods", with No comparison.
  comparable?: boolean
  // orderable offers the accounts' order.
  orderable?: boolean
  info?: InfoKey
  // intro is a report's own explanation, behind More information.
  intro?: string
  lang: DocLang
  setLang: (l: DocLang) => void
  onExport?: (format: FileFormat) => void
  // actions sit before Export, such as a switch of the report's own.
  actions?: ReactNode
  children: ReactNode
}

// ReportPage is the page every report shares: the filter button saying
// what is shown, with buttons to the period before and after; More
// information and Export; the report below.
export function ReportPage({ filter, setFilter, name, comparable = false, orderable = false, info, intro, lang, setLang, onExport, actions, children }: PageProps) {
  const { t } = useTranslation('journal')
  const label = useFilterLabel(filter, name)
  const infoId = useId()
  const [infoShown, setInfoShown] = useState(false)
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 px-5 pt-4">
        <FilterPanel label={label} filter={filter} setFilter={setFilter} comparable={comparable} orderable={orderable} />
        {filter.kind === 'granular' && <Steps filter={filter} setFilter={setFilter} />}
        <div className="ml-auto flex items-center gap-2">
          {(info || intro) && (
            <button type="button" className={clsx(secondary, infoShown && 'bg-hover')} aria-label={t('reports.moreInfo')} title={t('reports.moreInfo')}
              aria-expanded={infoShown} aria-controls={infoId} onClick={() => setInfoShown(s => !s)}>
              <Info size={14} />
            </button>
          )}
          {actions}
          {onExport && (
            <>
              <label className="sr-only" htmlFor={`${infoId}-lang`}>{t('reports.docLang')}</label>
              <select id={`${infoId}-lang`} value={lang} onChange={e => setLang(e.target.value as DocLang)} className={`${input.replace('w-full', 'w-auto')}`} title={t('reports.docLang')}>
                {DOC_LANGS.map(l => <option key={l} value={l}>{t(`vat.lang.${l}`)}</option>)}
              </select>
              <MenuButton label={t('reports.export')} icon={<Download size={13} />} items={[
                { label: 'PDF', onSelect: () => onExport('pdf') },
                { label: 'CSV', onSelect: () => onExport('csv') },
              ]} />
            </>
          )}
        </div>
      </div>
      {infoShown && <InfoPanel id={infoId} info={info} intro={intro} />}
      {children}
    </>
  )
}

function InfoPanel({ id, info, intro }: { id: string; info?: InfoKey; intro?: string }) {
  const { t } = useTranslation('journal')
  return (
    <section id={id} className="mx-5 mt-4 rounded-xl border border-line bg-raised p-4">
      {info ? (
        <>
          <h2 className="text-sm font-semibold text-ink">{t(`reports.info.${info}.title`)}</h2>
          <p className="mt-1 text-xs text-ink-3">{t(`reports.info.${info}.text`)}</p>
          <ol className="mt-3 grid gap-3 sm:grid-cols-3">
            {(['0', '1', '2'] as const).map((i, n) => (
              <li key={i} className="flex gap-2">
                <span className="mt-0.5 text-accent" aria-hidden="true">{INFO_ICONS[info][n]}</span>
                <span>
                  <span className="block text-xs font-semibold text-ink">{t(`reports.info.${info}.steps.${i}.title`)}</span>
                  <span className="block text-xs text-ink-3">{t(`reports.info.${info}.steps.${i}.text`)}</span>
                </span>
              </li>
            ))}
          </ol>
        </>
      ) : (
        <p className="text-xs text-ink-3">{intro}</p>
      )}
    </section>
  )
}

// Steps go to the period before and after the one shown, named after where they go.
function Steps({ filter, setFilter }: { filter: ReportFilter; setFilter: (f: ReportFilter) => void }) {
  const { t } = useTranslation('journal')
  const names = useRangeName()
  const step = (by: number) => {
    const range = shiftRange(filter.range, by)
    const name = t('reports.filter.goTo', { period: names.range(range) })
    return (
      <button type="button" className={clsx(secondary, by < 0 ? 'rounded-r-none' : 'rounded-l-none -ml-px')} aria-label={name} title={name}
        onClick={() => setFilter({ ...filter, range })}>
        {by < 0 ? <ChevronLeft size={14} /> : <ChevronRight size={14} />}
      </button>
    )
  }
  return <div className="inline-flex">{step(-1)}{step(1)}</div>
}

// FilterPanel is the button saying what the report shows; it drops down
// the period picker and, for a report in columns, what a column covers
// and the order of the accounts. Filter applies them.
function FilterPanel({ label, filter, setFilter, comparable, orderable }: {
  label: string
  filter: ReportFilter
  setFilter: (f: ReportFilter) => void
  comparable: boolean
  orderable: boolean
}) {
  const { t } = useTranslation('journal')
  const [open, setOpen] = useState(false)
  const id = useId()
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!open) return
    const away = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false) }
    const esc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    document.addEventListener('mousedown', away)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('keydown', esc)
    }
  }, [open])
  return (
    <div className="relative" ref={root}>
      <button ref={button} type="button" className={`${secondary} max-w-[calc(100vw-2rem)] text-sm`} aria-expanded={open} aria-controls={id}
        onClick={() => setOpen(o => !o)} data-testid="report-filter">
        <span className="truncate">{label}</span>
        <ChevronDown size={14} className={clsx('shrink-0 transition-transform', open && 'rotate-180')} />
      </button>
      {open && (
        <section id={id} role="search" aria-label={t('reports.filter.title')}
          className="absolute left-0 z-30 mt-1 w-[min(46rem,calc(100vw-2rem))] rounded-xl border border-line bg-raised p-4 shadow-xl">
          <FilterForm filter={filter} comparable={comparable} orderable={orderable} onApply={f => { setFilter(f); setOpen(false) }} />
        </section>
      )}
    </div>
  )
}

function FilterForm({ filter, comparable, orderable, onApply }: {
  filter: ReportFilter
  comparable: boolean
  orderable: boolean
  onApply: (f: ReportFilter) => void
}) {
  const { t } = useTranslation('journal')
  const headingId = useId()
  const [range, setRange] = useState<MonthRange>(filter.range)
  const [granularity, setGranularity] = useState<Granularity | undefined>(filter.granularity)
  const [order, setOrder] = useState<Order>(filter.order)
  const changed = range.from !== filter.range.from || range.to !== filter.range.to || granularity !== filter.granularity || order !== filter.order
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!changed) return
    // A position looks back from the last month picked.
    onApply({ ...filter, range: filter.kind === 'until' ? { from: range.to, to: range.to } : range, granularity, order })
  }
  return (
    <form aria-labelledby={headingId} onSubmit={submit} className="space-y-4">
      <h2 id={headingId} className="text-xs font-semibold text-ink">{t('reports.filter.advanced')}</h2>
      <MonthRangePicker value={range} onChange={setRange} thisYear={Math.max(Number(todayOf().slice(0, 4)), yearOfMonth(filter.range.to))} />
      {granularity && (
        <TagChoice legend={t(comparable ? 'reports.filter.comparePeriods' : 'reports.filter.showPer')} value={granularity}
          onChange={g => setGranularity(g as Granularity)}
          options={[
            ...(comparable ? [{ value: 'none', label: t('reports.filter.noComparison') }] : []),
            ...GRANULARITIES.map(g => ({ value: g, label: t(`reports.filter.granularities.${g}` as 'reports.filter.granularities.month') })),
          ]} />
      )}
      {orderable && (
        <TagChoice legend={t('reports.filter.sortBy')} value={order} onChange={o => setOrder(o as Order)}
          options={ORDERS.map(o => ({ value: o, label: t(`reports.filter.orders.${o}` as 'reports.filter.orders.code') }))} />
      )}
      <div className="border-t border-line pt-3">
        <button type="submit" className={primary} disabled={!changed}>{t('reports.filter.apply')}</button>
      </div>
    </form>
  )
}

// TagChoice is one choice of a few, as a row of tags.
function TagChoice({ legend, value, onChange, options }: {
  legend: string
  value: string
  onChange: (v: string) => void
  options: { value: string; label: string }[]
}) {
  const name = useId()
  return (
    <fieldset>
      <legend className="mb-1.5 text-2xs font-medium text-ink-4">{legend}</legend>
      <div className="flex flex-wrap gap-1.5">
        {options.map(o => (
          <label key={o.value} className={clsx('cursor-pointer rounded-full border px-3 py-1 text-xs',
            o.value === value ? 'border-accent bg-accent/10 text-accent font-medium' : 'border-line text-ink-3 hover:bg-hover')}>
            <input type="radio" className="sr-only" name={name} value={o.value} checked={o.value === value} onChange={() => onChange(o.value)} />
            {o.label}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

// Empty says there is nothing for the period.
export function Empty({ filter }: { filter: ReportFilter }) {
  const { t } = useTranslation('journal')
  const names = useRangeName()
  return (
    <section className="mx-5 my-4 grid place-items-center rounded-xl border border-line bg-raised px-4 py-16 text-center">
      <h2 className="text-lg font-semibold text-ink">{t('reports.noInformation', { period: names.range(filter.range) })}</h2>
    </section>
  )
}

export type { FilterKind }
