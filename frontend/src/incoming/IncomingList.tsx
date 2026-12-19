import { useEffect, useRef, useState, type DragEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import clsx from 'clsx'
import { Copy, FileUp, Link2, Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { useQueryString } from '../routing/useQueryState'
import { SearchField } from '../pricelist/SearchField'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { useConfirm } from '../components/common/useConfirm'
import { bulkIncoming, createIncoming, listIncoming, uploadIncoming } from './api'
import { IncomingDuplicates } from './IncomingDuplicates'
import { IncomingStateBadge } from './IncomingStateBadge'
import { KINDS, type IncomingDocument, type IncomingFilter, type IncomingKind } from './types'

const FILTERS = ['all', 'draft', 'open', 'overdue', 'paid', 'credit_note', 'general'] as const
type ListFilter = typeof FILTERS[number]
const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label'

function narrow(f: ListFilter): IncomingFilter {
  switch (f) {
    case 'draft': return { status: 'draft' }
    case 'general': case 'credit_note': return { kind: f }
    case 'open': case 'overdue': case 'paid': return { state: f }
    default: return {}
  }
}

// Incoming (/incoming): what the shop received, newest first. Files dropped
// anywhere on the page become drafts of the kind picked next to the
// button, one per file. Documents can be picked to book or delete together.
// canCreate: whether the user may make documents (upload, drop); canNew:
// whether they may also start an empty one and type it (New); without
// them those are left out.
export function IncomingList({ token, onOpen, canCreate = true, canNew = canCreate }: {
  token: string; onOpen: (id: string) => void; canCreate?: boolean; canNew?: boolean
}) {
  const { t } = useTranslation(['incoming', 'common'])
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const navigate = useNavigate()
  const [show, setShow] = useQueryString('show')
  const filter: ListFilter = (FILTERS as readonly string[]).includes(show ?? '') ? show as ListFilter : 'all'
  const [query, setQuery] = useQueryString('q')
  const [input, setInput] = useState(query ?? '')
  const [docs, setDocs] = useState<IncomingDocument[] | null>(null)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [kind, setKind] = useState<IncomingKind>('purchase_invoice')
  const [uploading, setUploading] = useState(0)
  const [uploadErrors, setUploadErrors] = useState<string[]>([])
  const [dragging, setDragging] = useState(false)
  const [notice, setNotice] = useState('')
  const picker = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (input === (query ?? '')) return
    const timeout = setTimeout(() => setQuery(input), 300)
    return () => clearTimeout(timeout)
  }, [input, query, setQuery])

  useEffect(() => {
    let live = true
    listIncoming(token, { ...narrow(filter), q: query ?? undefined })
      .then(list => { if (live) { setDocs(list); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('list.loadFailed')) })
    return () => { live = false }
  }, [token, filter, query, reload, t])

  useEffect(() => { setSelected(new Set()) }, [filter, query])

  async function upload(files: File[]) {
    if (files.length === 0) return
    setUploadErrors([])
    setUploading(files.length)
    const failed: string[] = []
    const stored: string[] = []
    for (const file of files) {
      try {
        const { alreadyStored } = await uploadIncoming(token, kind, file)
        if (alreadyStored) stored.push(t('drop.alreadyStored', { name: file.name }))
      } catch (e) {
        failed.push(t('drop.failed', { name: file.name, error: apiErrorText(e) ?? '' }))
      }
      setUploading(n => n - 1)
    }
    setUploadErrors(failed)
    setNotice(stored.join(' '))
    setReload(n => n + 1)
  }

  async function startEmpty() {
    try {
      const doc = await createIncoming(token, kind, [])
      onOpen(doc.id)
    } catch (e) {
      setError(apiErrorText(e) ?? t('list.loadFailed'))
    }
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    if (!canCreate) return
    void upload(Array.from(e.dataTransfer.files))
  }

  const shown = docs ?? []
  const picked = shown.filter(d => selected.has(d.id))
  const allPicked = shown.length > 0 && picked.length === shown.length
  const toggle = (id: string) => setSelected(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })

  async function bulk(action: 'book' | 'delete') {
    const ids = picked.filter(d => d.status === 'draft').map(d => d.id)
    if (ids.length === 0) return
    if (action === 'delete' && !(await confirm({ title: t('bulk.confirmDelete', { count: ids.length }), confirmLabel: t('bulk.delete'), destructive: true }))) return
    try {
      const out = await bulkIncoming(token, action, ids)
      const ok = out.filter(o => o.ok).length
      setNotice(t('bulk.done', { ok, failed: out.length - ok }))
      setSelected(new Set())
      setReload(n => n + 1)
    } catch (e) {
      setNotice(apiErrorText(e) ?? t('bulk.failed'))
    }
  }

  const filtered = filter !== 'all' || !!query
  const draftsPicked = picked.filter(d => d.status === 'draft').length
  // Booked documents with money still to pay can go into a payment batch;
  // a credit note is money to receive, never paid out.
  const toPay = picked.filter(d => d.status === 'booked' && d.kind !== 'general' && d.kind !== 'credit_note' && (d.settlement?.balance_minor ?? 0) > 0)

  return (
    <div className={clsx('flex flex-col h-full', dragging && 'ring-2 ring-inset ring-accent')}
      onDragOver={e => { if (canCreate && e.dataTransfer.types.includes('Files')) { e.preventDefault(); setDragging(true) } }}
      onDragLeave={e => { if (e.currentTarget === e.target) setDragging(false) }}
      onDrop={onDrop} data-testid="incoming-drop">
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <div role="group" aria-label={t('list.filter.label')} className="flex rounded-lg border border-line bg-raised p-0.5">
          {FILTERS.map(f => (
            <button key={f} type="button" aria-pressed={filter === f} onClick={() => setShow(f === 'all' ? null : f)}
              className={clsx('px-2.5 py-1 text-xs rounded-md', filter === f ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:text-ink')}>
              {t(`list.filter.${f}`)}
            </button>
          ))}
        </div>
        <div className="flex-1 min-w-48 max-w-sm">
          <SearchField label={t('list.search')} value={input} onChange={setInput} />
        </div>
        {docs && <span className="text-xs text-ink-4">{t('list.count', { count: docs.length })}</span>}
        {error && <span role="alert" className="text-xs text-danger">{error}</span>}
        {canCreate && (
          <div className="ml-auto flex items-center gap-2">
            <label className="flex items-center gap-1.5 text-xs text-ink-3">
              {t('drop.as')}
              <select value={kind} onChange={e => setKind(e.target.value as IncomingKind)}
                className="rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink">
                {KINDS.map(k => <option key={k} value={k}>{t(`kind.${k}`)}</option>)}
              </select>
            </label>
            <input ref={picker} type="file" multiple hidden accept="application/pdf,image/png,image/jpeg,.xml,application/xml,text/xml"
              data-testid="incoming-file-input" onChange={e => { void upload(Array.from(e.target.files ?? [])); e.target.value = '' }} />
            <button type="button" onClick={() => picker.current?.click()}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover">
              <FileUp size={13} /> {t('drop.pick')}
            </button>
            {canNew && (
              <button type="button" onClick={() => { void startEmpty() }}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">
                <Plus size={13} /> {t('list.new')}
              </button>
            )}
          </div>
        )}
      </div>
      {(uploading > 0 || uploadErrors.length > 0 || notice) && (
        <div className="px-5 py-2 border-b border-line text-xs space-y-0.5" aria-live="polite">
          {uploading > 0 && <p className="text-ink-3">{t('drop.uploading', { count: uploading })}</p>}
          {uploadErrors.map(m => <p key={m} role="alert" className="text-danger">{m}</p>)}
          {notice && <p className="text-ink-3">{notice}</p>}
        </div>
      )}
      <IncomingDuplicates token={token} reload={reload} onMerged={() => setReload(n => n + 1)} onNotDuplicate={() => setReload(n => n + 1)} />
      {picked.length > 0 && (
        <div className="flex items-center gap-2 px-5 py-2 border-b border-line bg-accent/5 text-xs" role="toolbar" aria-label={t('bulk.selected', { count: picked.length })}>
          <span className="font-medium text-ink">{t('bulk.selected', { count: picked.length })}</span>
          <button type="button" disabled={draftsPicked === 0} onClick={() => { void bulk('book') }}
            className="px-2.5 py-1 rounded-md border border-line bg-raised text-ink-2 hover:bg-hover disabled:opacity-50">{t('bulk.book')}</button>
          <button type="button" disabled={draftsPicked === 0} onClick={() => { void bulk('delete') }}
            className="px-2.5 py-1 rounded-md border border-line bg-raised text-danger hover:bg-hover disabled:opacity-50">{t('bulk.delete')}</button>
          <button type="button" disabled={toPay.length === 0} onClick={() => navigate(`/bank/payments?pay=${toPay.map(d => encodeURIComponent(d.id)).join(',')}`)}
            className="px-2.5 py-1 rounded-md border border-line bg-raised text-ink-2 hover:bg-hover disabled:opacity-50">{t('bulk.pay', { count: toPay.length })}</button>
          <button type="button" onClick={() => setSelected(new Set())} className="ml-auto text-ink-3 hover:text-ink">{t('bulk.clear')}</button>
        </div>
      )}
      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className="w-8 pl-4 pr-1 py-2.5">
                <input type="checkbox" aria-label={t('bulk.selectAll')} checked={allPicked} disabled={shown.length === 0}
                  ref={el => { if (el) el.indeterminate = picked.length > 0 && !allPicked }}
                  onChange={() => setSelected(allPicked ? new Set() : new Set(shown.map(d => d.id)))} />
              </th>
              <th className={`${TH} text-left`}>{t('list.col.document')}</th>
              <th className={`${TH} text-left`}>{t('list.col.supplier')}</th>
              <th className={`${TH} text-left hidden sm:table-cell`}>{t('list.col.date')}</th>
              <th className={`${TH} text-left hidden sm:table-cell`}>{t('list.col.due')}</th>
              <th className={`${TH} text-right`}>{t('list.col.amount')}</th>
              <th className={`${TH} text-left`}>{t('list.col.state')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {docs === null && !error && (
              <tr><td colSpan={7} className="px-4 py-6 text-center text-ink-4">{t('common:status.loading')}</td></tr>
            )}
            {docs?.length === 0 && (
              <tr><td colSpan={7} className="px-4 py-10 text-center text-ink-4">{filtered ? t('list.emptyFiltered') : t('list.empty')}</td></tr>
            )}
            {docs?.map(d => {
              const name = d.reference || d.attachments[0]?.file_name || t('list.untitled')
              return (
                <tr key={d.id} onClick={() => onOpen(d.id)} className={clsx('cursor-pointer hover:bg-hover/60', selected.has(d.id) && 'bg-accent/5')}>
                  <td className="pl-4 pr-1 py-2" onClick={e => e.stopPropagation()}>
                    <input type="checkbox" checked={selected.has(d.id)} onChange={() => toggle(d.id)} aria-label={t('bulk.select', { name })} />
                  </td>
                  <td className="px-3 py-2">
                    <span className="mr-1.5 px-1 py-0.5 rounded bg-sunken border border-line text-2xs font-semibold text-ink-3">{t(`kindShort.${d.kind}`)}</span>
                    <button type="button" onClick={e => { e.stopPropagation(); onOpen(d.id) }}
                      className={clsx('hover:underline text-left', d.reference ? 'font-mono text-ink' : 'text-ink-3')}>{name}</button>
                    {d.possible_duplicate && (
                      <span title={t('list.duplicate')} aria-label={t('list.duplicate')} data-testid="incoming-duplicate"
                        className="ml-1.5 inline-flex items-center text-warning"><Copy size={11} aria-hidden /></span>
                    )}
                    {d.purchase_order_id && (
                      <span title={t('list.fromOrder')} aria-label={t('list.fromOrder')} className="ml-1.5 inline-flex items-center text-ink-4"><Link2 size={11} aria-hidden /></span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-ink-2"><EntityHoverCard type="supplier" id={d.supplier_id}>{d.supplier_name || '—'}</EntityHoverCard></td>
                  <td className="px-3 py-2 text-ink-3 hidden sm:table-cell">{d.document_date ? formatDate(d.document_date) : '—'}</td>
                  <td className={clsx('px-3 py-2 hidden sm:table-cell', d.settlement.state === 'overdue' ? 'text-danger' : 'text-ink-3')}>{d.due_date ? formatDate(d.due_date) : '—'}</td>
                  <td className="px-3 py-2 text-right tabular-nums font-medium text-ink">{d.kind === 'general' ? '—' : <Money minor={d.totals.gross_minor} currency={d.currency} />}</td>
                  <td className="px-3 py-2 whitespace-nowrap"><IncomingStateBadge doc={d} /></td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}
