import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { VatCode } from '../../bookkeeping/types'
import { formatRate } from '../../bookkeeping/format'
import { SearchSelect, type SearchOption } from '../../components/common/SearchSelect'
import { AddVatCodeDialog } from './AddVatCodeDialog'
import { useLineChoices } from './LineChoices'

// A line's VAT code, picked from the shop's sales codes by searching, the
// most used first. productRate set: a product line, whose own code may
// stay the product's ('' -- shown as the product's rate); otherwise a code
// must be picked. Those allowed to can add a code from here; it is picked
// at once.
export function LineVatPicker({ codes, value, onChange, label, productRate, className }: {
  codes: VatCode[]
  value: string | null
  onChange: (vatCodeId: string | null) => void
  label: string
  productRate?: number
  className?: string
}) {
  const { t, i18n } = useTranslation('documents')
  const { usage, addVatCode } = useLineChoices()
  const [adding, setAdding] = useState(false)
  // A code added here, shown until the shop's list has it.
  const [added, setAdded] = useState<VatCode[]>([])
  const product = productRate !== undefined
  // OSS codes are set by invoicing for consumers abroad; shown only on
  // the line that carries one.
  const all = [...codes, ...added.filter(a => !codes.some(c => c.id === a.id))].filter(c => !c.country || c.id === value)
  const options: SearchOption[] = [
    ...(product ? [{ id: '', label: t('linePicker.productVat', { rate: formatRate(productRate, i18n.language) }) }] : []),
    ...all.map(c => ({ id: c.id, label: c.name })),
  ]
  return (
    <>
      <SearchSelect value={value ?? ''} options={options} onChange={id => onChange(id || null)} label={label}
        searchLabel={t('linePicker.findVat')} placeholder={t('linePicker.pickVat')} noMatches={t('linePicker.noMatches')}
        featured={usage && usage.vat_code_ids.length > 0 ? { label: t('linePicker.mostUsed'), ids: usage.vat_code_ids } : undefined}
        action={addVatCode ? { label: t('linePicker.addVat'), onSelect: () => setAdding(true) } : undefined}
        invalid={!product && !value} className={className} />
      {adding && addVatCode && (
        <AddVatCodeDialog add={addVatCode} onClose={() => setAdding(false)}
          onAdded={code => { setAdded(a => [...a, code]); setAdding(false); onChange(code.id) }} />
      )}
    </>
  )
}

// The rate a line is taxed at: its own code's, else its product's.
export function lineVatRate(codes: VatCode[], vatCodeId: string | null | undefined, productRate: number): number {
  return codes.find(c => c.id === vatCodeId)?.rate_basis_points ?? productRate
}
