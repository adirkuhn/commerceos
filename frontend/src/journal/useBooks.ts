import { useCallback, useEffect, useState } from 'react'
import { listLedgerAccounts } from '../bookkeeping/api'
import type { LedgerAccount } from '../bookkeeping/types'
import { getTenantSettings } from '../settings/api'
import { apiErrorText } from '../api/apiErrorText'

// The shop's currency when it never picked one, as the backend has it
// (domain/settings FallbackCurrency).
export const FALLBACK_CURRENCY = 'USD'

export interface Books {
  /** null while loading. */
  accounts: LedgerAccount[] | null
  currency: string
  error: string
  /** Reads the accounts again: an account made since (a partner's) shows. */
  reload: () => void
}

// What every bookkeeping view needs: the chart's accounts and the shop's
// currency, which the books are kept in.
export function useBooks(token: string): Books {
  const [accounts, setAccounts] = useState<LedgerAccount[] | null>(null)
  const [currency, setCurrency] = useState(FALLBACK_CURRENCY)
  const [error, setError] = useState('')
  const [version, setVersion] = useState(0)
  const reload = useCallback(() => setVersion(v => v + 1), [])

  useEffect(() => {
    if (version === 0) return
    let live = true
    listLedgerAccounts(token)
      .then(list => { if (live) setAccounts(list) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? '') })
    return () => { live = false }
  }, [token, version])

  useEffect(() => {
    let live = true
    listLedgerAccounts(token)
      .then(list => { if (live) setAccounts(list) })
      .catch(e => { if (live) { setAccounts([]); setError(apiErrorText(e) ?? '') } })
    getTenantSettings(token)
      .then(s => { if (live && s.default_currency) setCurrency(s.default_currency) })
      .catch(() => { /* the fallback currency stays; amounts still read */ })
    return () => { live = false }
  }, [token])

  return { accounts, currency, error, reload }
}
