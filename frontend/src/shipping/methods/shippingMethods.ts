import type { UsedShippingMethod } from '../../oms/types'

// A shipping method as people know it: its title, or its id when no order
// gave it one.
export function methodTitle(methods: UsedShippingMethod[], method: string): string {
  return methods.find(m => m.method === method)?.title || method
}

// Picker text: the title, with the id after it when they differ, so two
// methods with the same title can still be told apart.
export function methodOptionLabel(m: UsedShippingMethod): string {
  return m.title && m.title !== m.method ? `${m.title} · ${m.method}` : m.method
}

// The methods still to choose from, most used first (as the API lists them).
export function remainingMethods(methods: UsedShippingMethod[], taken: Iterable<string>): UsedShippingMethod[] {
  const used = new Set(taken)
  return methods.filter(m => !used.has(m.method))
}
