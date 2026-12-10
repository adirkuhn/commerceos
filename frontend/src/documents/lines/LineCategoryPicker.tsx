import { useTranslation } from 'react-i18next'
import { offered, type LedgerAccount } from '../../bookkeeping/types'
import { SearchSelect, type SearchOption } from '../../components/common/SearchSelect'
import { useLineChoices } from './LineChoices'

// A line's category: the revenue account it is booked to, picked by
// searching, the most used first. '' (none) books it to the sales
// account, named after it.
export function LineCategoryPicker({ accounts, value, onChange, label }: {
  accounts: LedgerAccount[]
  value: string | null
  onChange: (ledgerAccountId: string | null) => void
  label: string
}) {
  const { t } = useTranslation('documents')
  const { usage } = useLineChoices()
  const sales = accounts.find(a => a.role === 'sales')
  const options: SearchOption[] = [
    { id: '', label: sales ? t('linePicker.salesDefault', { name: sales.name }) : t('linePicker.standard') },
    ...offered(accounts, value).filter(a => a.id !== sales?.id).map(a => ({ id: a.id, label: `${a.code} ${a.name}` })),
  ]
  return (
    <div className="flex items-center gap-1 text-2xs text-ink-4">
      <span aria-hidden>{t('linePicker.category')}</span>
      <SearchSelect value={value ?? ''} options={options} onChange={id => onChange(id || null)} label={label}
        searchLabel={t('linePicker.findCategory')} noMatches={t('linePicker.noMatches')}
        featured={usage && usage.category_ids.length > 0 ? { label: t('linePicker.mostUsed'), ids: usage.category_ids } : undefined}
        className="rounded px-1 py-0.5 text-2xs text-ink-3 hover:bg-hover" />
    </div>
  )
}
