import { useCallback, useEffect, useState } from 'react'
import { listSenderIdentities } from './api'
import type { SenderIdentity } from './types'

/** The shop's sender identities, archived ones too; reload after a change. */
export function useSenderIdentities(token: string) {
  const [identities, setIdentities] = useState<SenderIdentity[]>([])
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const reload = useCallback(async () => {
    try {
      setIdentities(await listSenderIdentities(token))
      setFailed(false)
    } catch {
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }, [token])
  useEffect(() => { void reload() }, [reload])
  return { identities, loading, failed, reload }
}
