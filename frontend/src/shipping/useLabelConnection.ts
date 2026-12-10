import { useEffect, useState } from 'react'
import * as shippingApi from './api'
import { useShippingConnections } from './useShippingConnections'
import { shippingProviderCapabilities } from './shippingProviders'
import { connectionReady } from './connectionReadiness'
import { useShippingSuggestion } from './setup/useShippingSuggestion'

export type LabelSize = 'A4' | 'A6'

// The order a label is for: its shipping method picks the provider and
// carrier when the Shipping module maps it.
interface LabelOrder {
  id: string
  shipping_method?: string
}

// Which shipping connection a label is made through, and that
// connection's label defaults. Starts on the provider the order's shipping
// method is mapped to (Shipping module), else packing's default
// connection; staff can switch per label (selectConnection) before
// creating it. Providers turned off in the Shipping setup are not offered.
// Shared by the three label flows (packing page, scanner packing, sales
// order page).
export function useLabelConnection(token: string, order?: LabelOrder | null) {
  const all = useShippingConnections(token)
  const routing = useShippingSuggestion(token, order?.shipping_method)
  const connections = all.connections.filter(c => !routing.disabledProviders.has(c.id))
  const defaultConnection = all.defaultConnection && connections.includes(all.defaultConnection) ? all.defaultConnection : connections[0] ?? null
  const suggestedId = routing.suggestion?.provider_id ?? null
  const suggested = connections.find(c => c.id === suggestedId) ?? null
  const [chosenId, setChosenId] = useState<string | null>(null)
  const [insureChoice, setInsureChoice] = useState<boolean | null>(null)
  const orderId = order?.id
  useEffect(() => {
    setChosenId(null)
    setInsureChoice(null)
  }, [orderId])
  const connection = connections.find(c => c.id === chosenId) ?? suggested ?? defaultConnection
  const capabilities = shippingProviderCapabilities(connection?.provider)
  // False while the connection misses setup (e.g. PostNL without a sender
  // address) -- the flow warns and won't create a label through it.
  const ready = connectionReady(connection)

  const [labelSize, setLabelSize] = useState<LabelSize>('A4')
  const [autoPrintEnabled, setAutoPrintEnabled] = useState(false)
  const [defaultCarrier, setDefaultCarrier] = useState(1)
  const [defaultPackageType, setDefaultPackageType] = useState(1)
  const [defaultInsure, setDefaultInsure] = useState(false)
  const connectionId = connection?.id
  useEffect(() => {
    if (!token || !connectionId) return
    let cancelled = false
    shippingApi.getShippingSettings(token, connectionId)
      .then(result => {
        if (cancelled) return
        setAutoPrintEnabled(result.settings?.auto_print_enabled ?? false)
        setLabelSize(result.settings?.default_label_size ?? 'A4')
        setDefaultCarrier(result.settings?.default_carrier ?? 1)
        setDefaultPackageType(result.settings?.default_package_type ?? 1)
        setDefaultInsure(result.settings?.insure_by_default ?? false)
      })
      // No settings saved yet is normal -- the label still works on the
      // built-in defaults.
      .catch(() => { if (!cancelled) setAutoPrintEnabled(false) })
    return () => { cancelled = true }
  }, [token, connectionId])

  // The carrier sent with the label: staff's pick when the provider has a
  // carrier choice, else the connection's own (a provider that is its own
  // carrier ignores a pick left over from another connection).
  // The mapping's carrier leads while the label goes through the mapped
  // provider.
  const startCarrier = (suggested && connection?.id === suggested.id && routing.suggestion?.carrier_id) || defaultCarrier
  function carrierFor(chosen: number | null | undefined): number {
    return capabilities.hasCarrierChoice ? chosen ?? startCarrier : defaultCarrier
  }

  return {
    connections, connection, capabilities, ready, selectConnection: setChosenId,
    labelSize, setLabelSize, autoPrintEnabled, defaultCarrier: startCarrier, defaultPackageType, carrierFor,
    // 'unmapped': the Shipping module is on but the order's method has no
    // mapping -- the flow says so and uses the default connection.
    routing: routing.state, shippingMethod: order?.shipping_method,
    // Insurance for this label: staff's switch, else the connection's
    // setting. insureChoice (null = untouched) is what the label sends.
    insure: insureChoice ?? defaultInsure, insureChoice, setInsure: setInsureChoice,
  }
}

export type LabelConnection = ReturnType<typeof useLabelConnection>
