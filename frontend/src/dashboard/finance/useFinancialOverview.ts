import i18next from 'i18next'
import { useEffect, useState } from 'react'
import { apiErrorText } from '../../api/apiErrorText'
import { getFinancialOverview } from './api'
import type { FinancialOverview } from './types'

// The Today page's money part, loaded on its own so the work queue never
// waits for the books. Nothing loads while enabled is false.
export function useFinancialOverview(token: string, enabled: boolean): { data: FinancialOverview | null; error: string | null } {
  const [data, setData] = useState<FinancialOverview | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!token || !enabled) return
    let cancelled = false
    setError(null)
    getFinancialOverview(token)
      .then(d => { if (!cancelled) setData(d) })
      .catch((e: unknown) => { if (!cancelled) setError(apiErrorText(e) ?? i18next.t('dashboard:errors.unknown')) })
    return () => { cancelled = true }
  }, [token, enabled])

  return { data, error }
}
