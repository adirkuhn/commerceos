import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { BellRing, MailCheck, Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { useQueryString } from '../routing/useQueryState'
import { SearchField } from '../pricelist/SearchField'
import Pagination from '../components/common/Pagination'
import { INVOICE_PAGE_SIZE, listInvoicePage } from './api'
import { StatusBadge } from './StatusBadge'
import type { Invoice, InvoiceListFilter } from './types'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { InvoiceBulkBar } from './InvoiceBulkBar'
import { InvoiceDuplicates } from './InvoiceDuplicates'

const FILTERS = ['all', 'draft', 'open', 'overdue', 'paid', 'external'] as const
// Filters reached by a link only (the Today page's "Needs attention"),
// shown as a chip instead of a button.
const LINKED = ['rule_payment_failed'] as const
type ListFilter = typeof FILTERS[number] | typeof LINKED[number]
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// Sales invoices (/invoices): drafts, then newest invoice date first, a
// page at a time, filtered (?show=) to drafts or to issued invoices by how
// far they are paid, and searched by number, customer or reference (?q=).
// The invoices shown can be selected to act on together (send, download,
// record paid, delete drafts).
// onNew / onRecordExternal / onInvoicePastOrders: left out when the user
// may not make invoices that way, and so is the button.
export function InvoiceList({ token, onOpen, onNew, onRecordExternal, onInvoicePastOrders }: {
  token: string
  onOpen: (id: string) => void
  onNew?: () => void
  onRecordExternal?: () => void
  onInvoicePastOrders?: () => void
}) {
  const { t } = useTranslation(['invoices', 'common'])
  const { formatDate } = useDateFormat()
  const [show, setShow] = useQueryString('show')
  const filter: ListFilter = ([...FILTERS, ...LINKED] as readonly string[]).includes(show ?? '') ? show as ListFilter : 'all'
  const [query, setQuery] = useQueryString('q')
  const [input, setInput] = useState(query ?? '')
  const [invoices, setInvoices] = useState<Invoice[] | null>(null)
  const [total, setTotal] = useState(0)
  // The page belongs to one filter and search: another starts at page 1.
  const listKey = `${filter}|${query ?? ''}`
  const [paging, setPaging] = useState({ key: listKey, page: 1 })
  const page = paging.key === listKey ? paging.page : 1
  const setPage = (p: number) => setPaging({ key: listKey, page: p })
  const [error, setError] = useState('')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [reload, setReload] = useState(0)
  // The bar stays while its summary is open, even once nothing shown is
  // selected any more (deleted drafts leave the list).
  const [holding, setHolding] = useState(false)

  useEffect(() => {
    if (input === (query ?? '')) return
    const timeout = setTimeout(() => setQuery(input), 300)
    return () => clearTimeout(timeout)
  }, [input, query, setQuery])

  useEffect(() => {
    let live = true
    const narrow: InvoiceListFilter = filter === 'all' ? { status: undefined } : filter === 'draft' ? { status: 'draft' } : filter === 'external' ? { external: 'true' }
      : filter === 'rule_payment_failed' ? { rule_payment_failed: 'true' } : { state: filter }
    listInvoicePage(token, { ...narrow, q: query ?? undefined }, page)
      .then(res => { if (live) { setInvoices(res.data); setTotal(res.meta.total); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('list.loadFailed')) })
    return () => { live = false }
  }, [token, filter, query, page, t, reload])

  // A new filter, search or page starts a new selection.
  useEffect(() => { setSelected(new Set()) }, [filter, query, page])

  const shown = invoices ?? []
  const picked = shown.filter(i => selected.has(i.id))
  const allPicked = shown.length > 0 && picked.length === shown.length
  const toggle = (id: string) => setSelected(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })
  const toggleAll = () => setSelected(allPicked ? new Set() : new Set(shown.map(i => i.id)))

  const filtered = filter !== 'all' || !!query

  return (
    <>
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <div role="group" aria-label={t('list.filter.label')} className="flex rounded-lg border border-line bg-raised p-0.5">
          {FILTERS.map(f => (
            <button key={f} type="button" aria-pressed={filter === f} onClick={() => setShow(f === 'all' ? null : f)}
              className={clsx('px-2.5 py-1 text-xs rounded-md', filter === f ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:text-ink')}>
              {t(`list.filter.${f}`)}
            </button>
          ))}
        </div>
        {filter === 'rule_payment_failed' && (
          <span className="flex items-center gap-1 pl-2.5 pr-1 py-0.5 rounded-md bg-accent/10 text-xs font-medium text-accent">
            {t('list.filter.rulePaymentFailed')}
            <button type="button" aria-label={t('list.filter.clearRulePaymentFailed')} onClick={() => setShow(null)}
              className="p-0.5 rounded hover:bg-accent/15"><X size={12} aria-hidden /></button>
          </span>
        )}
        <div className="flex-1 min-w-48 max-w-sm">
          <SearchField label={t('list.search')} value={input} onChange={setInput} />
        </div>
        {invoices && <span className="text-xs text-ink-4">{t('list.count', { count: total })}</span>}
        {error && <span role="alert" className="text-xs text-danger">{error}</span>}
        <div className="ml-auto flex items-center gap-2">
          {onInvoicePastOrders && (
            <button onClick={onInvoicePastOrders}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover">
              {t('pastOrders.open')}
            </button>
          )}
          {onRecordExternal && (
            <button onClick={onRecordExternal}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover">
              {t('external.record')}
            </button>
          )}
          {onNew && (
            <button onClick={onNew}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">
              <Plus size={13} /> {t('list.new')}
            </button>
          )}
        </div>
      </div>
      <InvoiceDuplicates token={token} reload={reload} onMerged={() => setReload(n => n + 1)} />
      {(picked.length > 0 || holding) && (
        <InvoiceBulkBar token={token} selected={picked} onOpen={onOpen}
          onClear={() => { setSelected(new Set()); setHolding(false) }}
          onDone={() => { setHolding(true); setReload(n => n + 1) }} />
      )}
      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className="w-8 pl-4 pr-1 py-2.5">
                <input type="checkbox" aria-label={t('bulk.selectAll')} checked={allPicked} disabled={shown.length === 0}
                  ref={el => { if (el) el.indeterminate = picked.length > 0 && !allPicked }} onChange={toggleAll} />
              </th>
              <th className={`${TH} text-left`}>{t('list.col.number')}</th>
              <th className={`${TH} text-left`}>{t('list.col.customer')}</th>
              <th className={`${TH} text-left hidden sm:table-cell`}>{t('list.col.issued')}</th>
              <th className={`${TH} text-left hidden sm:table-cell`}>{t('list.col.due')}</th>
              <th className={`${TH} text-right`}>{t('list.col.amount')}</th>
              <th className={`${TH} text-right hidden sm:table-cell`}>{t('list.col.balance')}</th>
              <th className={`${TH} text-left`}>{t('list.col.status')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {invoices === null && !error && (
              <tr><td colSpan={8} className="px-4 py-6 text-center text-ink-4">{t('common:status.loading')}</td></tr>
            )}
            {invoices?.length === 0 && (
              <tr><td colSpan={8} className="px-4 py-6 text-center text-ink-4">{filtered ? t('list.emptyFiltered') : t('list.empty')}</td></tr>
            )}
            {invoices?.map(inv => (
              <tr key={inv.id} onClick={() => onOpen(inv.id)} className={clsx('cursor-pointer hover:bg-hover/60', selected.has(inv.id) && 'bg-accent/5')}>
                <td className="pl-4 pr-1 py-2" onClick={e => e.stopPropagation()}>
                  <input type="checkbox" checked={selected.has(inv.id)} onChange={() => toggle(inv.id)}
                    aria-label={t('bulk.select', { name: inv.number || t('list.draftNumber') })} />
                </td>
                <td className="px-3 py-2">
                  <button type="button" onClick={e => { e.stopPropagation(); onOpen(inv.id) }}
                    className={clsx('hover:underline text-left', inv.number ? 'font-mono text-ink' : 'italic text-ink-4')}>
                    {inv.number || t('list.draftNumber')}
                  </button>
                  {inv.external && <span className="ml-1.5 px-1 py-0.5 rounded bg-sunken border border-line text-2xs font-semibold text-ink-3">{t('external.badge')}</span>}
                  {inv.recurring_invoice_id && <span className="ml-1.5 px-1 py-0.5 rounded bg-accent/10 text-2xs font-semibold text-accent">{t('recurring.badge')}</span>}
                </td>
                <td className="px-3 py-2 text-ink-2"><EntityHoverCard type="customer" id={inv.customer_id}>{inv.bill_to.name || '—'}</EntityHoverCard></td>
                <td className="px-3 py-2 text-ink-3 hidden sm:table-cell">{inv.issue_date ? formatDate(inv.issue_date) : '—'}</td>
                <td className={clsx('px-3 py-2 hidden sm:table-cell', inv.overdue ? 'text-danger' : 'text-ink-3')}>{inv.due_date ? formatDate(inv.due_date) : '—'}</td>
                <td className="px-3 py-2 text-right tabular-nums font-medium text-ink"><Money minor={inv.totals.gross_minor} currency={inv.currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums text-ink-2 hidden sm:table-cell">
                  {inv.settlement && inv.settlement.balance_minor !== 0 ? <Money minor={inv.settlement.balance_minor} currency={inv.currency} /> : '—'}
                </td>
                <td className="px-3 py-2 whitespace-nowrap">
                  <StatusBadge invoice={inv} />
                  {inv.sent_at && inv.status === 'issued' && !inv.external && (
                    <span title={t('list.sent')} aria-label={t('list.sent')} data-testid="invoice-sent"
                      className="ml-1.5 inline-flex items-center gap-0.5 text-2xs font-medium text-ink-3">
                      <MailCheck size={11} aria-hidden />
                    </span>
                  )}
                  {(inv.reminders_sent ?? 0) > 0 && (
                    <span title={t('list.remindersSent', { count: inv.reminders_sent })} aria-label={t('list.remindersSent', { count: inv.reminders_sent })}
                      className="ml-1.5 inline-flex items-center gap-0.5 text-2xs font-medium text-ink-3">
                      <BellRing size={11} aria-hidden /> {inv.reminders_sent}
                    </span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={INVOICE_PAGE_SIZE} totalItems={total} onPageChange={setPage} />
    </>
  )
}
