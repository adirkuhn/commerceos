// @vitest-environment jsdom
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../../api/codedApiError'
import { ErrorToasts, showApiError } from '../errorToast'

describe('ErrorToasts', () => {
  afterEach(() => { vi.useRealTimers() })

  it('shows what the API said when a request fails', () => {
    render(<ErrorToasts />)
    act(() => showApiError(new CodedApiError('AI_CONNECTION_NOT_FOUND', 'not found')))
    expect(screen.getByRole('alert')).toHaveTextContent('AI connection not found.')
  })

  it('falls back to a plain message for an error without text', () => {
    render(<ErrorToasts />)
    act(() => showApiError(undefined))
    expect(screen.getByRole('alert')).toHaveTextContent('Could not load this. Try again in a moment.')
  })

  it('says nothing about a module the shop turned off', () => {
    render(<ErrorToasts />)
    act(() => showApiError(new CodedApiError('MODULE_OFF', 'off')))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('shows the same message once, and can be dismissed', async () => {
    render(<ErrorToasts />)
    act(() => { showApiError(new Error('Network down')); showApiError(new Error('Network down')) })
    expect(screen.getAllByRole('alert')).toHaveLength(1)
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('goes away by itself', () => {
    vi.useFakeTimers()
    render(<ErrorToasts />)
    act(() => showApiError(new Error('Network down')))
    act(() => { vi.advanceTimersByTime(10_000) })
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
