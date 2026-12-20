// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useCompanyMembers } from '../useCompanyMembers'

const member = { membership_id: 'm1', user_id: 'u1', email: 'a@example.com', first_name: 'A', last_name: 'B', role: 'customer_user', status: 'active', last_login_at: null }

// lm2 answers the member calls; CommerceOS the phone revoke.
function stub(lm2Fails: boolean) {
  const calls: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const u = new URL(url)
    calls.push(`${method} ${u.host}${u.pathname}`)
    if (u.host === 'lm2.example.com') {
      if (method === 'GET') return { ok: true, status: 200, json: () => Promise.resolve({ data: { items: [member], total: 1 } }) }
      if (lm2Fails) return { ok: false, status: 500, json: () => Promise.resolve({ message: 'lm2 down' }) }
      return { ok: true, status: 200, json: () => Promise.resolve({ data: null }) }
    }
    return { ok: true, status: 200, json: () => Promise.resolve({ data: { revoked: 1 }, error: null }) }
  }))
  return calls
}

beforeEach(() => {
  vi.stubEnv('VITE_LM2_LOGIN_URL', 'https://lm2.example.com/login')
  vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.com/api/v1')
})
afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs() })

const revoke = 'DELETE api.example.com/api/v1/iam/users/u1/devices'

describe('useCompanyMembers signs a changed user\'s phones out', () => {
  it.each([
    ['a role change', (h: ReturnType<typeof useCompanyMembers>) => h.updateRole('m1', 'customer_owner')],
    ['a removal', (h: ReturnType<typeof useCompanyMembers>) => h.remove('m1')],
  ])('after lm2 confirmed %s', async (_, act_) => {
    const calls = stub(false)
    const { result } = renderHook(() => useCompanyMembers('jwt'))
    await waitFor(() => expect(result.current.members).toHaveLength(1))

    await act(() => act_(result.current))

    expect(calls).toContain(revoke)
  })

  it.each([
    ['a role change', (h: ReturnType<typeof useCompanyMembers>) => h.updateRole('m1', 'customer_owner')],
    ['a removal', (h: ReturnType<typeof useCompanyMembers>) => h.remove('m1')],
  ])('not when lm2 refused %s', async (_, act_) => {
    const calls = stub(true)
    const { result } = renderHook(() => useCompanyMembers('jwt'))
    await waitFor(() => expect(result.current.members).toHaveLength(1))

    await act(async () => { await expect(act_(result.current)).rejects.toThrow() })

    expect(calls).not.toContain(revoke)
  })
})
