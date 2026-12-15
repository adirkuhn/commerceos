import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { TFunction } from 'i18next'
import { Merge } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { DuplicatesStrip } from '../dedupe/DuplicatesStrip'
import type { DuplicatePair, PairField } from '../dedupe/types'
import { useDateFormat } from '../format/DateFormatProvider'
import { useMoneyFormat } from '../format/amountVisibility'
import { listPaymentDuplicates, mergePaymentDuplicates } from './api'
import type { PaymentDuplicateDocument, PaymentDuplicateKind, PaymentDuplicatePair, PaymentDuplicatePayment } from './types'

// A payment as the side-by-side view shows it: the payment and the
// document it pays.
type PaymentRow = PaymentDuplicatePayment & { document: PaymentDuplicateDocument }

const documentPath = (d: PaymentDuplicateDocument) =>
  d.kind === 'invoice' ? `/invoices/${encodeURIComponent(d.id)}` : `/incoming/${encodeURIComponent(d.id)}`

// PaymentDuplicates is the bank page's "Possible duplicate payments (n)"
// strip: invoices and supplier documents overpaid because one payment was
// recorded twice (by the bank and by hand, an order rule or the
// bookkeeping import). Merge removes the copy after the shop confirms;
// the one matched with the bank stays. On the bank page because the pairs
// span sales and purchase documents, and the bank is where payments are
// checked.
export function PaymentDuplicates({ token, reload, onMerged }: {
  token: string
  reload?: number
  onMerged?: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const docs = useRef(new Map<string, PaymentDuplicateDocument>())

  const load = useCallback(async (): Promise<DuplicatePair<PaymentRow>[]> => {
    const pairs = await listPaymentDuplicates(token)
    docs.current = new Map(pairs.flatMap(p => [[p.keep.id, p.document], [p.drop.id, p.document]] as const))
    return pairs.map(p => ({
      keep: { ...p.keep, document: p.document },
      drop: { ...p.drop, document: p.document },
      reasons: [p.reason],
      strong: true,
    }))
  }, [token])
  const merge = useCallback(async (keepId: string, dropId: string) => {
    const doc = docs.current.get(keepId)
    if (!doc) return
    await mergePaymentDuplicates(token, doc.kind, doc.id, keepId, dropId)
  }, [token])

  const fields = useMemo<PairField<PaymentRow>[]>(() => [
    { key: 'document', label: t('paymentDuplicates.document'), value: r => `${t(`paymentDuplicates.kind.${r.document.kind}`)} ${r.document.number}`.trim() },
    { key: 'party', label: t('paymentDuplicates.party'), value: r => r.document.party },
    { key: 'paidOn', label: t('paymentDuplicates.paidOn'), value: r => formatDate(r.paid_on) },
    { key: 'amount', label: t('paymentDuplicates.amount'), value: r => money(r.amount_minor, r.document.currency) },
    { key: 'source', label: t('paymentDuplicates.source'), value: r => sourcesText(t, r) },
    {
      key: 'overpaid', label: t('paymentDuplicates.overpaid'),
      value: r => money(r.document.paid_minor - r.document.owed_minor, r.document.currency),
    },
  ], [t, formatDate, money])

  const reasonLabel = useCallback((r: string) =>
    r === 'bank_and_recorded' ? t('paymentDuplicates.reason.bank_and_recorded') : t('paymentDuplicates.reason.two_sources'), [t])

  return (
    <DuplicatesStrip<PaymentRow> load={load} merge={merge} fields={fields} reload={reload} onMerged={() => onMerged?.()}
      nameOf={r => `${r.document.number || r.document.party} · ${formatDate(r.paid_on)}`}
      linkTo={id => { const d = docs.current.get(id); return d ? documentPath(d) : '/bank' }}
      reasonLabel={reasonLabel} title={t('paymentDuplicates.title')} intro={t('paymentDuplicates.intro')} />
  )
}

function sourcesText(t: TFunction<'bank'>, p: PaymentDuplicatePayment): string {
  const sources = p.sources.length > 0 ? p.sources : [p.source]
  const text = sources.map(s => t(`paymentDuplicates.sourceName.${s}`)).join(', ')
  return p.booked_on_account ? `${text} · ${t('paymentDuplicates.onAccount')}` : text
}

// PaidTwice is the "Paid twice?" hint in a document's payments section:
// shown only while the document is overpaid by a payment recorded twice,
// with a Merge that removes the copy (the one matched with the bank
// stays) after the shop confirms. onMerged reads the document again.
export function PaidTwice({ token, kind, documentId, reload, onMerged }: {
  token: string
  kind: PaymentDuplicateKind
  documentId: string
  // reload: bump to look again (after a payment was added or removed).
  reload?: unknown
  onMerged: () => void
}) {
  const { t } = useTranslation('bank')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [pairs, setPairs] = useState<PaymentDuplicatePair[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [reads, setReads] = useState(0)

  useEffect(() => {
    let live = true
    listPaymentDuplicates(token, { kind, documentId })
      .then(p => { if (live) setPairs(p) })
      .catch(() => { if (live) setPairs([]) })
    return () => { live = false }
  }, [token, kind, documentId, reload, reads])

  if (pairs.length === 0 && !error) return null

  const describe = (p: PaymentDuplicatePayment, currency: string) =>
    `${formatDate(p.paid_on)} · ${money(p.amount_minor, currency)} · ${sourcesText(t, p)}`

  async function merge(p: PaymentDuplicatePair) {
    if (!(await confirm({
      title: t('paymentDuplicates.confirmTitle'),
      message: t('paymentDuplicates.confirmText', { drop: describe(p.drop, p.document.currency), keep: describe(p.keep, p.document.currency) }),
      confirmLabel: t('paymentDuplicates.merge'), destructive: true,
    }))) return
    setBusy(true)
    setError('')
    try {
      await mergePaymentDuplicates(token, kind, documentId, p.keep.id, p.drop.id)
      setReads(n => n + 1)
      onMerged()
    } catch (e) {
      setError(apiErrorText(e) ?? t('paymentDuplicates.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div role="note" aria-label={t('paymentDuplicates.paidTwice')} className="rounded-md border border-warning/30 bg-warning/5 px-3 py-2 text-xs space-y-1">
      {confirmDialog}
      <p className="font-medium text-ink">{t('paymentDuplicates.paidTwice')}</p>
      {pairs.map(p => (
        <div key={`${p.keep.id}:${p.drop.id}`} className="flex flex-wrap items-center gap-2" data-testid="paid-twice">
          <span className="text-ink-3">
            {t('paymentDuplicates.pair', { keep: describe(p.keep, p.document.currency), drop: describe(p.drop, p.document.currency) })}
          </span>
          <button type="button" disabled={busy} onClick={() => { void merge(p) }}
            className="ml-auto flex items-center gap-1 rounded-md border border-line bg-raised px-2 py-0.5 text-xs text-ink-2 hover:bg-hover disabled:opacity-50">
            <Merge size={12} /> {t('paymentDuplicates.merge')}
          </button>
        </div>
      ))}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </div>
  )
}
