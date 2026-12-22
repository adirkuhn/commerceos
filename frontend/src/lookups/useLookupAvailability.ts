import { useEffect, useState } from 'react'
import { useAuth } from '../auth/AuthContext'
import { getLookupAvailability } from './api'
import type { LookupAvailability } from './types'

const OFF: LookupAvailability = { vies: false, kvk: false, kvk_source: '' }

// One request shared by every form on the page, kept briefly so opening
// several forms does not ask again; Settings > Lookups clears it on save.
let cached: { token: string; at: number; promise: Promise<LookupAvailability> } | null = null
const TTL_MS = 60_000

export function forgetLookupAvailability() {
  cached = null
}

function load(token: string): Promise<LookupAvailability> {
  const now = Date.now()
  if (!cached || cached.token !== token || now - cached.at > TTL_MS) {
    const promise = getLookupAvailability(token).catch(() => OFF)
    cached = { token, at: now, promise }
  }
  return cached.promise
}

// useSessionToken is the signed-in token, '' outside an AuthProvider: the
// lookups are optional extras on forms that are also rendered on their
// own. useAuth reads the context on every render either way, so the hook
// order stays the same.
function useSessionToken(): string {
  try {
    return useAuth().token ?? ''
  } catch {
    return ''
  }
}

/** Which lookups are on, with the session's token to use them; both off
 * until known, when it can't be read, or without a session. */
export function useLookupAvailability(): LookupAvailability & { token: string } {
  const token = useSessionToken()
  const [av, setAv] = useState<LookupAvailability>(OFF)
  useEffect(() => {
    if (!token) return
    let live = true
    void load(token).then(a => { if (live) setAv(a) })
    return () => { live = false }
  }, [token])
  return token ? { ...av, token } : { ...OFF, token }
}
