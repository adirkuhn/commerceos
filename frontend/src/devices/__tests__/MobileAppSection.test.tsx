// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AuthContext } from '../../auth/authContextObject'
import { MobileAppSection } from '../MobileAppSection'

beforeEach(() => {
  vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.com/api/v1')
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 200, json: () => Promise.resolve({ data: { items: [] }, error: null }) }))
})
afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs() })

describe('MobileAppSection', () => {
  it('shows the QR code as a named image and the server address', async () => {
    render(
      <AuthContext.Provider value={{ token: 'jwt', user: { user_id: 'u', tenant_id: 't', role: 'customer_user', exp: 0, iat: 0 }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }}>
        <MobileAppSection />
      </AuthContext.Provider>,
    )
    expect(screen.getByRole('img', { name: 'QR code to connect the CommerceOS app' })).toBeInTheDocument()
    expect(screen.getByTestId('mobile-server-address')).toHaveTextContent('https://api.example.com')
    expect(await screen.findByText('No phones are signed in yet.')).toBeInTheDocument()
  })
})
