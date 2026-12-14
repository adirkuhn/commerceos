import { useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import clsx from 'clsx'
import { ArrowLeft, ChevronDown, ChevronRight, Download, RefreshCw, Send, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { downloadBlob } from '../newsletter/download'
import { deleteBatch, exportBatch, listAccounts, listBatches, listPayables, sendBatchToRevolut } from './api'
import { PayDialog } from './PayDialog'
import type { BankAccount, BatchMethod, BatchStatus, Payee, PaymentBatch } from './types'
import { errorCodeText, primary, secondary } from './ui'

const TH = 'px-3 py-2 font-medium text-ink-4 caps-label text-left'

export function BatchStatusBadge({ status, method = 'sepa_file' }: { status: BatchStatus; method?: BatchMethod }) {
  const { t } = useTranslation('bank')
  return (
    <span className={clsx('inline-block rounded-full px-2 py-0.5 text-2xs font-medium',
      status === 'done' && 'bg-success/10 text-success',
      status === 'exported' && 'bg-accent/10 text-accent',
      status === 'draft' && 'bg-ink-4/10 text-ink-3')}>
      {method === 'revolut_draft' && status !== 'done' ? t(`payments.revolutStatus.${status}`) : t(`payments.status.${status}`)}
    </span>
  )
}

// SupplierPayments (/bank/payments): what is still to pay to suppliers,
// and the payment batches made of it. Picked documents become one batch
// paid from a bank account; its SEPA file is uploaded to the bank, and the
// batch is done once the bank shows every payment. pick preselects
// documents (from the Incoming list).
export function SupplierPayments({ token, pick, onBack }: { token: string; pick?: string[]; onBack: () => void }) {
  const { t } = useTranslation(['bank', 'common'])
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [payees, setPayees] = useState<Payee[] | null>(null)
  const [batches, setBatches] = useState<PaymentBatch[]>([])
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [selected, setSelected] = useState<Set<string>>(() => new Set(pick ?? []))
  const [paying, setPaying] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    Promise.all([listPayables(token), listBatches(token), listAccounts(token)])
      .then(([p, b, a]) => { if (live) { setPayees(p); setBatches(b); setAccounts(a); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('payments.loadFailed')) })
    return () => { live = false }
  }, [token, reload, t])

  // Documents picked elsewhere open the batch dialog once they are loaded.
  const opened = useRef(false)
  useEffect(() => {
    if (opened.current || !payees || !pick || pick.length === 0) return
    opened.current = true
    if (payees.some(p => pick.includes(p.document_id) && p.problem === '')) setPaying(true)
  }, [pick, payees])

  const payable = (payees ?? []).filter(p => p.problem === '')
  const picked = payable.filter(p => selected.has(p.document_id))
  const allPicked = payable.length > 0 && picked.length === payable.length
  const accountName = (id: string) => accounts.find(a => a.id === id)?.name ?? '—'
  const docRef = useMemo(() => {
    const m = new Map<string, string>()
    for (const p of payees ?? []) m.set(p.document_id, p.reference)
    return m
  }, [payees])

  const toggle = (id: string) => setSelected(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })

  async function download(b: PaymentBatch) {
    setError('')
    try {
      const f = await exportBatch(token, b.id)
      downloadBlob(f.blob, f.name)
      setReload(n => n + 1)
    } catch (e) {
      setError(apiErrorText(e) ?? t('payments.failed'))
    }
  }

  async function resend(b: PaymentBatch) {
    setError('')
    try {
      await sendBatchToRevolut(token, b.id)
      setReload(n => n + 1)
    } catch (e) {
      setError(apiErrorText(e) ?? t('payments.failed'))
    }
  }

  async function remove(b: PaymentBatch) {
    if (!(await confirm({ title: t('payments.confirmDelete'), confirmLabel: t('payments.delete'), destructive: true }))) return
    setError('')
    try {
      await deleteBatch(token, b.id)
      setReload(n => n + 1)
    } catch (e) {
      setError(apiErrorText(e) ?? t('payments.failed'))
    }
  }

  return (
    <div className="flex flex-col h-full overflow-auto">
      {confirmDialog}
      {paying && (
        <PayDialog token={token} payees={picked} accounts={accounts}
          onClose={() => setPaying(false)}
          onMade={() => { setPaying(false); setSelected(new Set()); setReload(n => n + 1) }}
          onKept={() => setReload(n => n + 1)} />
      )}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} aria-label={t('payments.back')} className="p-1 text-ink-4 hover:text-ink"><ArrowLeft size={15} /></button>
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('payments.heading')}</h1>
          <p className="text-xs text-ink-4">{t('payments.intro')}</p>
        </div>
        <button type="button" disabled={picked.length === 0} onClick={() => setPaying(true)} className={clsx(primary, 'ml-auto')}>
          <Send size={13} /> {t('payments.make', { count: picked.length })}
        </button>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}

      <section aria-label={t('payments.toPay')} className="p-5">
        <h2 className="text-xs font-semibold text-ink mb-2">{t('payments.toPay')}</h2>
        {payees && payees.length === 0 && <p className="text-xs text-ink-4">{t('payments.nothingToPay')}</p>}
        {payees && payees.length > 0 && (
          <div className="overflow-x-auto rounded-lg border border-line">
            <table className="w-full text-xs">
              <thead className="bg-sunken">
                <tr>
                  <th className="px-3 py-2 w-8">
                    <input type="checkbox" aria-label={t('payments.selectAll')} checked={allPicked} disabled={payable.length === 0}
                      onChange={() => setSelected(allPicked ? new Set() : new Set(payable.map(p => p.document_id)))} />
                  </th>
                  <th className={TH}>{t('payments.col.document')}</th>
                  <th className={TH}>{t('payments.col.supplier')}</th>
                  <th className={TH}>{t('payments.col.iban')}</th>
                  <th className={TH}>{t('payments.col.due')}</th>
                  <th className={clsx(TH, 'text-right')}>{t('payments.col.open')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line/60">
                {payees.map(p => {
                  const name = p.reference || p.supplier_name || p.document_id.slice(0, 8)
                  return (
                    <tr key={p.document_id} className={clsx(p.problem && 'text-ink-4')}>
                      <td className="px-3 py-2">
                        <input type="checkbox" checked={selected.has(p.document_id)} disabled={p.problem !== ''}
                          onChange={() => toggle(p.document_id)} aria-label={t('payments.select', { name })} />
                      </td>
                      <td className="px-3 py-2">
                        <Link to={`/incoming/${encodeURIComponent(p.document_id)}`} className="text-accent hover:underline">{p.reference || '—'}</Link>
                        {p.open_batch?.method === 'revolut_draft'
                          ? <span className="block text-2xs text-warning">{t(p.open_batch.sent ? 'payments.inRevolutDraft' : 'payments.notInRevolut', { date: formatDate(p.open_batch.execution_date) })}</span>
                          : p.problem && <span className="block text-2xs text-warning">{errorCodeText(p.problem)}</span>}
                      </td>
                      <td className="px-3 py-2">{p.supplier_name || '—'}</td>
                      <td className="px-3 py-2 font-mono">{p.iban || '—'}</td>
                      <td className="px-3 py-2">{p.due_date ? formatDate(p.due_date) : '—'}</td>
                      <td className="px-3 py-2 text-right"><Money minor={p.open_minor} currency={p.currency} className="tabular-nums" /></td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-label={t('payments.batches')} className="px-5 pb-5">
        <h2 className="text-xs font-semibold text-ink mb-2">{t('payments.batches')}</h2>
        {batches.length === 0 && <p className="text-xs text-ink-4">{t('payments.noBatches')}</p>}
        <ul className="space-y-2">
          {batches.map(b => {
            const expanded = open === b.id
            const paid = b.items.some(it => it.paid_minor !== 0)
            return (
              <li key={b.id} className="rounded-lg border border-line">
                <div className="flex flex-wrap items-center gap-3 px-3 py-2">
                  <button type="button" onClick={() => setOpen(expanded ? null : b.id)} aria-expanded={expanded}
                    aria-label={t('payments.batchOf', { date: formatDate(b.execution_date) })}
                    className="flex items-center gap-2 text-left text-xs text-ink">
                    {expanded ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                    <span className="font-medium">{t('payments.batchOf', { date: formatDate(b.execution_date) })}</span>
                    <span className="text-ink-4">· {accountName(b.account_id)} · {t('payments.items', { count: b.items.length })}</span>
                  </button>
                  <BatchStatusBadge status={b.status} method={b.method} />
                  <span className="ml-auto text-xs text-right">
                    <Money minor={b.total_minor} currency="EUR" className="font-semibold tabular-nums" />
                    {b.status === 'exported' && b.open_minor !== b.total_minor && (
                      <span className="block text-2xs text-ink-4">{t('payments.stillOpen')} <Money minor={b.open_minor} currency="EUR" /></span>
                    )}
                  </span>
                  {b.method === 'revolut_draft'
                    ? b.status === 'draft' && (
                      <button type="button" onClick={() => { void resend(b) }} className={secondary}>
                        <RefreshCw size={13} /> {t('payments.sendAgain')}
                      </button>
                    )
                    : (
                      <button type="button" onClick={() => { void download(b) }} className={secondary}>
                        <Download size={13} /> {t('payments.download')}
                      </button>
                    )}
                  <button type="button" disabled={paid} onClick={() => { void remove(b) }} aria-label={t('payments.delete')}
                    title={paid ? t('payments.deleteBlocked') : t('payments.delete')} className="p-1.5 text-ink-4 hover:text-danger disabled:opacity-40">
                    <Trash2 size={13} />
                  </button>
                </div>
                {expanded && (
                  <table className="w-full text-xs border-t border-line">
                    <tbody className="divide-y divide-line/60">
                      {b.items.map(it => (
                        <tr key={it.id}>
                          <td className="px-3 py-1.5">
                            <Link to={`/incoming/${encodeURIComponent(it.document_id)}`} className="text-accent hover:underline">
                              {docRef.get(it.document_id) || it.remittance || it.creditor_reference || '—'}
                            </Link>
                          </td>
                          <td className="px-3 py-1.5">{it.creditor_name}</td>
                          <td className="px-3 py-1.5 font-mono">{it.creditor_iban}</td>
                          <td className="px-3 py-1.5 text-ink-4">{it.creditor_reference || it.remittance}</td>
                          <td className="px-3 py-1.5 text-right"><Money minor={it.amount_minor} currency="EUR" className="tabular-nums" /></td>
                          <td className="px-3 py-1.5 text-right text-2xs">
                            {it.paid_minor >= it.amount_minor
                              ? <span className="text-success">{t('payments.seenOnBank')}</span>
                              : <span className="text-ink-4">{t('payments.notSeen')}</span>}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </li>
            )
          })}
        </ul>
      </section>
    </div>
  )
}
