import { useEffect, useState } from 'react'
import { FolderOpen, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import Pagination from '../components/common/Pagination'
import { useConfirm } from '../components/common/useConfirm'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { useQueryPage, useQueryString } from '../routing/useQueryState'
import { useSavedQuotes } from './hooks/useSavedQuotes'
import { deleteQuote, getQuote } from './quotesApi'
import { savedQuotePath } from './savedQuote'
import { SearchField } from '../pricelist/SearchField'
import { QUOTE_STATUSES, type QuoteStatus, type SavedQuoteSummary } from './types'
import { QuoteStatusBadge } from './QuoteStatusBadge'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { QuoteBulkBar } from './QuoteBulkBar'

const PAGE_SIZE = 50
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

// Saved quotes (/quotes): open one in the editor, start a new one, or
// delete one. ?q= search, ?page= page.
export function SavedQuotesList({ token, onOpen, onNew }: { token: string; onOpen: (path: string) => void; onNew: () => void }) {
  const { t } = useTranslation(['quotes', 'common', 'documents'])
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [urlSearch, setUrlSearch] = useQueryString('q', { resets: ['page'] })
  const search = urlSearch ?? ''
  const [page, setPage] = useQueryPage()
  const [urlStatus, setUrlStatus] = useQueryString('status', { resets: ['page'] })
  const status = QUOTE_STATUSES.includes(urlStatus as QuoteStatus) ? urlStatus as QuoteStatus : undefined
  const [searchInput, setSearchInput] = useState(search)
  useEffect(() => {
    if (searchInput === search) return
    const timeout = setTimeout(() => setUrlSearch(searchInput), 300)
    return () => clearTimeout(timeout)
  }, [searchInput, search, setUrlSearch])
  useEffect(() => { setSearchInput(search) }, [search])

  const { data, loading, error, refresh } = useSavedQuotes(token, { page, perPage: PAGE_SIZE, search, status })
  const [busyId, setBusyId] = useState<string | null>(null)
  const [actionError, setActionError] = useState('')
  const quotes = data?.quotes ?? []
  const [selected, setSelected] = useState<Set<string>>(new Set())
  // The bar stays while its summary is open, even once nothing shown is
  // selected any more (deleted drafts leave the list).
  const [holding, setHolding] = useState(false)
  // A new search or page starts a new selection.
  useEffect(() => { setSelected(new Set()) }, [search, page, status])
  const picked = quotes.filter(q => selected.has(q.id))
  const allPicked = quotes.length > 0 && picked.length === quotes.length
  const toggle = (id: string) => setSelected(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })
  const toggleAll = () => setSelected(allPicked ? new Set() : new Set(quotes.map(q => q.id)))

  // A draft has no number yet: it goes by what it is about.
  const label = (q: SavedQuoteSummary) => q.reference ?? `${t('documents:draft')} ${q.reference_text || q.customer?.name || ''}`.trim()

  async function open(id: string) {
    setBusyId(id)
    setActionError('')
    try {
      const q = await getQuote(token, id)
      onOpen(savedQuotePath(q))
    } catch (e) {
      setActionError(apiErrorText(e) ?? t('list.openFailed'))
    } finally {
      setBusyId(null)
    }
  }

  async function remove(q: SavedQuoteSummary) {
    const ok = await confirm({
      title: t('list.deleteTitle', { reference: label(q), name: q.reference_text || q.customer?.name || '' }),
      message: t('list.deleteMessage'), confirmLabel: t('list.deleteConfirm'), destructive: true,
    })
    if (!ok) return
    setBusyId(q.id)
    setActionError('')
    try {
      await deleteQuote(token, q.id)
      refresh()
    } catch (e) {
      setActionError(apiErrorText(e) ?? t('list.deleteFailed'))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <>
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <div className="flex-1 max-w-sm">
          <SearchField label={t('list.search')} value={searchInput} onChange={setSearchInput} />
        </div>
        <select value={status ?? ''} onChange={e => setUrlStatus(e.target.value || null)} aria-label={t('status.filter')}
          className="px-2 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink">
          <option value="">{t('status.all')}</option>
          {QUOTE_STATUSES.map(s => <option key={s} value={s}>{t(`status.${s}`)}</option>)}
        </select>
        <span className="text-xs text-ink-4">{t('list.count', { count: data?.total ?? 0 })}</span>
        {(error || actionError) && <span role="alert" className="text-xs text-danger">{actionError || error}</span>}
        <button onClick={onNew}
          className="ml-auto flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">
          <Plus size={13} /> {t('list.new')}
        </button>
      </div>
      {(picked.length > 0 || holding) && (
        <QuoteBulkBar token={token} selected={picked} label={label} onOpen={id => { open(id) }}
          onClear={() => { setSelected(new Set()); setHolding(false) }}
          onDone={() => { setHolding(true); refresh() }} />
      )}
      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className="w-8 pl-4 pr-1 py-2.5">
                <input type="checkbox" aria-label={t('bulk.selectAll')} checked={allPicked} disabled={quotes.length === 0}
                  ref={el => { if (el) el.indeterminate = picked.length > 0 && !allPicked }} onChange={toggleAll} />
              </th>
              <th className={`${TH} text-left`}>{t('list.colReference')}</th>
              <th className={`${TH} text-left`}>{t('list.colName')}</th>
              <th className={`${TH} text-left`}>{t('list.colCustomer')}</th>
              <th className={`${TH} text-right`}>{t('list.colLines')}</th>
              <th className={`${TH} text-right`}>{t('list.colDiscount')}</th>
              <th className={`${TH} text-right`}>{t('list.colTotal')}</th>
              <th className={`${TH} text-left`}>{t('list.colUpdated')}</th>
              <th className="w-20" />
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {loading && quotes.length === 0 && (
              <tr><td colSpan={9} className="px-4 py-6 text-center text-ink-4">{t('common:status.loading')}</td></tr>
            )}
            {!loading && quotes.length === 0 && (
              <tr><td colSpan={9} className="px-4 py-6 text-center text-ink-4">{t('list.empty')}</td></tr>
            )}
            {quotes.map(q => (
              <tr key={q.id} data-testid={`saved-quote-${q.reference ?? q.id}`} className={selected.has(q.id) ? 'bg-accent/5' : 'hover:bg-hover/60'}>
                <td className="pl-4 pr-1 py-2">
                  <input type="checkbox" checked={selected.has(q.id)} onChange={() => toggle(q.id)} aria-label={t('bulk.select', { name: label(q) })} />
                </td>
                <td className="px-3 py-2 font-mono text-ink-2">
                  <EntityHoverCard type="quote" id={q.id}>
                    {q.reference ?? <span className="inline-block px-1.5 py-0.5 rounded bg-fill font-sans text-2xs font-semibold text-ink-3">{t('documents:draft')}</span>}
                  </EntityHoverCard>
                  {q.status !== 'draft' && q.status !== 'final' && (
                    <QuoteStatusBadge status={q.status} title={q.status === 'sent' && q.sent_at ? formatDateTime(q.sent_at) : undefined} className="ml-1.5" />
                  )}
                </td>
                <td className="px-3 py-2">
                  <button onClick={() => open(q.id)} disabled={busyId !== null} className="font-medium text-ink hover:underline text-left">
                    {q.reference_text || '—'}
                  </button>
                </td>
                <td className="px-3 py-2 text-ink-2"><EntityHoverCard type="customer" id={q.customer?.id}>{q.customer?.name ?? '—'}</EntityHoverCard></td>
                <td className="px-3 py-2 text-right tabular-nums text-ink-2">{q.line_count}</td>
                <td className="px-3 py-2 text-right tabular-nums text-ink-3">{q.discount_basis_points ? `${q.discount_basis_points / 100}%` : '—'}</td>
                <td className="px-3 py-2 text-right tabular-nums font-medium text-ink">
                  {q.currency_code ? <Money minor={q.total_minor_units} currency={q.currency_code} /> : '—'}
                </td>
                <td className="px-3 py-2 text-ink-3 whitespace-nowrap">{formatDateTime(q.updated_at)}</td>
                <td className="px-2 py-2">
                  <div className="flex items-center justify-end gap-1">
                    <button onClick={() => open(q.id)} disabled={busyId !== null} aria-label={t('list.open', { reference: label(q) })}
                      title={t('list.open', { reference: label(q) })}
                      className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover text-ink-3 disabled:opacity-40">
                      <FolderOpen size={12} />
                    </button>
                    <button onClick={() => remove(q)} disabled={busyId !== null} aria-label={t('list.delete', { reference: label(q) })}
                      title={t('list.delete', { reference: label(q) })}
                      className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover text-ink-3 hover:text-danger disabled:opacity-40">
                      <Trash2 size={12} />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Pagination page={page} pageSize={PAGE_SIZE} totalItems={data?.total ?? 0} onPageChange={setPage} />
    </>
  )
}
