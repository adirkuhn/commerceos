// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { SetupChecklist } from '../types'

vi.unmock('../useSetupChecklist')

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: { user_id: 'u', role: auth.role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../api', () => ({
  getSetupChecklist: vi.fn(),
  dismissSetupChecklist: vi.fn(),
  restoreSetupChecklist: vi.fn(),
  keepSetupModules: vi.fn(),
}))

vi.mock('../../settings/api', () => ({ updateTenantSettings: vi.fn() }))

import * as api from '../api'
import * as settingsApi from '../../settings/api'
import { SetupChecklistToday } from '../SetupChecklistToday'
import { SetupChecklistSection } from '../SetupChecklistSection'

function checklist(over: Partial<SetupChecklist> = {}): SetupChecklist {
  return {
    items: [
      { step: 'company', status: 'todo', missing: ['address', 'kvk_number'] },
      { step: 'timezone', status: 'todo', missing: [] },
      { step: 'modules', status: 'todo', missing: [] },
      { step: 'email', status: 'attention', missing: [] },
      { step: 'layout', status: 'done', missing: ['logo'] },
      { step: 'bank', status: 'todo', missing: ['transactions'] },
      { step: 'payment_methods', status: 'attention', missing: ['unmapped'] },
    ],
    done: 1, total: 7, complete: false, dismissed_at: null,
    ...over,
  }
}

function row(step: string): HTMLElement {
  const li = document.querySelector(`li[data-step="${step}"]`)
  if (!li) throw new Error(`no ${step} row`)
  return li as HTMLElement
}

function renderToday() {
  return render(<MemoryRouter><SetupChecklistToday /></MemoryRouter>)
}

beforeEach(() => {
  auth.role = 'customer_owner'
  vi.mocked(api.getSetupChecklist).mockResolvedValue(checklist())
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue(
    { timeZone: 'Europe/Lisbon' } as Intl.ResolvedDateTimeFormatOptions)
})

afterEach(() => { vi.restoreAllMocks() })

describe('set-up checklist on Today', () => {
  it('shows each step with what it lacks, a progress count and where to set it up', async () => {
    renderToday()
    expect(await screen.findByRole('heading', { name: 'Set up your shop' })).toBeInTheDocument()
    expect(screen.getAllByText('1 of 7 done').length).toBeGreaterThan(0)
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '1')

    expect(within(row('company')).getByText('Address incomplete · KVK number missing')).toBeInTheDocument()
    expect(within(row('company')).getByRole('link', { name: 'Set up' })).toHaveAttribute('href', '/settings/company')
    expect(within(row('email')).getByText('The connection fails to send. Check its settings.')).toBeInTheDocument()
    expect(within(row('email')).getByRole('link', { name: 'Set up' })).toHaveAttribute('href', '/integrations')
    expect(within(row('layout')).getByText('No logo yet')).toBeInTheDocument()
    expect(within(row('layout')).getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/settings/layouts')
    expect(within(row('bank')).getByText('No statements or connection yet')).toBeInTheDocument()
    expect(row('layout')).toHaveAttribute('data-status', 'done')
    expect(within(row('payment_methods')).getByText('Payment methods used in the last 30 days have no place for their money.')).toBeInTheDocument()
    expect(within(row('payment_methods')).getByRole('link', { name: 'Set up' })).toHaveAttribute('href', '/settings/payment-methods')
  })

  it('takes the browser timezone in one click', async () => {
    vi.mocked(settingsApi.updateTenantSettings).mockResolvedValue({} as never)
    renderToday()
    await userEvent.click(await screen.findByRole('button', { name: 'Use Europe/Lisbon' }))
    expect(settingsApi.updateTenantSettings).toHaveBeenCalledWith('test-token', { timezone: 'Europe/Lisbon' })
    await waitFor(() => expect(api.getSetupChecklist).toHaveBeenCalledTimes(2))
    expect(within(row('timezone')).getByRole('link', { name: 'Choose another' })).toHaveAttribute('href', '/settings/localization')
  })

  it('keeps the modules as they are', async () => {
    const after = checklist({ done: 2 })
    after.items[2] = { step: 'modules', status: 'done', missing: [] }
    vi.mocked(api.keepSetupModules).mockResolvedValue(after)
    renderToday()
    await userEvent.click(await screen.findByRole('button', { name: 'Keep as they are' }))
    expect(api.keepSetupModules).toHaveBeenCalledWith('test-token')
    await waitFor(() => expect(row('modules')).toHaveAttribute('data-status', 'done'))
  })

  it('hides for the whole shop', async () => {
    vi.mocked(api.dismissSetupChecklist).mockResolvedValue(checklist({ dismissed_at: '2026-12-05T09:00:00Z' }))
    renderToday()
    await userEvent.click(await screen.findByRole('button', { name: 'Hide' }))
    expect(api.dismissSetupChecklist).toHaveBeenCalledWith('test-token')
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Set up your shop' })).not.toBeInTheDocument())
  })

  it('is gone once everything is done, and never loads for staff', async () => {
    vi.mocked(api.getSetupChecklist).mockResolvedValue(checklist({ done: 6, complete: true }))
    const { unmount } = renderToday()
    await waitFor(() => expect(api.getSetupChecklist).toHaveBeenCalled())
    expect(screen.queryByRole('heading', { name: 'Set up your shop' })).not.toBeInTheDocument()
    unmount()

    vi.mocked(api.getSetupChecklist).mockClear()
    auth.role = 'customer_user'
    renderToday()
    expect(api.getSetupChecklist).not.toHaveBeenCalled()
  })

  // #118: established shops hid the checklist long ago; a new gateway code
  // must still be told.
  it('tells of an unmapped payment method once the checklist is hidden or complete', async () => {
    vi.mocked(api.getSetupChecklist).mockResolvedValue(checklist({ dismissed_at: '2026-12-05T09:00:00Z' }))
    const { unmount } = renderToday()
    const notice = await screen.findByRole('status')
    expect(notice).toHaveTextContent('A payment method used in the last 30 days has no place for its money')
    expect(within(notice).getByRole('link', { name: 'Set up payment methods' })).toHaveAttribute('href', '/settings/payment-methods')
    expect(screen.queryByRole('heading', { name: 'Set up your shop' })).not.toBeInTheDocument()
    unmount()

    vi.mocked(api.getSetupChecklist).mockResolvedValue(checklist({ complete: true }))
    const second = renderToday()
    expect(await screen.findByRole('link', { name: 'Set up payment methods' })).toBeInTheDocument()
    second.unmount()

    const mapped = checklist({ dismissed_at: '2026-12-05T09:00:00Z' })
    mapped.items[6] = { step: 'payment_methods', status: 'done', missing: [] }
    vi.mocked(api.getSetupChecklist).mockResolvedValue(mapped)
    renderToday()
    await waitFor(() => expect(api.getSetupChecklist).toHaveBeenCalledTimes(3))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('shows the unmapped method only in the checklist while it shows', async () => {
    renderToday()
    await screen.findByRole('heading', { name: 'Set up your shop' })
    expect(screen.queryByRole('link', { name: 'Set up payment methods' })).not.toBeInTheDocument()
  })

  it('shows an error when a change fails', async () => {
    vi.mocked(api.keepSetupModules).mockRejectedValue(new Error('boom'))
    renderToday()
    await userEvent.click(await screen.findByRole('button', { name: 'Keep as they are' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
  })
})

describe('set-up checklist in Settings', () => {
  it('stays reachable once hidden, and brings it back to Today', async () => {
    vi.mocked(api.getSetupChecklist).mockResolvedValue(checklist({ dismissed_at: '2026-12-05T09:00:00Z' }))
    vi.mocked(api.restoreSetupChecklist).mockResolvedValue(checklist())
    render(<MemoryRouter><SetupChecklistSection /></MemoryRouter>)
    expect(await screen.findByRole('heading', { name: 'Set up your shop' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Hide' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show on Today again' }))
    expect(api.restoreSetupChecklist).toHaveBeenCalledWith('test-token')
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Show on Today again' })).not.toBeInTheDocument())
  })

  it('tells staff it is for owners and admins', () => {
    auth.role = 'customer_user'
    render(<MemoryRouter><SetupChecklistSection /></MemoryRouter>)
    expect(screen.getByText('Only owners and admins set the shop up.')).toBeInTheDocument()
    expect(api.getSetupChecklist).not.toHaveBeenCalled()
  })
})
