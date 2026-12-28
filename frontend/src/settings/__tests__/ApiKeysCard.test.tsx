// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ApiKey } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: 'customer_owner', user_id: 'u-1' } }) }))

import { ApiKeysCard } from '../ApiKeysCard'

afterEach(() => { vi.unstubAllGlobals() })

const woo: ApiKey = { id: 'k-1', name: 'Woo', description: '', created_at: '2026-12-01T10:00:00Z', revoked_at: null, sales_channel_id: null, kind: 'storefront' }

// #344: a server key is the one the contact API takes.
describe('ApiKeysCard', () => {
  it('creates a server key and shows each key\'s kind', async () => {
    const writes: { path: string, body: unknown }[] = []
    vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
      const path = new URL(input, 'http://localhost').pathname
      let data: unknown = path.endsWith('/sales-channels') ? [] : { items: [woo] }
      if (init?.method === 'POST') {
        writes.push({ path, body: JSON.parse(String(init.body)) })
        data = { ...woo, id: 'k-2', name: 'Shop server', kind: 'server', key: 'secret-123' }
      }
      const body = { data, error: null }
      return { ok: true, status: 200, json: async () => body, text: async () => JSON.stringify(body) }
    }))
    render(<ApiKeysCard />)
    expect(await screen.findByText('Woo')).toBeInTheDocument()
    expect(screen.getAllByText('Storefront').length).toBeGreaterThan(0)

    await userEvent.type(screen.getByLabelText('Name'), 'Shop server')
    await userEvent.selectOptions(screen.getByLabelText('Kind'), 'server')
    expect(screen.getByText(/only key the contact API takes/)).toBeInTheDocument()
    await userEvent.click(screen.getByText('Create key'))

    expect(await screen.findByText('secret-123')).toBeInTheDocument()
    expect(writes).toEqual([{ path: '/api/v1/settings/api-keys', body: expect.objectContaining({ name: 'Shop server', kind: 'server' }) }])
    expect(screen.getByRole('row', { name: /Shop server/ })).toHaveTextContent('Server')
  })
})
