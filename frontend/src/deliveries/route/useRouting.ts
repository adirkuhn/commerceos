import { useCallback, useEffect, useState } from 'react'
import { getDeliveryRouting } from '../routeApi'
import type { DeliveryRouting } from '../routeTypes'
import { apiErrorText } from '../../api/apiErrorText'

export interface RoutingState {
  routing: DeliveryRouting | null
  error: string
  refresh: () => void
}

// Whether a route planner is connected, and where routes start.
export function useRouting(token: string): RoutingState {
  const [routing, setRouting] = useState<DeliveryRouting | null>(null)
  const [error, setError] = useState('')
  const [version, setVersion] = useState(0)

  useEffect(() => {
    if (!token) return
    let live = true
    getDeliveryRouting(token)
      .then(r => { if (live) { setRouting(r); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? String(e)) })
    return () => { live = false }
  }, [token, version])

  const refresh = useCallback(() => setVersion(v => v + 1), [])
  return { routing, error, refresh }
}
