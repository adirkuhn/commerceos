import { useTranslation } from 'react-i18next'
import type { LedgerRole } from '../bookkeeping/types'
import { SearchSelect } from '../components/common/SearchSelect'
import { CustomerPicker } from '../customers/CustomerPicker'
import { input } from '../bank/ui'
import type { Supplier } from '../suppliers/types'
import type { DraftParty } from './lines'

// Whose balance an opening line is: a customer on the debtors account, a
// supplier on the creditors account, nobody elsewhere.
export function PartyField({ token, suppliers, n, role, value, onChange, disabled }: {
  token: string
  suppliers: Supplier[]
  /** The line's number, for its label. */
  n: number
  role?: LedgerRole
  value?: DraftParty
  onChange: (party: DraftParty | undefined) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('journal')
  if (role !== 'debtors' && role !== 'creditors') return null
  if (disabled) return value ? <p className="mt-1 text-xs text-ink-3">{value.name}</p> : null
  if (role === 'debtors') {
    return (
      <div role="group" aria-label={t('editor.customerOf', { n })} className="mt-1">
        <CustomerPicker token={token} value={value ? { id: value.id, name: value.name, email: '' } : null}
          onChange={c => onChange(c ? { kind: 'customer', id: c.id, name: c.name } : undefined)} />
      </div>
    )
  }
  // One deleted since keeps its place until another is picked.
  const known = suppliers.some(s => s.id === value?.id) || !value ? [] : [{ id: value.id, label: value.name }]
  const options = [{ id: '', label: t('editor.noSupplier') }, ...known, ...suppliers.map(s => ({ id: s.id, label: s.name }))]
  return (
    <div className="mt-1">
      <SearchSelect label={t('editor.supplierOf', { n })} searchLabel={t('editor.searchSupplier')} noMatches={t('editor.noSupplierMatches')}
        value={value?.id ?? null} options={options} placeholder={t('editor.pickSupplier')} className={input}
        onChange={id => onChange(id ? { kind: 'supplier', id, name: options.find(o => o.id === id)?.label ?? id } : undefined)} />
    </div>
  )
}
