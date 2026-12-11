import { useEffect, useState } from 'react'
import * as shippingApi from './api'
import { useShippingConnections } from './useShippingConnections'
import { MAILBOX_PACKAGE_TYPE, type ShippingSettingsResult } from './types'
import { shippingProviderCapabilities } from './shippingProviders'
import { connectionReady } from './connectionReadiness'
import { useShippingSuggestion } from './setup/useShippingSuggestion'
import { INTERNAL_PROVIDER } from './setup/types'
import { useOwnDelivery } from '../deliveries/useOwnDelivery'
import type { LocalDelivery } from '../deliveries/types'

export type LabelSize = 'A4' | 'A6'

// Whether a label is insured, and whether its package type can be at all.
export interface LabelInsurance {
  insured: boolean
  possible: boolean
}

// A connection's label settings, as a label starts on them.
interface LabelDefaults {
  autoPrint: boolean
  carrier: number
  packageType: number
  insure: boolean
  // The carriers with an insurance setting of their own.
  insureByCarrier: ReadonlyMap<number, boolean>
}

const BUILT_IN_DEFAULTS: LabelDefaults = { autoPrint: false, carrier: 1, packageType: 1, insure: false, insureByCarrier: new Map() }

function labelDefaults({ settings, carrier_overrides }: ShippingSettingsResult): LabelDefaults {
  const insureByCarrier = new Map<number, boolean>()
  for (const o of carrier_overrides ?? []) if (o.insure_by_default !== null) insureByCarrier.set(o.carrier, o.insure_by_default)
  return {
    autoPrint: settings?.auto_print_enabled ?? BUILT_IN_DEFAULTS.autoPrint,
    carrier: settings?.default_carrier ?? BUILT_IN_DEFAULTS.carrier,
    packageType: settings?.default_package_type ?? BUILT_IN_DEFAULTS.packageType,
    insure: settings?.insure_by_default ?? BUILT_IN_DEFAULTS.insure,
    insureByCarrier,
  }
}

// The order a label is for: its shipping method picks the provider and
// carrier when the Shipping module maps it.
interface LabelOrder {
  id: string
  shipping_method?: string
  local_delivery?: LocalDelivery | null
}

// Which shipping connection a label is made through, and that
// connection's label defaults. Starts on the provider the order's shipping
// method is mapped to (Shipping module), else packing's default
// connection; staff can switch per label (selectConnection) before
// creating it. Providers turned off in the Shipping setup are not offered.
//
// Own delivery (the shop's internal provider) is a provider too, without a
// connection: an order the shop delivers itself only ever goes through it
// (ownDelivery), any other order when staff pick it.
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
  const ownByOrder = useOwnDelivery(token, order)
  const ownDelivery = ownByOrder || suggestedId === INTERNAL_PROVIDER
  const routed = routing.state === 'mapped' || routing.state === 'unmapped'
  const offersOwnDelivery = ownDelivery || (Boolean(order) && routed && !routing.disabledProviders.has(INTERNAL_PROVIDER))
  const carrierConnection = connections.find(c => c.id === chosenId) ?? suggested ?? defaultConnection
  const viaOwnDelivery = ownDelivery || (offersOwnDelivery && (chosenId === INTERNAL_PROVIDER || (!all.loading && !carrierConnection)))
  const connection = viaOwnDelivery ? null : carrierConnection
  const capabilities = shippingProviderCapabilities(connection?.provider)
  // False while the connection misses setup (e.g. PostNL without a sender
  // address) -- the flow warns and won't create a label through it.
  const ready = viaOwnDelivery || connectionReady(connection)

  const [labelSize, setLabelSize] = useState<LabelSize>('A4')
  const [defaults, setDefaults] = useState(BUILT_IN_DEFAULTS)
  // The label size and auto-print also hold for an own label, which has no
  // connection of its own to set them on.
  const connectionId = carrierConnection?.id
  useEffect(() => {
    if (!token || !connectionId) return
    let cancelled = false
    shippingApi.getShippingSettings(token, connectionId)
      .then(result => {
        if (cancelled) return
        setLabelSize(result.settings?.default_label_size ?? 'A4')
        setDefaults(labelDefaults(result))
      })
      // No settings saved yet is normal -- the label still works on the
      // built-in defaults.
      .catch(() => { if (!cancelled) setDefaults(BUILT_IN_DEFAULTS) })
    return () => { cancelled = true }
  }, [token, connectionId])

  // The carrier sent with the label: staff's pick when the provider has a
  // carrier choice, else the connection's own (a provider that is its own
  // carrier ignores a pick left over from another connection).
  // The mapping's carrier leads while the label goes through the mapped
  // provider.
  const startCarrier = (suggested && connection?.id === suggested.id && routing.suggestion?.carrier_id) || defaults.carrier
  function carrierFor(chosen: number | null | undefined): number {
    return capabilities.hasCarrierChoice ? chosen ?? startCarrier : defaults.carrier
  }

  // Insurance for this label: staff's switch, else the setting for the
  // carrier it goes with, else the connection's. The backend resolves an
  // untouched switch (insureChoice null, what the label sends) the same way.
  function insuranceFor(carrier: number | null | undefined, packageType: number): LabelInsurance {
    const possible = packageType !== MAILBOX_PACKAGE_TYPE
    const byDefault = defaults.insureByCarrier.get(carrierFor(carrier)) ?? defaults.insure
    return { possible, insured: possible && (insureChoice ?? byDefault) }
  }

  // Another provider has its own insurance setting; the label starts on it.
  function selectConnection(id: string) {
    setChosenId(id)
    setInsureChoice(null)
  }

  return {
    connections, connection, capabilities, ready, selectConnection,
    ownDelivery, offersOwnDelivery, viaOwnDelivery, canCreateLabel: viaOwnDelivery || Boolean(connection),
    labelSize, setLabelSize, autoPrintEnabled: defaults.autoPrint, defaultCarrier: startCarrier, defaultPackageType: defaults.packageType, carrierFor,
    // 'unmapped': the Shipping module is on but the order's method has no
    // mapping -- the flow says so and uses the default connection.
    routing: routing.state, shippingMethod: order?.shipping_method,
    insuranceFor, insureChoice, setInsure: setInsureChoice,
  }
}

export type LabelConnection = ReturnType<typeof useLabelConnection>
