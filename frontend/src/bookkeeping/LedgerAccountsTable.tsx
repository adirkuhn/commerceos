import { useTranslation } from 'react-i18next'
import { LEDGER_TYPES, type LedgerAccount } from './types'

// The accounts grouped by type, in chart order; the ones the books rely
// on say what for.
export function LedgerAccountsTable({ accounts }: { accounts: LedgerAccount[] }) {
  const { t } = useTranslation('settings')
  return (
    <div className="space-y-6">
      {LEDGER_TYPES.map(type => {
        const rows = accounts.filter(a => a.type === type)
        if (rows.length === 0) return null
        const caption = t(`chart.type.${type}`)
        return (
          <table key={type} aria-label={caption} className="w-full text-sm bg-raised rounded-xl border border-line overflow-hidden">
            <caption className="text-left text-xs font-semibold caps-label text-ink-4 pb-2">{caption}</caption>
            <thead className="sr-only">
              <tr>
                <th scope="col">{t('chart.code')}</th>
                <th scope="col">{t('chart.name')}</th>
                <th scope="col">{t('chart.usedFor')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {rows.map(a => (
                <tr key={a.id}>
                  <td className="px-4 py-2.5 w-28 tabular-nums text-ink-3">{a.code}</td>
                  <td className="px-4 py-2.5 text-ink">{a.name}</td>
                  <td className="px-4 py-2.5 w-44 text-right">
                    {a.role && <span className="inline-block rounded-full bg-accent/10 text-accent text-2xs font-medium px-2 py-0.5">{t(`chart.role.${a.role}`)}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      })}
    </div>
  )
}
