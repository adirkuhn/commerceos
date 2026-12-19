// @vitest-environment jsdom
import { act, render, renderHook, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clearRulesCache, useCanWrite } from '../useCanWrite'
import { CodedApiError } from '../../api/codedApiError'
import { ErrorToasts } from '../../components/common/errorToast'

// Runs against the real iam client and the server's real response shape
// (only fetch is stubbed), so a wrong endpoint or envelope can't hide
// behind a mocked api module (#207).

const auth = vi.hoisted(() => ({ role: 'customer_user' as string }))
vi.mock('../AuthContext', () => ({
  useAuth: () => ({
    token: 'test-token', user: { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 },
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

function respond(status: number, body: unknown) {
  const fetchMock = vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve(body) })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

beforeEach(() => {
  clearRulesCache()
  auth.role = 'customer_user'
})
afterEach(() => { vi.unstubAllGlobals() })

describe('useCanWrite', () => {
  it('reads the signed-in user\'s own rules from /iam/me/permissions', async () => {
    const fetchMock = respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })

    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))

    await waitFor(() => expect(result.current).toBe(true))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toMatch(/\/iam\/me\/permissions$/)
    expect(init.headers.Authorization).toBe('Bearer test-token')
  })

  it('hides an action whose rule the user does not hold', async () => {
    respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })

    const { result } = renderHook(() => useCanWrite('contacts.customers.merge'))

    await waitFor(() => expect(fetch).toHaveBeenCalled())
    await act(async () => { await Promise.resolve() })
    expect(result.current).toBe(false)
  })

  it('offers an action needing several rules only when the user holds them all', async () => {
    respond(200, { data: { permissions: ['oms.invoices.create'] }, error: null })

    const { result } = renderHook(() => ({
      both: useCanWrite(['oms.invoices.create', 'oms.invoices.update']),
      one: useCanWrite(['oms.invoices.create']),
    }))

    await waitFor(() => expect(result.current.one).toBe(true))
    expect(result.current.both).toBe(false)
  })

  it('offers every action to owners and admins without asking', () => {
    auth.role = 'customer_admin'
    const fetchMock = respond(200, { data: { permissions: [] }, error: null })

    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))

    expect(result.current).toBe(true)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('shows an error other than 403 and keeps the action hidden', async () => {
    respond(500, { data: null, error: { code: 'TEST_RULES_DOWN', message: 'rules unavailable' } })

    render(<ErrorToasts />)
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))

    expect(await screen.findByRole('alert')).toHaveTextContent('rules unavailable')
    expect(result.current).toBe(false)
  })

  it('keeps a 403 quiet and the action hidden', async () => {
    respond(403, { data: null, error: { code: 'FORBIDDEN', message: 'insufficient role' } })

    render(<ErrorToasts />)
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))

    await waitFor(() => expect(fetch).toHaveBeenCalled())
    await act(async () => { await Promise.resolve(); await Promise.resolve() })
    expect(screen.queryByRole('alert')).toBeNull()
    expect(result.current).toBe(false)
  })

  // #224: a rule granted (or taken away) while the user is signed in
  // shows without a reload.
  it('reads the rules again when the window gets focus back', async () => {
    const fetchMock = respond(200, { data: { permissions: [] }, error: null })
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(result.current).toBe(false)

    respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })
    act(() => { window.dispatchEvent(new Event('focus')) })

    await waitFor(() => expect(result.current).toBe(true))
  })

  it('reads the rules again after the server refuses a write with READ_ONLY_ROLE', async () => {
    respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))
    await waitFor(() => expect(result.current).toBe(true))

    const fetchMock = respond(200, { data: { permissions: [] }, error: null })
    act(() => { CodedApiError.fromEnvelope({ code: 'READ_ONLY_ROLE', message: 'read only' }, 403) })

    await waitFor(() => expect(result.current).toBe(false))
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  // #232: a failed read leaves no cache entry; focus and a refusal must
  // still read again, or the hidden actions never come back.
  it('reads the rules again on focus after a failed read', async () => {
    respond(500, { data: null, error: { code: 'TEST_RULES_DOWN', message: 'rules unavailable' } })
    render(<ErrorToasts />)
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))
    await screen.findByRole('alert')
    expect(result.current).toBe(false)

    const fetchMock = respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })
    act(() => { window.dispatchEvent(new Event('focus')) })

    await waitFor(() => expect(result.current).toBe(true))
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('reads the rules again after a READ_ONLY_ROLE refusal that follows a failed read', async () => {
    respond(500, { data: null, error: { code: 'TEST_RULES_DOWN', message: 'rules unavailable' } })
    render(<ErrorToasts />)
    const { result } = renderHook(() => useCanWrite('contacts.customers.create'))
    await screen.findByRole('alert')

    const fetchMock = respond(200, { data: { permissions: ['contacts.customers.create'] }, error: null })
    act(() => { CodedApiError.fromEnvelope({ code: 'READ_ONLY_ROLE', message: 'read only' }, 403) })

    await waitFor(() => expect(result.current).toBe(true))
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('after a failed read still asks at most once per 2 s', async () => {
    respond(500, { data: null, error: { code: 'TEST_RULES_DOWN', message: 'rules unavailable' } })
    render(<ErrorToasts />)
    renderHook(() => useCanWrite('contacts.customers.create'))
    await screen.findByRole('alert')

    const fetchMock = respond(500, { data: null, error: { code: 'TEST_RULES_DOWN', message: 'rules unavailable' } })
    act(() => {
      window.dispatchEvent(new Event('focus'))
      window.dispatchEvent(new Event('focus'))
    })
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    await act(async () => { await Promise.resolve(); await Promise.resolve() })
    act(() => { window.dispatchEvent(new Event('focus')) })
    await act(async () => { await Promise.resolve(); await Promise.resolve() })

    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('does not ask on focus for owners and admins', async () => {
    auth.role = 'customer_admin'
    const fetchMock = respond(200, { data: { permissions: [] }, error: null })
    renderHook(() => useCanWrite('contacts.customers.create'))

    act(() => { window.dispatchEvent(new Event('focus')) })
    await act(async () => { await Promise.resolve() })

    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('reads them once for many actions on a focus', async () => {
    respond(200, { data: { permissions: [] }, error: null })
    renderHook(() => [useCanWrite('a.b.create'), useCanWrite('a.b.delete'), useCanWrite('a.c.create')])
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1))

    const fetchMock = respond(200, { data: { permissions: [] }, error: null })
    act(() => { window.dispatchEvent(new Event('focus')) })
    await act(async () => { await Promise.resolve() })

    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
