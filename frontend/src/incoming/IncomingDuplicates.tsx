import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { FileText } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { DuplicatesStrip } from '../dedupe/DuplicatesStrip'
import type { PairField } from '../dedupe/types'
import { useDateFormat } from '../format/DateFormatProvider'
import { useMoneyFormat } from '../format/amountVisibility'
import { fetchIncomingThumbnail, listIncomingDocumentDuplicates, markIncomingNotDuplicate, mergeIncomingDocuments } from './api'
import type { IncomingDuplicateSummary } from './types'

// IncomingDuplicates is the "Possible duplicates (n)" strip for incoming
// documents: each pair side by side, with a picture of each one's file,
// and a Merge that keeps one and folds the other into it, after the shop
// confirms. With only, it shows just the pairs that document is in (on
// the document's own page). onMerged gets the ids kept and removed;
// onNotDuplicate follows a pair kept apart (Not a duplicate).
export function IncomingDuplicates({ token, only, reload, onMerged, onNotDuplicate }: {
  token: string
  only?: string
  reload?: number
  onMerged: (keepId: string, dropId: string) => void
  onNotDuplicate?: () => void
}) {
  const { t } = useTranslation('incoming')
  const { formatDate } = useDateFormat()
  const money = useMoneyFormat()
  const lastMerge = useRef<[string, string] | null>(null)

  const load = useCallback(async () => {
    const all = await listIncomingDocumentDuplicates(token)
    return only ? all.filter(p => p.keep.id === only || p.drop.id === only) : all
  }, [token, only])
  const merge = useCallback(async (keepId: string, dropId: string) => {
    await mergeIncomingDocuments(token, keepId, dropId)
    lastMerge.current = [keepId, dropId]
  }, [token])
  const notDuplicate = useCallback((a: string, b: string) => markIncomingNotDuplicate(token, a, b), [token])
  const merged = useCallback(() => {
    const last = lastMerge.current
    lastMerge.current = null
    if (last) onMerged(last[0], last[1])
  }, [onMerged])

  const fields = useMemo<PairField<IncomingDuplicateSummary>[]>(() => [
    { key: 'kind', label: t('dedupe.kind'), value: d => `${t(`kind.${d.kind}`)} · ${t(`status.${d.status}`)}` },
    { key: 'supplier', label: t('dedupe.supplier'), value: d => d.supplier_name },
    { key: 'reference', label: t('dedupe.reference'), value: d => d.reference },
    { key: 'date', label: t('dedupe.date'), value: d => (d.document_date ? formatDate(d.document_date) : '') },
    { key: 'amount', label: t('dedupe.amount'), value: d => (d.gross_minor !== 0 ? money(d.gross_minor, d.currency) : '') },
    { key: 'paid', label: t('dedupe.paid'), value: d => (d.payments > 0 ? t('dedupe.payments', { count: d.payments, amount: money(d.paid_minor, d.currency) }) : '') },
    { key: 'files', label: t('dedupe.files'), value: d => d.files.join(', ') },
    { key: 'sources', label: t('dedupe.sources'), value: d => d.sources.map(s => t(`dedupe.source.${s}`)).join(', ') },
    { key: 'created', label: t('dedupe.added'), value: d => formatDate(d.created_at) },
  ], [t, formatDate, money])

  const reasonLabel = useCallback((r: string) => {
    switch (r) {
      case 'same_file': return t('duplicate.same_file')
      case 'same_reference': return t('duplicate.same_reference')
      case 'same_amount': return t('duplicate.same_amount')
      default: return r
    }
  }, [t])

  const nameOf = useCallback((d: IncomingDuplicateSummary) =>
    d.reference || d.files[0] || t(`kind.${d.kind}`), [t])

  return (
    <DuplicatesStrip<IncomingDuplicateSummary> load={load}
      merge={merge} notDuplicate={notDuplicate} onNotDuplicate={onNotDuplicate} fields={fields} nameOf={nameOf} linkTo={id => `/incoming/${encodeURIComponent(id)}`}
      reasonLabel={reasonLabel} reload={reload} onMerged={merged}
      preview={d => <Thumbnail token={token} doc={d} />} />
  )
}

// Thumbnail is a small picture of a document's file, read only as the
// pair is shown.
function Thumbnail({ token, doc }: { token: string; doc: IncomingDuplicateSummary }) {
  const { t } = useTranslation('incoming')
  const [url, setUrl] = useState<string | null>(null)
  useEffect(() => {
    if (!doc.has_preview) return
    let live = true
    let made: string | null = null
    fetchIncomingThumbnail(token, doc.id).then(blob => {
      if (!live || !blob) return
      made = URL.createObjectURL(blob)
      setUrl(made)
    }).catch(() => { /* without a picture the pair still shows its details */ })
    return () => { live = false; if (made) URL.revokeObjectURL(made) }
  }, [token, doc.id, doc.has_preview])
  if (!url) {
    return (
      <span className="flex h-24 w-20 items-center justify-center rounded-sm border border-line bg-sunken text-ink-4">
        <FileText size={16} aria-hidden />
      </span>
    )
  }
  return <img src={url} alt={t('dedupe.preview')} className="h-24 w-auto rounded-sm border border-line object-contain" />
}
