// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { acceptConfirm } from '../../test/confirm'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PhonesList } from '../PhonesList'
import { shortUserId } from '../../packing/lockDisplay'

const devices = [
  { id: 'd1', user_id: 'u1', name: 'Pixel 8', created_at: '2030-01-01T00:00:00Z', last_seen_at: null, revoked_at: null },
  { id: 'd2', user_id: 'u2', name: 'Old phone', created_at: '2030-01-01T00:00:00Z', last_seen_at: null, revoked_at: '2030-01-02T00:00:00Z' },
]

function stubApi() {
  const calls: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push(`${init?.method ?? 'GET'} ${new URL(url).pathname}${new URL(url).search}`)
    const data = (init?.method ?? 'GET') === 'GET' ? { items: devices } : null
    return { ok: true, status: 200, json: () => Promise.resolve({ data, error: null }) }
  }))
  return calls
}

beforeEach(() => vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.com/api/v1'))
afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs() })

describe('PhonesList', () => {
  it('lists my phones and revokes one after confirming', async () => {
    const calls = stubApi()
    render(<PhonesList token="jwt" all={false} />)

    expect(await screen.findByText('Pixel 8')).toBeInTheDocument()
    expect(calls[0]).toBe('GET /api/v1/iam/devices')
    expect(screen.queryByRole('button', { name: 'Revoke Old phone' })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Revoke Pixel 8' }))
    await acceptConfirm()

    await waitFor(() => expect(calls).toContain('DELETE /api/v1/iam/devices/d1'))
  })

  it('asks for every phone of the shop and names the user', async () => {
    const calls = stubApi()
    render(<PhonesList token="jwt" all userName={id => (id === 'u1' ? 'Ann' : id)} />)

    expect(await screen.findByText(/Ann ·/)).toBeInTheDocument()
    expect(calls[0]).toBe('GET /api/v1/iam/devices?all=true')
  })

  // A super admin's phone is the shop owner's, under a user who is not a
  // shop member: the list says so instead of a blank or bare id.
  it('shows a phone of a user who is not a member as an unknown user', async () => {
    stubApi()
    render(<PhonesList token="jwt" all userName={id => (id === 'u1' ? 'Ann' : shortUserId(id))} />)

    expect(await screen.findByText(/Ann ·/)).toBeInTheDocument()
    expect(screen.getByText(/Unknown user \(u2\) ·/)).toBeInTheDocument()
  })

  it('an empty name is an unknown user too', async () => {
    stubApi()
    render(<PhonesList token="jwt" all userName={() => ''} />)

    expect(await screen.findByText(/Unknown user \(u1\) ·/)).toBeInTheDocument()
  })
})
