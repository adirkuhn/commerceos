// @vitest-environment jsdom
import { render } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AuthContext } from '../../auth/authContextObject'
import { CallbackPage } from '../../auth/CallbackPage'
import { rememberMobileLogin } from '../mobileLogin'

const jwt = 'h.eyJ1c2VyX2lkIjoidSJ9.s'
let replace: ReturnType<typeof vi.fn>

beforeEach(() => {
  sessionStorage.clear()
  replace = vi.fn()
  vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
  delete (window as unknown as { location: unknown }).location
  // @ts-expect-error -- test-only stub to see where the callback goes
  window.location = { search: `?token=${jwt}&refresh_token=r`, replace }
})
afterEach(() => vi.restoreAllMocks())

function renderCallback() {
  render(
    <AuthContext.Provider value={{ token: null, user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: false }}>
      <CallbackPage />
    </AuthContext.Provider>,
  )
}

describe('CallbackPage after a phone sign-in', () => {
  it('goes back to /mobile-login when a phone is waiting', () => {
    rememberMobileLogin('?challenge=c&device_name=P&redirect=commerceos%3A%2F%2Fauth')
    renderCallback()
    expect(replace).toHaveBeenCalledWith('/mobile-login?challenge=c&device_name=P&redirect=commerceos%3A%2F%2Fauth')
  })

  it('goes home otherwise', () => {
    renderCallback()
    expect(replace).toHaveBeenCalledWith('/')
  })
})
