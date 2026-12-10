// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chart } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../api', () => ({ getChart: vi.fn(), confirmChart: vi.fn(), resetChart: vi.fn() }))

import * as api from '../api'
import { ChartHeldBanner } from '../ChartHeldBanner'
import { ChartResetPanel } from '../ChartResetPanel'

const held: Chart = { setup: { scheme: '', set_up_at: '2026-12-01T10:00:00Z', confirmed: false, reset_blocked_by: [] }, schemes: [] }
const started: Chart = { setup: { ...held.setup!, confirmed: true }, schemes: [] }

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
})

describe('ChartHeldBanner', () => {
  it('asks to check the uses, then starts bookkeeping', async () => {
    vi.mocked(api.getChart).mockResolvedValue(held)
    vi.mocked(api.confirmChart).mockResolvedValue(undefined)
    const onStarted = vi.fn()
    render(<MemoryRouter><ChartHeldBanner onStarted={onStarted} /></MemoryRouter>)

    expect(await screen.findByText('Bookkeeping has not started yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Check account uses' })).toHaveAttribute('href', '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Start bookkeeping' }))

    await waitFor(() => expect(api.confirmChart).toHaveBeenCalledWith('t'))
    expect(onStarted).toHaveBeenCalled()
    expect(screen.queryByText('Bookkeeping has not started yet')).not.toBeInTheDocument()
  })

  it('shows nothing once bookkeeping started', async () => {
    vi.mocked(api.getChart).mockResolvedValue(started)
    const { container } = render(<MemoryRouter><ChartHeldBanner /></MemoryRouter>)
    await waitFor(() => expect(api.getChart).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('tells others an owner or admin starts it', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.getChart).mockResolvedValue(held)
    render(<MemoryRouter><ChartHeldBanner hideLink /></MemoryRouter>)
    expect(await screen.findByText(/An owner or admin starts it/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start bookkeeping' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('keeps the banner and says why when starting fails', async () => {
    vi.mocked(api.getChart).mockResolvedValue(held)
    vi.mocked(api.confirmChart).mockRejectedValue(new Error('nope'))
    render(<MemoryRouter><ChartHeldBanner /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Start bookkeeping' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByText('Bookkeeping has not started yet')).toBeInTheDocument()
  })
})

describe('ChartResetPanel', () => {
  it('resets only after the word is typed', async () => {
    vi.mocked(api.resetChart).mockResolvedValue(undefined)
    const onReset = vi.fn()
    render(<ChartResetPanel blockers={[]} onReset={onReset} />)

    await userEvent.click(screen.getByRole('button', { name: 'Reset chart of accounts…' }))
    const dialog = await screen.findByRole('alertdialog')
    const go = screen.getByRole('button', { name: 'Reset chart' })
    expect(go).toBeDisabled()
    await userEvent.type(screen.getByRole('textbox', { name: /Type reset/ }), 'reset')
    expect(go).toBeEnabled()
    await userEvent.click(go)

    await waitFor(() => expect(api.resetChart).toHaveBeenCalledWith('t'))
    expect(onReset).toHaveBeenCalled()
    expect(dialog).not.toBeInTheDocument()
  })

  it('names what blocks a reset and offers none', () => {
    render(<ChartResetPanel blockers={['own_entries', 'vat_filed']} onReset={vi.fn()} />)
    expect(screen.getByText(/entries made by hand/)).toBeInTheDocument()
    expect(screen.getByText(/A VAT return was filed/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Reset chart of accounts…' })).not.toBeInTheDocument()
  })

  it('shows the reason a reset failed', async () => {
    vi.mocked(api.resetChart).mockRejectedValue(new Error('nope'))
    const onReset = vi.fn()
    render(<ChartResetPanel blockers={[]} onReset={onReset} />)
    await userEvent.click(screen.getByRole('button', { name: 'Reset chart of accounts…' }))
    await userEvent.type(screen.getByRole('textbox', { name: /Type reset/ }), 'reset')
    await userEvent.click(screen.getByRole('button', { name: 'Reset chart' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(onReset).not.toHaveBeenCalled()
  })
})
