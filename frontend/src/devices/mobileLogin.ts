// The /mobile-login page: the phone app opens it in the system browser
// with ?challenge=<PKCE S256 challenge>&device_name=<name>&redirect=commerceos://auth.
// After the user signed in and allowed the phone, the page sends the
// browser to commerceos://auth?code=<one-time code>; when they give up,
// to commerceos://auth?error=cancelled -- back to the app, never to the
// admin website.

export const MOBILE_LOGIN_PATH = '/mobile-login'

// The one place the page ever sends a code: the app's own scheme and path,
// exactly. Anything else is refused, so the page is no open redirect.
export const APP_REDIRECT = 'commerceos://auth'

// APP_CANCELLED hands the browser back to the app when the user gives up:
// the app closes the browser and says the sign-in was cancelled.
export const APP_CANCELLED = `${APP_REDIRECT}?error=cancelled`

const PENDING_KEY = 'commerceos_mobile_login'

export interface MobileLoginRequest {
  challenge: string
  deviceName: string
}

export type ParsedMobileLogin = { ok: true; request: MobileLoginRequest } | { ok: false; reason: 'redirect' | 'challenge' | 'deviceName' }

// base64url of a sha256, without padding: 43 characters.
const CHALLENGE = /^[A-Za-z0-9_-]{43}$/

export function parseMobileLogin(search: string): ParsedMobileLogin {
  const params = new URLSearchParams(search)
  if (params.get('redirect') !== APP_REDIRECT) return { ok: false, reason: 'redirect' }
  const challenge = params.get('challenge') ?? ''
  if (!CHALLENGE.test(challenge)) return { ok: false, reason: 'challenge' }
  const deviceName = (params.get('device_name') ?? '').trim()
  if (deviceName === '' || [...deviceName].length > 100) return { ok: false, reason: 'deviceName' }
  return { ok: true, request: { challenge, deviceName } }
}

// appRedirect is the only URL the page hands a code to.
export function appRedirect(code: string): string {
  return `${APP_REDIRECT}?code=${encodeURIComponent(code)}`
}

// The page's own query, kept across the lm2 sign-in round trip (which
// lands on the normal callback): CallbackPage sends the browser back here.
export function rememberMobileLogin(search: string): void {
  sessionStorage.setItem(PENDING_KEY, search)
}

// takeMobileLoginReturn is where CallbackPage goes after signing in when a
// phone sign-in is waiting, once; null when none is.
export function takeMobileLoginReturn(): string | null {
  const search = sessionStorage.getItem(PENDING_KEY)
  if (search === null) return null
  sessionStorage.removeItem(PENDING_KEY)
  return `${MOBILE_LOGIN_PATH}${search.startsWith('?') ? search : `?${search}`}`
}

export function forgetMobileLogin(): void {
  sessionStorage.removeItem(PENDING_KEY)
}

// mobileServerAddress is the API base URL the app connects to: the admin's
// API URL without its /api/v1, resolved against the page when relative.
export function mobileServerAddress(apiBaseUrl: string, pageOrigin: string): string {
  const url = new URL(apiBaseUrl || '/', pageOrigin)
  const path = url.pathname.replace(/\/+$/, '').replace(/\/api\/v1$/, '')
  return `${url.origin}${path}`
}

// connectLink is what the QR code and the link on the Mobile app page hold.
export function connectLink(server: string): string {
  return `commerceos://connect?server=${encodeURIComponent(server)}`
}
