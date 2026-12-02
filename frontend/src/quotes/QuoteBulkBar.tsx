import { useState } from 'react'
import { BadgeCheck, Download, Mail, MailCheck, Trash2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { downloadBlob } from '../newsletter/download'
import { BulkSummaryDialog, bulkReason, type BulkSkipped } from '../documents/BulkSummaryDialog'
import { bulkQuotePdfs, bulkQuotes } from './quotesApi'
import type { QuoteBulkAction, SavedQuoteSummary } from './types'

const BTN = 'flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'

interface Summary {
  action: QuoteBulkAction | 'pdf'
  done: number
  skipped: BulkSkipped[]
}

// The bar over the quote list while quotes are selected (onDone: an
// action ran and its summary is up; onClear: the selection is over): send
// them by email or mark them sent (drafts are made final first), make
// drafts final, download their PDFs, or delete the drafts among them.
// Each quote is handled on its own; the ones that could not be are listed
// afterwards.
export function QuoteBulkBar({ token, selected, label, onDone, onClear, onOpen }: {
  token: string
  selected: SavedQuoteSummary[]
  // How a quote is named in the summary.
  label: (q: SavedQuoteSummary) => string
  onDone: () => void
  onClear: () => void
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('quotes')
  const { confirm, confirmDialog } = useConfirm()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [summary, setSummary] = useState<Summary | null>(null)

  const count = selected.length
  const drafts = selected.filter(q => q.number === null).length
  const nameOf = (id: string) => {
    const q = selected.find(x => x.id === id)
    return q ? label(q) : id
  }

  async function run(action: QuoteBulkAction, finaliseDrafts = false) {
    setBusy(true)
    setError('')
    try {
      const outcomes = await bulkQuotes(token, action, { ids: selected.map(q => q.id), finalise_drafts: finaliseDrafts })
      setSummary({
        action,
        done: outcomes.filter(o => o.ok).length,
        skipped: outcomes.filter(o => !o.ok).map(o => ({ id: o.id, label: nameOf(o.id), reason: bulkReason(o.error_code) })),
      })
      onDone()
    } catch (e) {
      setError(apiErrorText(e) ?? t('bulk.failed'))
    } finally {
      setBusy(false)
    }
  }

  const draftsNote = drafts > 0 ? t('bulk.draftsFinalised', { count: drafts }) : undefined

  async function send() {
    const ok = await confirm({ title: t('bulk.sendTitle', { count }), message: [t('bulk.sendMessage'), draftsNote].filter(Boolean).join(' '),
      confirmLabel: t('bulk.sendConfirm', { count }) })
    if (ok) await run('send', true)
  }

  async function markSent() {
    const ok = await confirm({ title: t('bulk.markSentTitle', { count }), message: draftsNote, confirmLabel: t('bulk.markSent') })
    if (ok) await run('mark-sent', true)
  }

  async function finalise() {
    const ok = await confirm({ title: t('bulk.finaliseTitle', { count: drafts }), message: t('bulk.finaliseMessage'), confirmLabel: t('bulk.finalise') })
    if (ok) await run('finalise')
  }

  async function remove() {
    const ok = await confirm({ title: t('bulk.deleteTitle', { count: drafts }), message: t('bulk.deleteMessage'), confirmLabel: t('bulk.deleteDrafts'), destructive: true })
    if (ok) await run('delete')
  }

  async function download() {
    setBusy(true)
    setError('')
    try {
      const { zip, name, leftOut } = await bulkQuotePdfs(token, selected.map(q => q.id))
      downloadBlob(zip, name)
      if (leftOut.length > 0) {
        onDone()
        setSummary({ action: 'pdf', done: count - leftOut.length, skipped: leftOut.map(id => ({ id, label: nameOf(id), reason: t('bulk.notPrinted') })) })
      }
    } catch (e) {
      setError(apiErrorText(e) ?? t('bulk.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div role="region" aria-label={t('bulk.label')} className="flex flex-wrap items-center gap-1 px-5 py-2 border-b border-line bg-accent/5 shrink-0">
      {confirmDialog}
      <span className="text-xs font-semibold text-ink mr-2" aria-live="polite">{t('bulk.selected', { count })}</span>
      <button type="button" className={BTN} disabled={busy} onClick={send}><Mail size={13} aria-hidden /> {t('bulk.send')}</button>
      <button type="button" className={BTN} disabled={busy} onClick={markSent}><MailCheck size={13} aria-hidden /> {t('bulk.markSent')}</button>
      <button type="button" className={BTN} disabled={busy || drafts === 0} onClick={finalise}><BadgeCheck size={13} aria-hidden /> {t('bulk.finalise')}</button>
      <button type="button" className={BTN} disabled={busy} onClick={download}><Download size={13} aria-hidden /> {t('bulk.download')}</button>
      <button type="button" className={BTN} disabled={busy || drafts === 0} onClick={remove}><Trash2 size={13} aria-hidden /> {t('bulk.deleteDrafts')}</button>
      <button type="button" className={`${BTN} ml-auto`} onClick={onClear}><X size={13} aria-hidden /> {t('bulk.clear')}</button>
      {error && <p role="alert" className="w-full text-xs text-danger">{error}</p>}
      {summary && (
        <BulkSummaryDialog title={t(`bulk.done.${summary.action}`, { count: summary.done })} skippedTitle={t('bulk.skipped', { count: summary.skipped.length })}
          skipped={summary.skipped} onClose={() => { setSummary(null); onClear() }} onOpen={id => { setSummary(null); onClear(); onOpen(id) }} />
      )}
    </div>
  )
}
