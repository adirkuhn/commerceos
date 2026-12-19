import { useEffect, useState, useSyncExternalStore } from 'react'
import { useAuth } from './AuthContext'
import { isReadOnlyRole } from './roles'
import { getMyPermissions } from '../iam/api'
import { CodedApiError, READ_ONLY_REFUSED } from '../api/codedApiError'
import { showApiError } from '../components/common/errorToast'

// The signed-in user's rules, read once per session (token + user) and
// again whenever they may have changed (see refreshRules).
const rulesCache = new Map<string, Promise<string[]>>()

// #224: an owner may grant or take away a rule while the user is signed
// in. The rules are read again when the window gets focus back (the user
// returns from asking the owner), and when the server refuses a write with
// READ_ONLY_ROLE (CodedApiError announces READ_ONLY_REFUSED): the hidden
// actions then show, or the stale ones hide. At most once per
// REFRESH_GAP_MS, so a burst of refusals asks once.
//
// #232: a failed read leaves no cache entry, so "is anything cached" can't
// tell whether a read-only user is on screen. asked records that some
// screen read the rules (never for owners and admins), and a refresh then
// reads again even after a failure, or the hidden actions never came back.
const REFRESH_GAP_MS = 2000
let version = 0
let lastRefresh = 0
let asked = false
const listeners = new Set<() => void>()

function refreshRules(): void {
  const now = Date.now()
  if (!asked || now - lastRefresh < REFRESH_GAP_MS) return
  lastRefresh = now
  rulesCache.clear()
  version++
  listeners.forEach(l => l())
}

if (typeof window !== 'undefined') {
  window.addEventListener('focus', refreshRules)
  window.addEventListener(READ_ONLY_REFUSED, refreshRules)
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

// A refusal means the user holds no rules to show; anything else is a
// failure the user is told about (the actions stay hidden meanwhile).
function isRefusal(err: unknown): boolean {
  return err instanceof CodedApiError && (err.code === 'FORBIDDEN' || err.code === 'READ_ONLY_ROLE')
}

function myRules(token: string, userId: string): Promise<string[]> {
  const key = `${userId}:${token}`
  asked = true
  let p = rulesCache.get(key)
  if (!p) {
    p = getMyPermissions(token).then(r => r.permissions)
    // Told once per read, not once per action asking. A failed read is
    // not kept: the next screen, a focus or a refusal asks again.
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
  const read = useSyncExternalStore(subscribe, () => version)

  useEffect(() => {
    if (!readOnly || !token || !user?.user_id) return
    let live = true
    myRules(token, user.user_id).then(
      rules => { if (live) setHeld(rules) },
      // Shown by myRules; the action stays hidden (the backend would refuse it).
      () => { if (live) setHeld([]) },
    )
    return () => { live = false }
  }, [readOnly, token, user?.user_id, read])

  if (!readOnly) return true
  if (!held) return false
  return (typeof rule === 'string' ? [rule] : rule).every(r => held.includes(r))
}

// Only for tests.
export function clearRulesCache(): void {
  rulesCache.clear()
  lastRefresh = 0
  asked = false
}
