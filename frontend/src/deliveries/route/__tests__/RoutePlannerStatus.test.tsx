// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi } from 'vitest'
import { RoutePlannerStatus } from '../RoutePlannerStatus'

const state = (connected: boolean, start: string | null = 'Shop 1, 1000 AA Amsterdam, NL', error = '') => ({ routing: { connected, start }, error, refresh: vi.fn() })

function renderStatus(s: ReturnType<typeof state>, canManage = true) {
  return render(<MemoryRouter><RoutePlannerStatus state={s} canManage={canManage} /></MemoryRouter>)
}

describe('RoutePlannerStatus', () => {
  it('says the planner is connected and where routes start', () => {
    renderStatus(state(true))
    expect(screen.getByTestId('route-planner-status')).toHaveTextContent(/Route planner:\s*Connected/)
    expect(screen.getByText('Routes start and end at Shop 1, 1000 AA Amsterdam, NL.')).toBeInTheDocument()
  })

  it('links an owner or admin to the Integrations page', () => {
    renderStatus(state(false))
    expect(screen.getByTestId('route-planner-status')).toHaveTextContent(/Route planner:\s*Not connected/)
    expect(screen.getByRole('link', { name: 'Set up on the Integrations page' })).toHaveAttribute('href', '/integrations')
  })

  it('has no link for other roles', () => {
    renderStatus(state(false), false)
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('says when there is no start address, and shows a failed read', () => {
    renderStatus(state(true, null, 'down'))
    expect(screen.getByText(/Set the shop's sender address/)).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('down')
  })
})
