import { expect, vi } from 'vitest'
import { actionRoutes, type Action } from '../auth/actionRules'

// For the action tests of #222: stubs fetch with the server's envelope
// ({ data, error: null }, data from answer) and records every write the
// code under test sends, as "METHOD /api/v1/path". Undo with
// vi.unstubAllGlobals().
export function recordWrites(answer: (method: string, path: string) => unknown): string[] {
  const writes: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const method = (init?.method ?? 'GET').toUpperCase()
    const path = new URL(url, 'http://localhost').pathname
    if (method !== 'GET' && method !== 'HEAD') writes.push(`${method} ${path}`)
    const body = { data: answer(method, path) ?? null, error: null }
    return { ok: true, status: 200, json: () => Promise.resolve(body), text: () => Promise.resolve(JSON.stringify(body)) }
  }))
  return writes
}

// Whether a write ("POST /api/v1/x/abc/y") is the route ("POST /api/v1/x/:id/y").
function isRoute(route: string, write: string): boolean {
  const [method, path] = route.split(' ')
  const pattern = path.split('/').map(s => (s.startsWith(':') ? '[^/]+' : s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))).join('/')
  return new RegExp(`^${method} (?:.*)?${pattern}$`).test(write)
}

// Every write the action made is one of its routes in actionRules.json --
// the routes the backend checks its button's rules cover.
export function expectWritesCoveredBy(action: Action, writes: string[]): void {
  expect(writes.length, `${action} made no write`).toBeGreaterThan(0)
  const routes = actionRoutes(action)
  const missing = writes.filter(w => !routes.some(r => isRoute(r, w)))
  expect(missing, `${action} calls routes missing from src/auth/actionRules.json`).toEqual([])
}
