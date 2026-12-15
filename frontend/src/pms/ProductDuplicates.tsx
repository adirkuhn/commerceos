import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { DuplicatesStrip } from '../dedupe/DuplicatesStrip'
import type { PairField } from '../dedupe/types'
import { useDateFormat } from '../format/DateFormatProvider'
import { listProductDuplicates, mergeProduct, previewProductMerge } from './api'
import type { ProductDuplicateSummary } from './types'

// ProductDuplicates is the products list's "Possible duplicates (n)"
// strip: products whose SKUs share a SKU code (as codes compare) or a
// barcode, or that share a name (weak: for the shop to judge). Merge
// keeps one and folds the other into it -- its stock, sales, purchases,
// channel listings -- after the shop confirms, pairing the SKUs as the
// merge preview suggests; when the SKUs cannot be paired that way, it
// says to merge from the product's own page, where the shop pairs them.
export function ProductDuplicates({ token, reload, onMerged }: {
  token: string
  reload?: number
  onMerged: () => void
}) {
  const { t } = useTranslation('pms')
  const { formatDate } = useDateFormat()

  const load = useCallback(() => listProductDuplicates(token), [token])
  const merge = useCallback(async (keepId: string, dropId: string) => {
    const preview = await previewProductMerge(token, dropId, { target_product_id: keepId })
    if (preview.targets.length === 0) throw new Error(t('duplicates.pairSkus'))
    await mergeProduct(token, dropId, { target_product_id: keepId, sku_mapping: preview.sku_mapping })
  }, [token, t])

  const fields = useMemo<PairField<ProductDuplicateSummary>[]>(() => [
    { key: 'name', label: t('duplicates.name'), value: d => d.name },
    { key: 'sku', label: t('duplicates.sku'), value: d => d.sku_codes.join(', ') },
    { key: 'barcode', label: t('duplicates.barcode'), value: d => d.barcodes.join(', ') },
    { key: 'channels', label: t('duplicates.channels'), value: d => d.channels.join(', ') },
    { key: 'created', label: t('duplicates.added'), value: d => formatDate(d.created_at) },
  ], [t, formatDate])

  const reasonLabel = useCallback((r: string) => {
    switch (r) {
      case 'same_sku': return t('duplicates.reason.same_sku')
      case 'same_barcode': return t('duplicates.reason.same_barcode')
      case 'same_name': return t('duplicates.reason.same_name')
      default: return r
    }
  }, [t])

  return (
    <DuplicatesStrip<ProductDuplicateSummary> load={load} merge={merge} fields={fields} nameOf={d => d.name}
      linkTo={id => `/products/${encodeURIComponent(id)}`} reasonLabel={reasonLabel} weakLabel={t('duplicates.weak')}
      reload={reload} onMerged={onMerged} />
  )
}
