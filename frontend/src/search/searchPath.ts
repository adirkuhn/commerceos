// The all-results page for a query, optionally filtered to one kind.
export const SEARCH_PATH = '/search'

export function searchPath(query: string, kind?: string): string {
  const params = new URLSearchParams({ q: query })
  if (kind) params.set('type', kind)
  return `${SEARCH_PATH}?${params}`
}
