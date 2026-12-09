import { useEffect, useState } from 'react'
import { listLedgerAccounts } from '../../bookkeeping/api'
import type { LedgerAccount } from '../../bookkeeping/types'
import { useModules } from '../../modules/ModulesProvider'

// The shop's revenue accounts, the categories a line can be booked to.
// on is false while bookkeeping (Financial) is off or the chart is empty:
// lines then show no category.
export function useRevenueAccounts(token: string): { on: boolean; accounts: LedgerAccount[] } {
  const { isOn } = useModules()
  const financial = isOn('financial')
  const [accounts, setAccounts] = useState<LedgerAccount[]>([])
  useEffect(() => {
    if (!financial) {
      setAccounts([])
      return
    }
    let live = true
    listLedgerAccounts(token)
      .then(all => { if (live) setAccounts(all.filter(a => a.type === 'revenue')) })
      .catch(() => { if (live) setAccounts([]) })
    return () => { live = false }
  }, [token, financial])
  return { on: financial && accounts.length > 0, accounts }
}
