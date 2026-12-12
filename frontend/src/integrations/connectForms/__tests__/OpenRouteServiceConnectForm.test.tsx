// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('../../api', () => ({ connectOpenRouteService: vi.fn() }))
import * as api from '../../api'
import { OpenRouteServiceConnectForm } from '../OpenRouteServiceConnectForm'
import { CodedApiError } from '../../../api/codedApiError'

beforeEach(() => vi.resetAllMocks())

describe('OpenRouteServiceConnectForm', () => {
  it('connects with the key, then reloads and closes', async () => {
    vi.mocked(api.connectOpenRouteService).mockResolvedValue({} as never)
    const onConnected = vi.fn()
    const onDone = vi.fn()
    render(<OpenRouteServiceConnectForm token="tok" onConnected={onConnected} onDone={onDone} />)

    await userEvent.type(screen.getByLabelText('API key'), ' ors-key ')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))

    await waitFor(() => expect(onConnected).toHaveBeenCalled())
    expect(api.connectOpenRouteService).toHaveBeenCalledWith('tok', 'ors-key')
    expect(onDone).toHaveBeenCalled()
  })

  it('shows a refused key and stays open', async () => {
    vi.mocked(api.connectOpenRouteService).mockRejectedValue(new CodedApiError('OPENROUTESERVICE_KEY_INVALID', 'refused'))
    const onDone = vi.fn()
    render(<OpenRouteServiceConnectForm token="tok" onConnected={vi.fn()} onDone={onDone} />)

    await userEvent.type(screen.getByLabelText('API key'), 'bad')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))

    expect(await screen.findByText(/OpenRouteService refused the key/)).toBeInTheDocument()
    expect(onDone).not.toHaveBeenCalled()
  })
})
