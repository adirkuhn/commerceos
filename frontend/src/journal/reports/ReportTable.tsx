import { createContext, Fragment, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import clsx from 'clsx'
import { ChevronDown } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAmountVisibility } from '../../format/amountVisibility'
import type { Order } from './reportFilter'
import type { StatementSection } from './types'

const MASK = '••••'

// useReportAmount writes an amount the way the reports do: two decimals,
// no currency (the report says it once), masked while amounts are hidden.
export function useReportAmount() {
  const { i18n } = useTranslation()
  const { visible } = useAmountVisibility()
  return useMemo(() => {
    const format = new Intl.NumberFormat(i18n.language, { minimumFractionDigits: 2, maximumFractionDigits: 2 })
    return (minor: number) => (visible ? format.format(minor / 100) : MASK)
  }, [i18n.language, visible])
}

// The revenue of each column while amounts also show as a share of it.
const PercentContext = createContext<number[] | null>(null)

export function PercentProvider({ revenue, children }: { revenue: number[] | null; children: ReactNode }) {
  return <PercentContext.Provider value={revenue}>{children}</PercentContext.Provider>
}

export interface Column {
  key: string
  label: ReactNode
}

const cell = 'px-4 py-1.5'
const amountCell = `${cell} text-right whitespace-nowrap tabular-nums`
// The row names stay in view while the amounts scroll under them.
const nameCell = 'sticky left-0 z-[1] bg-raised'

// Column widths in rem. Every report table of a page uses the same ones,
// so the debit and credit sides line up; the names take what is left,
// never less than NAME_MIN, and past that the table scrolls.
const NAME_MIN = 14
const AMOUNT_WIDTH = 8
const PERCENT_WIDTH = 4

// ReportCard is the frame a report sits in, with its note under it.
export function ReportCard({ children, note }: { children: ReactNode; note?: string }) {
  return (
    <section className="mx-5 my-4 shrink-0 rounded-xl border border-line bg-raised overflow-hidden">
      {children}
      {note && <p className="px-4 pt-1 pb-4 text-xs text-ink-4">{note}</p>}
    </section>
  )
}

// ReportTable is a report's table: the tools in its corner, a column per
// part of the period.
export function ReportTable({ label, columns, tools, children }: { label: string; columns: Column[]; tools?: ReactNode; children: ReactNode }) {
  const { t } = useTranslation('journal')
  const percent = useContext(PercentContext)
  const minWidth = NAME_MIN + columns.length * (AMOUNT_WIDTH + (percent ? PERCENT_WIDTH : 0))
  return (
    <div className="overflow-x-auto">
    <table className="w-full table-fixed text-xs text-ink" style={{ minWidth: `${minWidth}rem` }} aria-label={label}>
      <colgroup>
        <col />
        {columns.map(c => (
          <Fragment key={c.key}>
            <col style={{ width: `${AMOUNT_WIDTH}rem` }} />
            {percent && <col style={{ width: `${PERCENT_WIDTH}rem` }} />}
          </Fragment>
        ))}
      </colgroup>
      <thead className="bg-sunken">
        <tr>
          <th scope="col" className={`${cell} sticky left-0 z-[1] bg-sunken py-2.5 text-left font-normal whitespace-nowrap`}>{tools}</th>
          {columns.map(c => (
            <Fragment key={c.key}>
              <th scope="col" className={`${amountCell} py-2.5 font-semibold`}>{c.label}</th>
              {percent && <th scope="col" className={`${cell} text-right font-normal text-ink-4`}><abbr title={t('reports.percentOfRevenue')} className="no-underline">%</abbr></th>}
            </Fragment>
          ))}
        </tr>
      </thead>
      {children}
    </table>
    </div>
  )
}

// Section is a titled part of a report, such as Revenue, with its rows.
export function Section({ title, span, children }: { title?: string; span: number; children: ReactNode }) {
  return (
    <tbody>
      {title && (
        <tr>
          <th scope="rowgroup" colSpan={span} className={`${cell} pt-6 text-left font-semibold`}><span className="sticky left-4">{title}</span></th>
        </tr>
      )}
      {children}
    </tbody>
  )
}

// Amounts is a row's amounts; with onOpen, those not zero open what makes them up.
export function Amounts({ values, onOpen }: { values: number[]; onOpen?: (column: number) => void }) {
  const amount = useReportAmount()
  const revenue = useContext(PercentContext)
  const { i18n } = useTranslation()
  const share = (v: number, i: number) => {
    const base = revenue?.[i] ?? 0
    return base === 0 ? '' : new Intl.NumberFormat(i18n.language, { style: 'percent', maximumFractionDigits: 1 }).format(v / base)
  }
  return (
    <>
      {values.map((v, i) => (
        <Fragment key={i}>
          <td className={amountCell}>
            {v !== 0 && onOpen
              ? <button type="button" className="text-accent hover:underline tabular-nums" onClick={() => onOpen(i)}>{amount(v)}</button>
              : amount(v)}
          </td>
          {revenue && <td className={`${cell} text-right text-ink-4 whitespace-nowrap`}>{share(v, i)}</td>}
        </Fragment>
      ))}
    </>
  )
}

// TotalRow adds up what is above it, such as Total revenue or Gross profit.
export function TotalRow({ label, values, grand = false, testId }: { label: ReactNode; values: number[]; grand?: boolean; testId?: string }) {
  return (
    <tr className={clsx(grand ? 'font-semibold [&>*]:pt-6' : '[&>*]:border-t [&>*]:border-line')} data-testid={testId}>
      <th scope="row" className={`${cell} ${nameCell} text-left font-normal truncate`}>{label}</th>
      <Amounts values={values} />
    </tr>
  )
}

// TreeNode is an account, or a heading with its accounts under it, its
// amounts those of everything under it.
export interface TreeNode {
  key: string
  name: string
  code?: string
  sortCode?: string
  taxonomy?: string
  values: number[]
  children: TreeNode[]
  // open shows what makes the node up: over the whole period, or the
  // column's part of it.
  open?: (column?: number) => void
}

export function compareNodes(order: Order) {
  const name = (a: TreeNode, b: TreeNode) => a.name.localeCompare(b.name)
  const by = (key: (n: TreeNode) => string) => (a: TreeNode, b: TreeNode) => key(a).localeCompare(key(b), undefined, { numeric: true }) || name(a, b)
  if (order === 'code') return by(n => n.sortCode ?? n.code ?? '')
  if (order === 'rgs') return by(n => n.taxonomy ?? '')
  return name
}

// sectionTree turns a statement section into rows: an account on its own
// when its group has no heading, otherwise the heading with its accounts
// under it. open(accountId, column) shows an account's bookings.
export function sectionTree(s: StatementSection, order: Order, open?: (accountId: string, column?: number) => void): TreeNode[] {
  const sort = compareNodes(order)
  const out: TreeNode[] = []
  for (const g of s.groups) {
    const rows: TreeNode[] = g.rows.map(r => ({
      key: r.account_id, name: r.name, code: r.code, taxonomy: r.taxonomy, values: r.amounts, children: [],
      open: open ? (column?: number) => open(r.account_id, column) : undefined,
    })).sort(sort)
    if (!g.heading_name) {
      out.push(...rows)
      continue
    }
    const codes = rows.map(r => r.code ?? '').sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
    out.push({ key: `heading:${s.type}:${g.heading_code}`, name: g.heading_name, sortCode: codes[0], taxonomy: g.heading_code, values: g.totals, children: rows })
  }
  return out.sort(sort)
}

type Collapsing = { collapsed: Set<string>; toggle: (key: string) => void }
const CollapseContext = createContext<Collapsing>({ collapsed: new Set(), toggle: () => {} })

// useCollapse is which rows are folded up, with Collapse all and Expand all.
export function useCollapse(nodes: TreeNode[]) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const parents = useMemo(() => {
    const out: string[] = []
    const walk = (ns: TreeNode[]) => ns.forEach(n => {
      if (n.children.length > 0) {
        out.push(n.key)
        walk(n.children)
      }
    })
    walk(nodes)
    return out
  }, [nodes])
  const toggle = useCallback((key: string) => setCollapsed(c => {
    const next = new Set(c)
    if (!next.delete(key)) next.add(key)
    return next
  }), [])
  const all = parents.length > 0 && parents.every(k => collapsed.has(k))
  return {
    context: { collapsed, toggle },
    allCollapsed: all,
    toggleAll: () => setCollapsed(all ? new Set() : new Set(parents)),
    any: parents.length > 0,
  }
}

export function CollapseProvider({ value, children }: { value: Collapsing; children: ReactNode }) {
  return <CollapseContext.Provider value={value}>{children}</CollapseContext.Provider>
}

// ReportTool is a link-like switch in a report's corner.
export function ReportTool({ onClick, pressed, children }: { onClick: () => void; pressed?: boolean; children: ReactNode }) {
  return (
    <button type="button" aria-pressed={pressed} onClick={onClick}
      className="mr-5 inline-flex items-center gap-1.5 text-xs font-semibold text-accent hover:underline">
      {children}
    </button>
  )
}

// CollapseAll folds or unfolds every heading.
export function CollapseAll({ collapse }: { collapse: ReturnType<typeof useCollapse> }) {
  const { t } = useTranslation('journal')
  if (!collapse.any) return null
  return (
    <ReportTool onClick={collapse.toggleAll}>
      <ChevronDown size={13} className={clsx('transition-transform', collapse.allCollapsed && '-rotate-90')} />
      {collapse.allCollapsed ? t('reports.expandAll') : t('reports.collapseAll')}
    </ReportTool>
  )
}

const indent = ['pl-8', 'pl-12', 'pl-16', 'pl-20']

// CategoryRows lists the rows, each opening what makes it up, a heading
// with a button to fold up the rows under it.
export function CategoryRows({ nodes, depth = 0 }: { nodes: TreeNode[]; depth?: number }) {
  const { t } = useTranslation('journal')
  const { collapsed, toggle } = useContext(CollapseContext)
  return (
    <>
      {nodes.map(n => {
        const open = !collapsed.has(n.key)
        return (
          <Fragment key={n.key}>
            <tr className="hover:bg-hover/40">
              <th scope="row" className={clsx(cell, nameCell, indent[Math.min(depth, 3)], 'text-left font-normal')}>
                <span className="flex min-w-0 items-baseline gap-1.5">
                  {n.children.length > 0 && (
                    <button type="button" aria-expanded={open} aria-label={t(open ? 'reports.collapse' : 'reports.expand', { name: n.name })}
                      onClick={() => toggle(n.key)} className="-ml-6 grid h-5 w-5 shrink-0 place-items-center self-center rounded text-ink-4 hover:bg-hover hover:text-ink">
                      <ChevronDown size={13} className={clsx('transition-transform', !open && '-rotate-90')} />
                    </button>
                  )}
                  {n.open
                    ? <button type="button" title={n.name} onClick={() => n.open?.()} className="min-w-0 truncate text-left text-accent hover:underline">{n.name}</button>
                    : <span title={n.name} className="min-w-0 truncate">{n.name}</span>}
                  {n.code && <span className="shrink-0 text-2xs text-ink-4">{n.code}</span>}
                </span>
              </th>
              <Amounts values={n.values} onOpen={n.children.length > 0 || !n.open ? undefined : i => n.open?.(i)} />
            </tr>
            {open && n.children.length > 0 && <CategoryRows nodes={n.children} depth={depth + 1} />}
          </Fragment>
        )
      })}
    </>
  )
}

// sumNodes adds up the top rows per column.
export const sumNodes = (nodes: TreeNode[], width: number) =>
  nodes.reduce((s, n) => s.map((v, i) => v + (n.values[i] ?? 0)), Array<number>(width).fill(0))
