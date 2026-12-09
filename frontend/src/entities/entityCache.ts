import type { EntityType } from './entityTypes'

// How long a loaded summary is shown without asking again.
export const CACHE_TTL_MS = 60_000

const entries = new Map<string, { at: number; value: Promise<unknown> }>()

// cached returns what load gives for key, loading at most once while the
// entry is fresh; a failed load is forgotten so the next card tries again.
// Keys start with "<type>:<id>".
export function cached<T>(key: string, load: () => Promise<T>): Promise<T> {
  const hit = entries.get(key)
  if (hit && Date.now() - hit.at < CACHE_TTL_MS) return hit.value as Promise<T>
  const value = load()
  entries.set(key, { at: Date.now(), value })
  value.catch(() => { if (entries.get(key)?.value === value) entries.delete(key) })
  return value
}

// invalidateEntity forgets what is cached about a record (every view of
// it), or about every record of its type when id is left out.
export function invalidateEntity(type: EntityType, id?: string): void {
  const prefix = id === undefined ? `${type}:` : `${type}:${id}`
  for (const key of [...entries.keys()]) {
    if (id === undefined ? key.startsWith(prefix) : key === prefix || key.startsWith(`${prefix}|`)) entries.delete(key)
  }
}

// saved wraps a save: once it succeeds, the record's card loads afresh.
export function saved(type: EntityType, id?: string) {
  return async <T>(p: Promise<T>): Promise<T> => {
    const result = await p
    invalidateEntity(type, id)
    return result
  }
}

// forgetAll empties the cache (tests).
export function forgetAll(): void {
  entries.clear()
}
