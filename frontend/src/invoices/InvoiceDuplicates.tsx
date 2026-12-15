import { useCallback, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { DuplicatesStrip } from '../dedupe/DuplicatesStrip'
import type { PairField } from '../dedupe/types'
import { useDateFormat } from '../format/DateFormatProvider'
import { useMoneyFormat } from '../format/amountVisibility'
import { listInvoiceDuplicates, mergeInvoices } from './api'
import type { InvoiceDuplicateSummary } from './types'

// InvoiceDuplicates is the "Possible duplicates (n)" strip for sales
// invoices: each pair side by side with what differs marked, and a Merge
// that keeps one and folds the other into it, after the shop confirms.
// With only, it shows just the pairs that invoice is in (on the invoice's
// own page). onMerged gets the ids kept and removed.
export function InvoiceDuplicates({ token, only, reload, onMerged }: {
  token: string
  only?: string
  reload?: number
  onMerged: (keepId: string, dropId: string) => void
}) {
  const { t } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const lastMerge = useRef<[string, string] | null>(null)

  const load = useCallback(async () => {
    const all = await listInvoiceDuplicates(token)
    return only ? all.filter(p => p.keep.id === only || p.drop.id === only) : all
  }, [token, only])
  const merge = useCallback(async (keepId: string, dropId: string) => {
    await mergeInvoices(token, keepId, dropId)
    lastMerge.current = [keepId, dropId]
  }, [token])
  const merged = useCallback(() => {
    const last = lastMerge.current
    lastMerge.current = null
    if (last) onMerged(last[0], last[1])
  }, [onMerged])

  const fields = useMemo<PairField<InvoiceDuplicateSummary>[]>(() => [
    { key: 'number', label: t('dedupe.number'), value: d => d.number },
    {
      key: 'status', label: t('dedupe.status'),
      value: d => [d.credit_note ? t('dedupe.creditNote') : '', d.status === 'draft' ? t('dedupe.draft') : d.external ? t('dedupe.external') : t('dedupe.issued')]
        .filter(Boolean).join(' · '),
    },
    { key: 'billTo', label: t('dedupe.billTo'), value: d => d.bill_to_name },
    { key: 'reference', label: t('dedupe.reference'), value: d => d.reference },
    { key: 'date', label: t('dedupe.date'), value: d => (d.issue_date ? formatDate(d.issue_date) : '') },
    { key: 'amount', label: t('dedupe.amount'), value: d => money(d.gross_minor, d.currency) },
    { key: 'paid', label: t('dedupe.paid'), value: d => (d.payments > 0 ? t('dedupe.payments', { count: d.payments, amount: money(d.paid_minor, d.currency) }) : '') },
    { key: 'sent', label: t('dedupe.sentLabel'), value: d => (d.sends > 0 ? t('dedupe.sent', { count: d.sends }) : '') },
    { key: 'order', label: t('dedupe.order'), value: d => (d.sales_order_id ? t('dedupe.linked') : '') },
    { key: 'original', label: t('dedupe.original'), value: d => d.original_name },
    { key: 'sources', label: t('dedupe.sources'), value: d => d.sources.map(s => t(`dedupe.source.${s}`)).join(', ') },
    { key: 'created', label: t('dedupe.added'), value: d => formatDate(d.created_at) },
  ], [t, formatDate, money])

  const reasonLabel = useCallback((r: string) => {
    switch (r) {
      case 'same_number': return t('dedupe.reason.same_number')
      case 'same_order': return t('dedupe.reason.same_order')
      case 'same_amount': return t('dedupe.reason.same_amount')
      default: return r
    }
  }, [t])

  const nameOf = useCallback((d: InvoiceDuplicateSummary) =>
    d.number || d.reference || `${t('dedupe.draft')} · ${d.bill_to_name}`, [t])

  return (
    <DuplicatesStrip<InvoiceDuplicateSummary> load={load} merge={merge} fields={fields} nameOf={nameOf}
      linkTo={id => `/invoices/${encodeURIComponent(id)}`} reasonLabel={reasonLabel} weakLabel={t('dedupe.weak')}
      reload={reload} onMerged={merged} />
  )
}
