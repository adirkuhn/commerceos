// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { APP_CANCELLED, appRedirect, connectLink, mobileServerAddress, parseMobileLogin, rememberMobileLogin, takeMobileLoginReturn } from '../mobileLogin'

const challenge = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'
const q = (p: Record<string, string>) => `?${new URLSearchParams(p).toString()}`

describe('parseMobileLogin', () => {
  it('accepts the app request', () => {
    expect(parseMobileLogin(q({ challenge, device_name: ' Pixel 8 ', redirect: 'commerceos://auth' })))
      .toEqual({ ok: true, request: { challenge, deviceName: 'Pixel 8' } })
  })

  it.each([
    'https://evil.example/auth',
    'commerceos://auth/',
    'commerceos://auth?x=1',
    'commerceos://connect',
    'COMMERCEOS://auth',
    'javascript:alert(1)',
    '//evil.example',
    '',
  ])('refuses the redirect %j', redirect => {
    expect(parseMobileLogin(q({ challenge, device_name: 'Pixel', redirect }))).toEqual({ ok: false, reason: 'redirect' })
  })

  it('refuses a missing redirect', () => {
    expect(parseMobileLogin(q({ challenge, device_name: 'Pixel' }))).toEqual({ ok: false, reason: 'redirect' })
  })

  it('refuses a bad challenge or device name', () => {
    expect(parseMobileLogin(q({ challenge: 'short', device_name: 'Pixel', redirect: 'commerceos://auth' })).ok).toBe(false)
    expect(parseMobileLogin(q({ challenge: `${challenge}=`, device_name: 'Pixel', redirect: 'commerceos://auth' })).ok).toBe(false)
    expect(parseMobileLogin(q({ challenge, device_name: '  ', redirect: 'commerceos://auth' }))).toEqual({ ok: false, reason: 'deviceName' })
    expect(parseMobileLogin(q({ challenge, device_name: 'x'.repeat(101), redirect: 'commerceos://auth' }))).toEqual({ ok: false, reason: 'deviceName' })
  })
})

describe('appRedirect', () => {
  it('always goes to commerceos://auth with the code encoded', () => {
    expect(appRedirect('a-b_c')).toBe('commerceos://auth?code=a-b_c')
    expect(appRedirect('x&redirect=https://evil')).toBe('commerceos://auth?code=x%26redirect%3Dhttps%3A%2F%2Fevil')
  })
})

describe('APP_CANCELLED', () => {
  it('hands back to the app at exactly commerceos://auth?error=cancelled', () => {
    expect(APP_CANCELLED).toBe('commerceos://auth?error=cancelled')
  })
})

describe('remember and take the pending sign-in', () => {
  beforeEach(() => sessionStorage.clear())

  it('returns to /mobile-login once', () => {
    rememberMobileLogin('?challenge=c&device_name=P&redirect=commerceos%3A%2F%2Fauth')
    expect(takeMobileLoginReturn()).toBe('/mobile-login?challenge=c&device_name=P&redirect=commerceos%3A%2F%2Fauth')
    expect(takeMobileLoginReturn()).toBeNull()
  })
})

describe('mobileServerAddress', () => {
  it('drops /api/v1 from the API URL', () => {
    expect(mobileServerAddress('https://api.example.com/api/v1', 'https://admin.example.com')).toBe('https://api.example.com')
    expect(mobileServerAddress('https://api.example.com/api/v1/', 'https://admin.example.com')).toBe('https://api.example.com')
    expect(mobileServerAddress('https://example.com/shop/api/v1', 'https://admin.example.com')).toBe('https://example.com/shop')
  })

  it('resolves a relative API URL against the page', () => {
    expect(mobileServerAddress('/api/v1', 'https://admin.example.com')).toBe('https://admin.example.com')
  })

  it('builds the connect link', () => {
    expect(connectLink('https://api.example.com')).toBe('commerceos://connect?server=https%3A%2F%2Fapi.example.com')
  })
})
