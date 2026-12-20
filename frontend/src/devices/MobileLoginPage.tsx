import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { LoginPage } from '../auth/LoginPage'
import { AuthLayout, primaryButtonClass, secondaryButtonClass } from '../auth/AuthLayout'
import { apiErrorText } from '../api/apiErrorText'
import { createDeviceAuthorization } from './api'
import { APP_CANCELLED, appRedirect, forgetMobileLogin, parseMobileLogin, rememberMobileLogin } from './mobileLogin'

// MobileLoginPage (/mobile-login) signs the CommerceOS phone app in. The
// app opens it in the system browser; the user signs in with the normal
// lm2 or Google login (the callback brings them back here), allows the
// phone, and the page hands the app a one-time code at commerceos://auth
// -- that exact address only. Giving up (Cancel, or Back to the app on a
// bad link) hands back to the app at commerceos://auth?error=cancelled,
// never to the admin website.
export function MobileLoginPage({ search = window.location.search, go = (url: string) => window.location.replace(url) }: { search?: string; go?: (url: string) => void }) {
  const { t } = useTranslation('devices')
  const { isAuthenticated, token } = useAuth()
  const parsed = parseMobileLogin(search)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const waitsForSignIn = parsed.ok && (!isAuthenticated || !token)
  // Kept for the callback, which brings the user back here after login.
  useEffect(() => { if (waitsForSignIn) rememberMobileLogin(search) }, [waitsForSignIn, search])

  const cancel = () => { forgetMobileLogin(); go(APP_CANCELLED) }

  if (!parsed.ok) {
    return (
      <AuthLayout title={t('login.title')} subtitle={<span role="alert" className="text-danger">{t(`login.invalid.${parsed.reason}`)}</span>}>
        <button type="button" onClick={cancel} className={secondaryButtonClass}>{t('login.backToApp')}</button>
      </AuthLayout>
    )
  }
  const { challenge, deviceName } = parsed.request

  if (!isAuthenticated || !token) {
    return (
      <LoginPage
        subtitle={t('login.signInFor', { name: deviceName })}
        footer={<button type="button" onClick={cancel} className={secondaryButtonClass}>{t('login.cancel')}</button>}
      />
    )
  }

  const allow = async () => {
    setBusy(true)
    setError(null)
    try {
      const { code } = await createDeviceAuthorization(token, challenge, deviceName)
      forgetMobileLogin()
      go(appRedirect(code))
    } catch (e) {
      setError(apiErrorText(e) ?? t('login.failed'))
      setBusy(false)
    }
  }

  return (
    <AuthLayout title={t('login.title')} subtitle={t('login.allowQuestion', { name: deviceName })}>
      <div className="space-y-3">
        <p className="text-xs text-ink-3">{t('login.allowText')}</p>
        <button type="button" onClick={allow} disabled={busy} className={primaryButtonClass}>
          {busy ? t('login.connecting') : t('login.allow')}
        </button>
        <button type="button" onClick={cancel} disabled={busy} className={secondaryButtonClass}>
          {t('login.cancel')}
        </button>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      </div>
    </AuthLayout>
  )
}
