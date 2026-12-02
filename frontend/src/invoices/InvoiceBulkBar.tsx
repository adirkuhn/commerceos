import { useState } from 'react'
import { CircleCheck, Download, Mail, MailCheck, Trash2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { useConfirm } from '../components/common/useConfirm'
import { downloadBlob } from '../newsletter/download'
import { bulkInvoicePdfs, bulkInvoices } from './api'
import type { BulkAction, BulkOutcome, Invoice } from './types'

const BTN = 'flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'

// What a bulk action did, shown once it is done: how many were handled and
// which were not, with why.
interface Summary {
  action: BulkAction | 'pdf'
  done: number
  skipped: { id: string; label: string; reason: string }[]
}

function reason(code: string | undefined): string {
  return code && i18next.exists(`errors:${code}`) ? i18next.t(`errors:${code}` as 'errors:INTERNAL') : i18next.t('errors:INTERNAL')
}

// The bar over the invoice list while invoices are selected (onDone: an
// action ran and its summary is up; onClear: the selection is over): send them by
// email or mark them sent, download their PDFs, record them as paid, or
// delete the drafts among them. Each invoice is handled on its own; the
// ones that could not be are listed afterwards.
export function InvoiceBulkBar({ token, selected, onDone, onClear, onOpen }: {
  token: string
  selected: Invoice[]
  onDone: () => void
  onClear: () => void
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('invoices')
  const { confirm, confirmDialog } = useConfirm()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [sending, setSending] = useState(false)
  const [summary, setSummary] = useState<Summary | null>(null)

  const count = selected.length
  const drafts = selected.filter(i => i.status === 'draft').length
  const external = selected.filter(i => i.external).length
  const label = (id: string) => {
    const inv = selected.find(i => i.id === id)
    return inv ? `${inv.number || t('list.draftNumber')} · ${inv.bill_to.name || '—'}` : id
  }

  async function run(action: BulkAction, extra: { attach_ubl?: boolean; issue_drafts?: boolean } = {}) {
    setBusy(true)
    setError('')
    try {
      const outcomes: BulkOutcome[] = await bulkInvoices(token, action, { ids: selected.map(i => i.id), ...extra })
      setSummary({
        action,
        done: outcomes.filter(o => o.ok).length,
        skipped: outcomes.filter(o => !o.ok).map(o => ({ id: o.id, label: label(o.id), reason: reason(o.error_code) })),
      })
      onDone()
    } catch (e) {
      setError(apiErrorText(e) ?? t('bulk.failed'))
    } finally {
      setBusy(false)
    }
  }

  async function markSent() {
    const ok = await confirm({
      title: t('bulk.markSentTitle', { count }),
      message: drafts > 0 ? t('bulk.draftsIssued', { count: drafts }) : undefined,
      confirmLabel: t('bulk.markSent'),
    })
    if (ok) await run('mark-sent', { issue_drafts: true })
  }

  async function pay() {
    const ok = await confirm({ title: t('bulk.payTitle', { count }), message: t('bulk.payMessage'), confirmLabel: t('bulk.pay') })
    if (ok) await run('pay')
  }

  async function remove() {
    const ok = await confirm({ title: t('bulk.deleteTitle', { count: drafts }), message: t('bulk.deleteMessage'), confirmLabel: t('bulk.delete'), destructive: true })
    if (ok) await run('delete')
  }

  async function download() {
    setBusy(true)
    setError('')
    try {
      const { zip, name, leftOut } = await bulkInvoicePdfs(token, selected.map(i => i.id))
      downloadBlob(zip, name)
      if (leftOut.length > 0) {
        onDone()
        setSummary({ action: 'pdf', done: count - leftOut.length, skipped: leftOut.map(id => ({ id, label: label(id), reason: t('bulk.notPrinted') })) })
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
      <button type="button" className={BTN} disabled={busy} onClick={() => setSending(true)}><Mail size={13} aria-hidden /> {t('bulk.send')}</button>
      <button type="button" className={BTN} disabled={busy} onClick={markSent}><MailCheck size={13} aria-hidden /> {t('bulk.markSent')}</button>
      <button type="button" className={BTN} disabled={busy} onClick={download}><Download size={13} aria-hidden /> {t('bulk.download')}</button>
      <button type="button" className={BTN} disabled={busy} onClick={pay}><CircleCheck size={13} aria-hidden /> {t('bulk.pay')}</button>
      <button type="button" className={BTN} disabled={busy || drafts === 0} onClick={remove}><Trash2 size={13} aria-hidden /> {t('bulk.deleteDrafts')}</button>
      <button type="button" className={`${BTN} ml-auto`} onClick={onClear}><X size={13} aria-hidden /> {t('bulk.clear')}</button>
      {error && <p role="alert" className="w-full text-xs text-danger">{error}</p>}

      {sending && (
        <SendDialog count={count} drafts={drafts} external={external} onCancel={() => setSending(false)}
          onSend={attachUbl => { setSending(false); void run('send', { attach_ubl: attachUbl, issue_drafts: true }) }} />
      )}
      {summary && <SummaryDialog summary={summary} onClose={() => { setSummary(null); onClear() }} onOpen={id => { setSummary(null); onClear(); onOpen(id) }} />}
    </div>
  )
}

function SendDialog({ count, drafts, external, onCancel, onSend }: {
  count: number; drafts: number; external: number; onCancel: () => void; onSend: (attachUbl: boolean) => void
}) {
  const { t } = useTranslation(['invoices', 'common'])
  const [ubl, setUbl] = useState(false)
  return (
    <Dialog onClose={onCancel}>
      <div className="w-full max-w-sm rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-ink">{t('bulk.sendTitle', { count })}</h3>
        <p className="text-xs text-ink-3">{t('bulk.sendMessage')}</p>
        {drafts > 0 && <p className="text-xs text-ink-2">{t('bulk.draftsIssued', { count: drafts })}</p>}
        {external > 0 && <p className="text-xs text-ink-2">{t('bulk.externalSkipped', { count: external })}</p>}
        <label className="flex items-center gap-2 text-xs text-ink-2">
          <input type="checkbox" checked={ubl} onChange={e => setUbl(e.target.checked)} />
          {t('bulk.attachUbl')}
        </label>
        <div className="flex justify-end gap-2 pt-2">
          <button type="button" onClick={onCancel} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover">{t('common:actions.cancel')}</button>
          <button type="button" onClick={() => onSend(ubl)} className="px-3 py-1.5 rounded-lg text-xs font-medium text-white bg-accent-solid hover:bg-accent-solid-hover">
            {t('bulk.sendConfirm', { count })}
          </button>
        </div>
      </div>
    </Dialog>
  )
}

function SummaryDialog({ summary, onClose, onOpen }: { summary: Summary; onClose: () => void; onOpen: (id: string) => void }) {
  const { t } = useTranslation(['invoices', 'common'])
  return (
    <Dialog onClose={onClose}>
      <div className="w-full max-w-md rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-ink">{t(`bulk.done.${summary.action}`, { count: summary.done })}</h3>
        {summary.skipped.length > 0 && (
          <>
            <p className="text-xs text-ink-3">{t('bulk.skipped', { count: summary.skipped.length })}</p>
            <ul className="max-h-64 overflow-auto divide-y divide-line/60 rounded-lg border border-line">
              {summary.skipped.map(s => (
                <li key={s.id} className="px-3 py-2 text-xs">
                  <button type="button" onClick={() => onOpen(s.id)} className="font-medium text-accent hover:underline text-left">{s.label}</button>
                  <p className="text-ink-3">{s.reason}</p>
                </li>
              ))}
            </ul>
          </>
        )}
        <div className="flex justify-end pt-1">
          <button type="button" onClick={onClose} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover">{t('common:actions.close')}</button>
        </div>
      </div>
    </Dialog>
  )
}
