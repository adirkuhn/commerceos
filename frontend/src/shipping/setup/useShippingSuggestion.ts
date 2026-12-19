import { useEffect, useState } from 'react'
import { useModules } from '../../modules/ModulesProvider'
import * as api from './api'
import type { ShippingSuggestion } from './types'
import { showApiError } from '../../components/common/errorToast'

export interface LabelRouting {
  // 'off' while the Shipping module is off (packing works as before);
  // 'unmapped' when the order's shipping method has no mapping yet.
  state: 'off' | 'loading' | 'mapped' | 'unmapped'
  suggestion: ShippingSuggestion | null
  // Provider ids turned off in the Shipping setup; label flows don't offer
  // them.
  disabledProviders: ReadonlySet<string>
}

const OFF: LabelRouting = { state: 'off', suggestion: null, disabledProviders: new Set() }

// What the Shipping module says about an order's label: the provider and
// carrier its shipping method is mapped to, and the providers turned off.
// A failed read shows its error and degrades to "unmapped" -- packing
// falls back to the default connection, same as for a method nobody
// mapped.
export function useShippingSuggestion(token: string, shippingMethod: string | undefined): LabelRouting {
  const on = useModules().isOn('shipping')
  const [routing, setRouting] = useState<LabelRouting>(OFF)

  useEffect(() => {
    if (!on || !token) {
      setRouting(OFF)
      return
    }
    let live = true
    setRouting(r => ({ ...r, state: 'loading', suggestion: null }))
    const suggestion = shippingMethod
      ? api.suggestShipping(token, shippingMethod).catch((err): ShippingSuggestion => { showApiError(err); return { mapped: false } })
      : Promise.resolve<ShippingSuggestion>({ mapped: false })
    const disabled = api.listShippingProviders(token)
      .then(list => new Set(list.filter(p => !p.enabled).map(p => p.id)))
      .catch(err => { showApiError(err); return new Set<string>() })
    Promise.all([suggestion, disabled]).then(([s, d]) => {
      if (live) setRouting({ state: s.mapped ? 'mapped' : 'unmapped', suggestion: s, disabledProviders: d })
    })
    return () => { live = false }
  }, [on, token, shippingMethod])

  return routing
}
