import { useEffect, useState } from 'react'
import { useAuth } from './AuthContext'
import { isReadOnlyRole } from './roles'
import { getMyPermissions } from '../iam/api'
import { CodedApiError } from '../api/codedApiError'
import { showApiError } from '../components/common/errorToast'

// The signed-in user's rules, read once per session (token + user).
const rulesCache = new Map<string, Promise<string[]>>()

// A refusal means the user holds no rules to show; anything else is a
// failure the user is told about (the actions stay hidden meanwhile).
function isRefusal(err: unknown): boolean {
  return err instanceof CodedApiError && (err.code === 'FORBIDDEN' || err.code === 'READ_ONLY_ROLE')
}

function myRules(token: string, userId: string): Promise<string[]> {
  const key = `${userId}:${token}`
  let p = rulesCache.get(key)
  if (!p) {
    p = getMyPermissions(token).then(r => r.permissions)
    // Told once per read, not once per action asking. A failed read is
    // not kept: the next screen asks again.
    p.catch(err => {
      rulesCache.delete(key)
      if (!isRefusal(err)) showApiError(err)
    })
    rulesCache.set(key, p)
  }
  return p
}

// useCanWrite says whether to offer an action whose routes need rule, or
// every one of rules (the backend's role guard: {system}.{resource}.{action};
// see actionRules for the admin's actions). Every role but customer_user
// may; a customer_user may when their groups hold the rules (read from
// GET /iam/me/permissions). Until the rules are read the action stays
// hidden. Only decides what the UI offers; the backend enforces.
export function useCanWrite(rule: string | readonly string[]): boolean {
  const { token, user } = useAuth()
  const readOnly = isReadOnlyRole(user?.role)
  const [held, setHeld] = useState<string[] | null>(null)

  useEffect(() => {
    if (!readOnly || !token || !user?.user_id) return
    let live = true
    myRules(token, user.user_id).then(
      rules => { if (live) setHeld(rules) },
      // Shown by myRules; the action stays hidden (the backend would refuse it).
      () => { if (live) setHeld([]) },
    )
    return () => { live = false }
  }, [readOnly, token, user?.user_id])

  if (!readOnly) return true
  if (!held) return false
  return (typeof rule === 'string' ? [rule] : rule).every(r => held.includes(r))
}

// Only for tests.
export function clearRulesCache(): void {
  rulesCache.clear()
}
