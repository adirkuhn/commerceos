// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AuthContext } from '../../auth/authContextObject'
import { MobileLoginPage } from '../MobileLoginPage'

const challenge = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'
const search = (redirect = 'commerceos://auth') => `?${new URLSearchParams({ challenge, device_name: 'Pixel 8', redirect })}`

function renderPage(s: string, signedIn: boolean, go = vi.fn()) {
  render(
    <AuthContext.Provider value={{ token: signedIn ? 'jwt' : null, user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: signedIn }}>
      <MobileLoginPage search={s} go={go} />
    </AuthContext.Provider>,
  )
  return go
}

beforeEach(() => {
  sessionStorage.clear()
  vi.stubEnv('VITE_LM2_LOGIN_URL', 'https://lm2.example.com/login')
  vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.com/api/v1')
})
afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs() })

describe('MobileLoginPage', () => {
  it('refuses a redirect other than commerceos://auth, and calls nothing', () => {
    vi.stubGlobal('fetch', vi.fn())
    const go = renderPage(search('https://evil.example/steal'), true)

    expect(screen.getByRole('alert')).toHaveTextContent(/not from the CommerceOS app/i)
    expect(screen.queryByRole('button', { name: /connect phone/i })).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
    expect(go).not.toHaveBeenCalled()
  })

  it('a bad request still lets the user go back to the app, never to the website', () => {
    const go = renderPage(search('https://evil.example/steal'), true)

    fireEvent.click(screen.getByRole('button', { name: 'Back to the app' }))

    expect(go).toHaveBeenCalledWith('commerceos://auth?error=cancelled')
  })

  it('cancel hands back to the app, not the website', () => {
    sessionStorage.setItem('commerceos_mobile_login', search())
    const go = renderPage(search(), true)

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(go).toHaveBeenCalledWith('commerceos://auth?error=cancelled')
    expect(go).not.toHaveBeenCalledWith('/')
    expect(sessionStorage.getItem('commerceos_mobile_login')).toBeNull()
  })

  it('not signed in: cancel hands back to the app', () => {
    const go = renderPage(search(), false)

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(go).toHaveBeenCalledWith('commerceos://auth?error=cancelled')
    expect(sessionStorage.getItem('commerceos_mobile_login')).toBeNull()
  })

  it('asks to sign in first and remembers the request for the callback', () => {
    renderPage(search(), false)

    expect(screen.getByText('Sign in to connect Pixel 8.')).toBeInTheDocument()
    expect(sessionStorage.getItem('commerceos_mobile_login')).toBe(search())
  })

  it('signed in: allowing the phone hands the code to commerceos://auth only', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true, status: 201, json: () => Promise.resolve({ data: { code: 'one-time', expires_at: '2030-01-01T00:00:00Z' }, error: null }),
    }))
    const go = renderPage(search(), true)

    fireEvent.click(screen.getByRole('button', { name: 'Connect phone' }))

    await waitFor(() => expect(go).toHaveBeenCalledWith('commerceos://auth?code=one-time'))
    const [url, init] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('https://api.example.com/api/v1/iam/devices/authorizations')
    expect(JSON.parse(init!.body as string)).toEqual({ code_challenge: challenge, device_name: 'Pixel 8' })
  })

  it('shows the API error and stays', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false, status: 422, json: () => Promise.resolve({ data: null, error: { code: 'DEVICE_CHALLENGE_INVALID', message: 'bad' } }),
    }))
    const go = renderPage(search(), true)

    fireEvent.click(screen.getByRole('button', { name: 'Connect phone' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(go).not.toHaveBeenCalled()

    // Giving up after the error goes back to the app too.
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(go).toHaveBeenCalledWith('commerceos://auth?error=cancelled')
  })
})
