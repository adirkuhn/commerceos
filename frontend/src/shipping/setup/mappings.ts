import { providerLabel } from '../../webhooks/providerLabel'
import { INTERNAL_PROVIDER, type Carrier, type MethodMapping, type ShippingProvider } from './types'

// The providers that can ship carrier: the ones listing it, and only the
// internal provider for a carrier of the shop's own (it has no API).
export function providersFor(carrier: string, carriers: Carrier[], providers: ShippingProvider[]): ShippingProvider[] {
  const c = carriers.find(x => x.key === carrier)
  if (!c) return []
  if (!c.built_in) return providers.filter(p => p.id === INTERNAL_PROVIDER)
  return providers.filter(p => p.carriers.includes(carrier))
}

// list with the item at index moved by delta (-1 up, +1 down); unchanged
// at the ends.
export function moveItem<T>(list: readonly T[], index: number, delta: number): T[] {
  const to = index + delta
  if (to < 0 || to >= list.length) return [...list]
  const out = [...list]
  ;[out[index], out[to]] = [out[to], out[index]]
  return out
}

// A provider as people know it: MyParcel, PostNL, ... or internalLabel for
// the internal provider; the bare id when it no longer exists.
export function providerName(p: ShippingProvider | undefined, internalLabel: string, fallbackId = ''): string {
  if (!p) return fallbackId
  return p.id === INTERNAL_PROVIDER ? internalLabel : providerLabel(p.kind)
}

export function carrierName(carriers: Carrier[], key: string): string {
  return carriers.find(c => c.key === key)?.name ?? key
}

// The provider packing will suggest: the first one in the list that is on.
export function suggestedProvider(ids: readonly string[], providers: ShippingProvider[]): string | null {
  return ids.find(id => providers.find(p => p.id === id)?.enabled) ?? null
}

// The carriers one provider can ship, the other way round of providersFor.
export function carriersFor(providerId: string, carriers: Carrier[], providers: ShippingProvider[]): Carrier[] {
  return carriers.filter(c => providersFor(c.key, carriers, providers).some(p => p.id === providerId))
}

export interface MappingGroups {
  // Every provider that is on, with the mappings packing sends to it.
  active: { provider: ShippingProvider; mappings: MethodMapping[] }[]
  // Mappings whose providers are all off or gone.
  allOff: MethodMapping[]
}

// Each mapping once, under the provider packing suggests for it.
export function groupByProvider(mappings: readonly MethodMapping[], providers: ShippingProvider[]): MappingGroups {
  const first = (m: MethodMapping) => suggestedProvider(m.providers, providers)
  return {
    active: providers.filter(p => p.enabled).map(provider => ({ provider, mappings: mappings.filter(m => first(m) === provider.id) })),
    allOff: mappings.filter(m => first(m) === null),
  }
}
