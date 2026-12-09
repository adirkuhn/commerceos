// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.unmock('../TimezoneBanner')

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: { user_id: 'u', role: auth.role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(), updateTenantSettings: vi.fn() }))

import * as settingsApi from '../../settings/api'
import { TimezoneBanner } from '../TimezoneBanner'
import { notifySetupChanged } from '../events'

const banner = /no timezone yet/

beforeEach(() => {
  auth.role = 'customer_owner'
  vi.mocked(settingsApi.getTenantSettings).mockResolvedValue({ timezone: '' } as never)
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue(
    { timeZone: 'Europe/Lisbon' } as Intl.ResolvedDateTimeFormatOptions)
})

afterEach(() => { vi.restoreAllMocks() })

function renderBanner() {
  return render(<MemoryRouter><TimezoneBanner /></MemoryRouter>)
}

describe('timezone banner', () => {
  it('warns the owner while the shop has no timezone, and takes the browser zone in one click', async () => {
    vi.mocked(settingsApi.updateTenantSettings).mockResolvedValue({ timezone: 'Europe/Lisbon' } as never)
    renderBanner()
    expect(await screen.findByText(banner)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Choose another' })).toHaveAttribute('href', '/settings/localization')
    await userEvent.click(screen.getByRole('button', { name: 'Use Europe/Lisbon' }))
    expect(settingsApi.updateTenantSettings).toHaveBeenCalledWith('test-token', { timezone: 'Europe/Lisbon' })
    await waitFor(() => expect(screen.queryByText(banner)).not.toBeInTheDocument())
  })

  it('stays away once a timezone is set, also when it is set elsewhere', async () => {
    renderBanner()
    expect(await screen.findByText(banner)).toBeInTheDocument()
    vi.mocked(settingsApi.getTenantSettings).mockResolvedValue({ timezone: 'Europe/Amsterdam' } as never)
    notifySetupChanged()
    await waitFor(() => expect(screen.queryByText(banner)).not.toBeInTheDocument())
  })

  it('is only for the owner', async () => {
    auth.role = 'customer_admin'
    renderBanner()
    await new Promise(r => setTimeout(r, 0))
    expect(settingsApi.getTenantSettings).not.toHaveBeenCalled()
    expect(screen.queryByText(banner)).not.toBeInTheDocument()
  })
})
