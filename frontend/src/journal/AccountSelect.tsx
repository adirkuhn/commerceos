import { useTranslation } from 'react-i18next'
import { LEDGER_TYPES, offered, type LedgerAccount } from '../bookkeeping/types'
import { input } from '../bank/ui'

// A ledger account picker, grouped as the chart is: balance sheet first,
// then the profit and loss accounts.
export function AccountSelect({ id, label, accounts, value, onChange, disabled, placeholder, includeArchived }: {
  id: string
  label: string
  accounts: LedgerAccount[]
  value: string
  onChange: (id: string) => void
  disabled?: boolean
  /** The empty choice; "Choose an account" by default. */
  placeholder?: string
  /** Offer archived accounts too, as a filter over past entries does. */
  includeArchived?: boolean
}) {
  const { t } = useTranslation(['journal', 'settings'])
  const shown = includeArchived ? accounts : offered(accounts, value)
  return (
    <select id={id} aria-label={label} value={value} disabled={disabled} onChange={e => onChange(e.target.value)} className={input}>
      <option value="">{placeholder ?? t('journal:editor.pickAccount')}</option>
      {LEDGER_TYPES.map(type => {
        const list = shown.filter(a => a.type === type)
        if (list.length === 0) return null
        return (
          <optgroup key={type} label={t(`settings:chart.type.${type}`)}>
            {list.map(a => <option key={a.id} value={a.id}>{a.code} {a.name}</option>)}
          </optgroup>
        )
      })}
    </select>
  )
}

/** "1100 Bank", or "" for an account not in the chart. */
export function accountLabel(accounts: LedgerAccount[], id: string): string {
  const a = accounts.find(x => x.id === id)
  return a ? `${a.code} ${a.name}` : ''
}
