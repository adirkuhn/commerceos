import { useTranslation } from 'react-i18next'
import type { VatCode } from '../../bookkeeping/types'
import { formatRate } from '../../bookkeeping/format'
import { SearchSelect, type SearchOption } from '../../components/common/SearchSelect'

// A line's VAT code, picked from the shop's sales codes by searching.
// productRate set: a product line, whose own code may stay the product's
// ('' -- shown as the product's rate); otherwise a code must be picked.
export function LineVatPicker({ codes, value, onChange, label, productRate, className }: {
  codes: VatCode[]
  value: string | null
  onChange: (vatCodeId: string | null) => void
  label: string
  productRate?: number
  className?: string
}) {
  const { t, i18n } = useTranslation('documents')
  const product = productRate !== undefined
  const options: SearchOption[] = [
    ...(product ? [{ id: '', label: t('linePicker.productVat', { rate: formatRate(productRate, i18n.language) }) }] : []),
    ...codes.map(c => ({ id: c.id, label: c.name })),
  ]
  return (
    <SearchSelect value={value ?? ''} options={options} onChange={id => onChange(id || null)} label={label}
      searchLabel={t('linePicker.findVat')} placeholder={t('linePicker.pickVat')} noMatches={t('linePicker.noMatches')}
      invalid={!product && !value} className={className} />
  )
}

// The rate a line is taxed at: its own code's, else its product's.
export function lineVatRate(codes: VatCode[], vatCodeId: string | null | undefined, productRate: number): number {
  return codes.find(c => c.id === vatCodeId)?.rate_basis_points ?? productRate
}
