import i18next from 'i18next'
import { useEffect, useState } from 'react'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import type { PermissionRule } from '../types'

// The rules an owner can grant (the API's role guard table), loaded once
// per panel.
export function usePermissionRules(token: string): { rules: PermissionRule[]; loading: boolean; error: string | null } {
  const [rules, setRules] = useState<PermissionRule[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    api.listPermissionRules(token)
      .then(data => { if (live) setRules(data.rules) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? i18next.t('iam:unknownError')) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token])

  return { rules, loading, error }
}
