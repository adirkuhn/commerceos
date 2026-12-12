// @vitest-environment jsdom
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('../../routeApi')
import * as api from '../../routeApi'
import { RoutePlannerPanel } from '../RoutePlannerPanel'
import { CodedApiError } from '../../../api/codedApiError'

beforeEach(() => { vi.resetAllMocks() })

const state = (connected: boolean, start: string | null = 'Shop 1, 1000 AA Amsterdam, NL') => ({ routing: { connected, start }, error: '', refresh: vi.fn() })

describe('RoutePlannerPanel', () => {
  it('saves a key and reads the status again', async () => {
    vi.mocked(api.setDeliveryRoutingKey).mockResolvedValue(undefined)
    const s = state(false)
    render(<RoutePlannerPanel token="tok" state={s} />)
    expect(screen.getByText(/Not connected/)).toBeTruthy()
    expect(screen.getByText('Routes start and end at Shop 1, 1000 AA Amsterdam, NL.')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Remove key' })).toBeNull()

    fireEvent.change(screen.getByLabelText('OpenRouteService API key'), { target: { value: ' k-1 ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save key' }))

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Key saved.'))
    expect(api.setDeliveryRoutingKey).toHaveBeenCalledWith('tok', 'k-1')
    expect(s.refresh).toHaveBeenCalled()
    expect((screen.getByLabelText('OpenRouteService API key') as HTMLInputElement).value).toBe('')
  })

  it('removes the key', async () => {
    vi.mocked(api.removeDeliveryRoutingKey).mockResolvedValue(undefined)
    render(<RoutePlannerPanel token="tok" state={state(true)} />)
    expect(screen.getByText('OpenRouteService is connected.')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Remove key' }))

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Key removed.'))
  })

  it('says when there is no start address, and shows a refused save', async () => {
    vi.mocked(api.setDeliveryRoutingKey).mockRejectedValue(new CodedApiError('FORBIDDEN', 'no', 403))
    render(<RoutePlannerPanel token="tok" state={state(false, null)} />)
    expect(screen.getByText(/Set the shop's sender address/)).toBeTruthy()

    fireEvent.change(screen.getByLabelText('OpenRouteService API key'), { target: { value: 'k' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save key' }))

    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy())
  })
})
