import { useCallback, useEffect, useState } from 'react'
import * as integrationsApi from '../../integrations/api'
import type { BolOfferLink } from '../../integrations/types'
import { apiErrorText } from '../../api/apiErrorText'

export interface BolOfferLinksState {
  links: BolOfferLink[]
  loading: boolean
  error: string | null
  reload: () => void
}

// The product's Bol offer links: one per variant a push sends, with what
// needs the user (an EAN that no longer matches its offer, an offer
// linked to another product).
export function useBolOfferLinks(token: string | null, connectionId: string, productId: string): BolOfferLinksState {
  const [links, setLinks] = useState<BolOfferLink[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [version, setVersion] = useState(0)

  useEffect(() => {
    if (!token) return
    let cancelled = false
    setLoading(true)
    setError(null)
    integrationsApi.listBolOfferLinks(token, connectionId, productId)
      .then(result => { if (!cancelled) setLinks(result ?? []) })
      .catch(err => { if (!cancelled) setError(apiErrorText(err) ?? 'error') })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [token, connectionId, productId, version])

  const reload = useCallback(() => setVersion(v => v + 1), [])
  return { links, loading, error, reload }
}
