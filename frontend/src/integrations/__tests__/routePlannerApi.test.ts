import { describe, it, expect, vi, beforeEach } from 'vitest'
import { connectOpenRouteService, testOpenRouteService } from '../api/routePlanner'

function mockFetch(data: unknown) {
  const m = vi.fn().mockResolvedValue({ ok: true, status: 200, json: () => Promise.resolve({ data, error: null }) })
  vi.stubGlobal('fetch', m)
  return m
}

beforeEach(() => vi.restoreAllMocks())

describe('route planner api', () => {
  it('connects with the key', async () => {
    const m = mockFetch({ id: 'c1' })
    await connectOpenRouteService('tok', 'k-1')
    expect(m.mock.calls[0][0]).toMatch(/\/integrations\/openrouteservice\/connect$/)
    expect(m.mock.calls[0][1].method).toBe('POST')
    expect(JSON.parse(m.mock.calls[0][1].body)).toEqual({ api_key: 'k-1' })
  })

  it('tests a connection', async () => {
    const m = mockFetch({ id: 'c1' })
    await testOpenRouteService('tok', 'c1')
    expect(m.mock.calls[0][0]).toMatch(/\/integrations\/openrouteservice\/connections\/c1\/test$/)
  })
})
