// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ConnectDeviceModal } from '../ConnectDeviceModal'

vi.mock('../../../scanner/api', () => ({
  generatePairingCode: vi.fn(),
  getPairingCodeStatus: vi.fn(),
}))

import * as scannerApi from '../../../scanner/api'

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.com/api/v1')
  vi.mocked(scannerApi.generatePairingCode).mockResolvedValue({
    id: 'pairing-1', tenant_id: 'tenant-1', code: '654321', token: 'opaque-abc', status: 'pending',
    expires_at: '', created_at: '',
  })
})
afterEach(() => { vi.unstubAllEnvs() })

describe('ConnectDeviceModal', () => {
  it('opens on the CommerceOS app tab with the connect QR, address and link', () => {
    render(<ConnectDeviceModal token="desktop-token" onClose={() => {}} />)

    expect(screen.getByRole('tab', { name: 'CommerceOS app' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('img', { name: 'QR code to connect the CommerceOS app' })).toBeInTheDocument()
    expect(screen.getByTestId('mobile-server-address')).toHaveTextContent('https://api.example.com')
    const link = screen.getByRole('link', { name: 'Open on this phone' })
    expect(link).toHaveAttribute('href', 'commerceos://connect?server=' + encodeURIComponent('https://api.example.com'))
    // The connect link carries the server only, never a sign-in or pairing token.
    expect(link.getAttribute('href')).not.toContain('desktop-token')
    expect(screen.getByRole('link', { name: /Download the Android app/ })).toBeInTheDocument()
  })

  it('asks for no pairing code until the Web scanner tab is opened', async () => {
    render(<ConnectDeviceModal token="desktop-token" onClose={() => {}} />)
    await Promise.resolve()

    expect(scannerApi.generatePairingCode).not.toHaveBeenCalled()
    expect(screen.queryByRole('img', { name: 'Scan to pair' })).not.toBeInTheDocument()
  })

  it('pairs a web scanner on the Web scanner tab', async () => {
    render(<ConnectDeviceModal token="desktop-token" onClose={() => {}} />)

    await userEvent.click(screen.getByRole('tab', { name: 'Web scanner' }))

    expect(await screen.findByRole('img', { name: 'Scan to pair' })).toBeInTheDocument()
    expect(scannerApi.generatePairingCode).toHaveBeenCalledTimes(1)
    expect(scannerApi.generatePairingCode).toHaveBeenCalledWith('desktop-token')
    expect(screen.queryByRole('img', { name: 'QR code to connect the CommerceOS app' })).not.toBeInTheDocument()

    // Going back and forth keeps the same code instead of asking for a new one.
    await userEvent.click(screen.getByRole('tab', { name: 'CommerceOS app' }))
    await userEvent.click(screen.getByRole('tab', { name: 'Web scanner' }))
    expect(scannerApi.generatePairingCode).toHaveBeenCalledTimes(1)
  })
})
