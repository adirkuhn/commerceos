import { useEffect, useState } from 'react'
import i18next from 'i18next'
import { listCouriers } from '../deliveries/courierApi'
import { listCarriers, listShippingProviders } from '../shipping/setup/api'
import { apiErrorText } from '../api/apiErrorText'
import { useModules } from '../modules/ModulesProvider'
import { handoverHandlers, type HandoverHandler } from './handlers'

interface State {
  handlers: HandoverHandler[]
  loading: boolean
  error: string | null
}

// The couriers (only with the Deliveries module on) and carriers the shop
// can hand packages over to.
export function useHandoverHandlers(token: string): State {
  const { isOn, ready } = useModules()
  const withCouriers = isOn('deliveries')
  const [state, setState] = useState<State>({ handlers: [], loading: true, error: null })

  useEffect(() => {
    if (!token || !ready) return
    let cancelled = false
    setState(s => ({ ...s, loading: true, error: null }))
    Promise.all([withCouriers ? listCouriers(token) : Promise.resolve([]), listShippingProviders(token), listCarriers(token)])
      .then(([couriers, providers, carriers]) => {
        if (!cancelled) setState({ handlers: handoverHandlers(couriers, providers, carriers), loading: false, error: null })
      })
      .catch(err => {
        if (!cancelled) setState({ handlers: [], loading: false, error: apiErrorText(err) ?? i18next.t('shipping:handover.loadFailed') })
      })
    return () => { cancelled = true }
  }, [token, ready, withCouriers])

  return state
}
