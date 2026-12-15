import type { PairField } from './types'

// How a field of the two records compares: the same (blanks and case
// aside), different, or only one has it (a merge fills the kept one's
// blank from the other).
export type FieldState = 'same' | 'differs' | 'keepOnly' | 'dropOnly' | 'empty'

function norm(v: string): string {
  return v.trim().toLowerCase().replace(/\s+/g, ' ')
}

export function compareField<T>(field: PairField<T>, keep: T, drop: T): FieldState {
  const a = norm(field.value(keep))
  const b = norm(field.value(drop))
  if (!a && !b) return 'empty'
  if (!b) return 'keepOnly'
  if (!a) return 'dropOnly'
  return a === b ? 'same' : 'differs'
}

// The pair the other way round: the shop may keep the other one.
export function swapped<P extends { keep: unknown; drop: unknown }>(p: P): P {
  return { ...p, keep: p.drop, drop: p.keep }
}
