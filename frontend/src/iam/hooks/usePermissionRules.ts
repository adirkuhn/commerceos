import i18next from 'i18next'
import { useEffect, useState } from 'react'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import type { PermissionRule } from '../types'

// The rules an owner can grant (the API's role guard table), loaded once
// per panel, and the rules left out because only owners and admins may
// make their writes.
export function usePermissionRules(token: string): { rules: PermissionRule[]; ownerOnly: string[]; loading: boolean; error: string | null } {
  const [rules, setRules] = useState<PermissionRule[]>([])
  const [ownerOnly, setOwnerOnly] = useState<string[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    api.listPermissionRules(token)
      .then(data => { if (live) { setRules(data.rules); setOwnerOnly(data.owner_only ?? []) } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? i18next.t('iam:unknownError')) })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false }
  }, [token])

  return { rules, ownerOnly, loading, error }
}
