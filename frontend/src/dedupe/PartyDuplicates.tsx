import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'
import { DuplicatesStrip } from './DuplicatesStrip'
import type { DuplicatePair, PairField, PartySummary } from './types'

// PartyDuplicates is the duplicates strip for customers or suppliers:
// the fields the side-by-side view compares, and what each reason says.
export function PartyDuplicates({ load, merge, linkTo, reload, onMerged }: {
  load: () => Promise<DuplicatePair<PartySummary>[]>
  merge: (keepId: string, dropId: string) => Promise<unknown>
  linkTo: (id: string) => string
  reload?: number
  onMerged: () => void
}) {
  const { t } = useTranslation('dedupe')
  const { formatDate } = useDateFormat()
  const sourceLabel = useCallback((s: string) => {
    switch (s) {
      case 'woocommerce': return t('sources.woocommerce')
      case 'bookkeeping_import': return t('sources.bookkeeping_import')
      default: return s
    }
  }, [t])
  const fields = useMemo<PairField<PartySummary>[]>(() => [
    { key: 'name', label: t('fields.name'), value: p => p.name },
    { key: 'email', label: t('fields.email'), value: p => p.email },
    { key: 'phone', label: t('fields.phone'), value: p => p.phone },
    { key: 'vat', label: t('fields.vat'), value: p => p.vat_number },
    { key: 'kvk', label: t('fields.kvk'), value: p => p.kvk_number },
    { key: 'iban', label: t('fields.iban'), value: p => p.iban },
    { key: 'address', label: t('fields.address'), value: p => p.address },
    { key: 'postcode', label: t('fields.postcode'), value: p => p.postcode },
    { key: 'city', label: t('fields.city'), value: p => p.city },
    { key: 'country', label: t('fields.country'), value: p => p.country },
    { key: 'sources', label: t('fields.sources'), value: p => p.sources.map(sourceLabel).join(', ') },
    { key: 'created', label: t('fields.created'), value: p => (p.created_at ? formatDate(p.created_at) : '') },
  ], [t, formatDate, sourceLabel])
  const reasonLabel = useCallback((r: string) => {
    switch (r) {
      case 'vat': return t('reasons.vat')
      case 'kvk': return t('reasons.kvk')
      case 'iban': return t('reasons.iban')
      case 'email': return t('reasons.email')
      case 'name_postcode': return t('reasons.name_postcode')
      case 'name': return t('reasons.name')
      default: return r
    }
  }, [t])
  return (
    <DuplicatesStrip<PartySummary> load={load} merge={merge} fields={fields} nameOf={p => p.name || p.email || p.id}
      linkTo={linkTo} reasonLabel={reasonLabel} reload={reload} onMerged={onMerged} />
  )
}
