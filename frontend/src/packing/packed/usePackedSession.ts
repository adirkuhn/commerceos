import i18next from 'i18next'
import { useEffect, useState } from 'react'
import { getPackingSession } from '../../scanner/api'
import { apiErrorText } from '../../api/apiErrorText'
import { packedScans, type PackedScans } from './packedScans'

// What the finished packing session scanned; read once per session.
export function usePackedSession(token: string, sessionId: string) {
  const [scans, setScans] = useState<PackedScans | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    setScans(null)
    setError('')
    if (!token || !sessionId) return
    getPackingSession(token, sessionId)
      .then(detail => { if (live) setScans(packedScans(detail)) })
      .catch(err => { if (live) setError(apiErrorText(err) ?? i18next.t('packing:errors.loadSession')) })
    return () => { live = false }
  }, [token, sessionId])

  return { scans, error }
}
