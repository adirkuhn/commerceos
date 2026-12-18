import { useEffect, useState } from 'react'
import { useAuth } from './AuthContext'
import { isReadOnlyRole } from './roles'
import { getUserEffectivePermissions } from '../iam/api'

// The signed-in user's rules, read once per session (token + user).
const rulesCache = new Map<string, Promise<string[]>>()

function myRules(token: string, userId: string): Promise<string[]> {
  const key = `${userId}:${token}`
  let p = rulesCache.get(key)
  if (!p) {
    p = getUserEffectivePermissions(token, userId).then(r => r.permissions)
    // A failed read is not kept: the next screen asks again.
    p.catch(() => rulesCache.delete(key))
    rulesCache.set(key, p)
  }
  return p
}

// useCanWrite says whether to offer an action whose route needs rule
// (the backend's role guard: {system}.{resource}.{action}). Every role
// but customer_user may; a customer_user may when one of their groups
// holds the rule. Until the rules are read the action stays hidden. Only
// decides what the UI offers; the backend enforces.
export function useCanWrite(rule: string): boolean {
  const { token, user } = useAuth()
  const readOnly = isReadOnlyRole(user?.role)
  const [held, setHeld] = useState<string[] | null>(null)

  useEffect(() => {
    if (!readOnly || !token || !user?.user_id) return
    let live = true
    myRules(token, user.user_id).then(
      rules => { if (live) setHeld(rules) },
      // Unreadable rules: keep the action hidden; the backend would refuse it anyway.
      () => { if (live) setHeld([]) },
    )
    return () => { live = false }
  }, [readOnly, token, user?.user_id])

  if (!readOnly) return true
  return held?.includes(rule) ?? false
}

// Only for tests.
export function clearRulesCache(): void {
  rulesCache.clear()
}
