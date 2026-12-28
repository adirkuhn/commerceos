import { BrowserRouter, Routes, Route, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { AuthProvider, useAuth } from './auth/AuthContext'
import { LoginPage } from './auth/LoginPage'
import { CallbackPage } from './auth/CallbackPage'
import { AcceptInvite } from './auth/AcceptInvite'
import ScannerApp from './scanner/ScannerApp'
import { isScannerPath, SCANNER_BASE } from './scanner/scannerRoutes'
import { ScannerCallbackPage } from './scanner/ScannerCallbackPage'
import { AppProvider } from './context/AppContext'
import { DateFormatProvider } from './format/DateFormatProvider'
import { AmountVisibilityProvider } from './format/amountVisibility'
import { AppearanceProvider } from './theme/AppearanceProvider'
import { ModulesProvider, useModules } from './modules/ModulesProvider'
import { belongsToModule, pageAllowed } from './modules/modules'
import type { ComponentType } from 'react'
import type { NavItem } from './types'
import { CompanyLanguage } from './i18n/CompanyLanguage'
import Sidebar from './components/layout/Sidebar'
import Topbar from './components/layout/Topbar'
import { PAGE_ROUTES, REDIRECT_ROUTES, SUB_PAGE_ROUTES } from './routes'
import { useApp } from './context/AppContext'
import { usePageShortcuts } from './shortcuts/usePageShortcuts'
import { useShortcutsOn } from './shortcuts/useShortcutsOn'
import { appEnv } from './config/appEnv'
import { LineChoicesProvider } from './documents/lines/LineChoices'
import { isTenantAdmin } from './auth/roles'
import { QuoteAnswerPage, quoteToken } from './quoteonline/QuoteAnswerPage'
import { EmailChangeConfirmPage } from './customers/emailChanges/EmailChangeConfirmPage'
import { emailChangeToken } from './customers/emailChanges/emailChangeOnline'
import { TimezoneBanner } from './setup/TimezoneBanner'
import { ErrorToasts } from './components/common/errorToast'
import { MobileLoginPage } from './devices/MobileLoginPage'
import { MOBILE_LOGIN_PATH } from './devices/mobileLogin'

const CALLBACK_PATH = (appEnv().VITE_LM2_CALLBACK_PATH as string) ?? '/auth/callback'
const SCANNER_CALLBACK_PATH = '/scanner/auth/callback'
const ACCEPT_INVITE_PATH = '/accept-invite'

function NotFoundPage() {
  const { t } = useTranslation('ui')
  return (
    <div className="flex h-full items-center justify-center">
      <div className="text-center">
        <p className="text-sm font-medium text-ink">{t('app.pageNotFound')}</p>
        <p className="text-xs text-ink-4 mt-1">{t('app.pageNotFoundHint')}</p>
      </div>
    </div>
  )
}

function PageShortcuts() {
  const { setActiveNav } = useApp()
  const { isOn } = useModules()
  const [enabled] = useShortcutsOn()
  usePageShortcuts({ enabled, isOn, onGo: setActiveNav })
  return null
}

function AppContent() {
  // A page of a module the shop turned off is not there. Pages of optional
  // modules wait for the list, so they never load (and call an API that
  // answers 404) only to vanish.
  const { isOn, ready } = useModules()
  const page = (nav: NavItem, Component: ComponentType) => {
    if (!ready && belongsToModule(nav)) return null
    return pageAllowed(nav, isOn) ? <Component /> : <NotFoundPage />
  }
  return (
    <div className="flex h-screen bg-canvas overflow-hidden">
      <Sidebar />
      <div className="flex flex-col flex-1 min-w-0 overflow-hidden">
        <Topbar />
        <TimezoneBanner />
        <main className="flex-1 overflow-y-auto bg-canvas">
          <Routes>
            {[...PAGE_ROUTES, ...SUB_PAGE_ROUTES, ...REDIRECT_ROUTES].map(({ nav, path, Component }) => (
              <Route key={path} path={path} element={page(nav, Component)} />
            ))}
            <Route path="*" element={<NotFoundPage />} />
          </Routes>
        </main>
      </div>
      <PageShortcuts />
      <ErrorToasts />
    </div>
  )
}

export function AppShell() {
  const { isAuthenticated, token, user } = useAuth()
  const location = useLocation()
  const isCallback = location.pathname === CALLBACK_PATH
  const isScanner = isScannerPath(location.pathname)
  const isScannerCallback = location.pathname === SCANNER_CALLBACK_PATH
  const isAcceptInvite = location.pathname === ACCEPT_INVITE_PATH

  // The scanner device pairs with its own token (see
  // ./scanner/useScannerAuth) and never goes through ../auth/AuthContext --
  // checked before isAuthenticated so a scanner device with no admin session
  // still reaches the pairing screen instead of LoginPage. Checked before
  // isScanner since SCANNER_CALLBACK_PATH also sits under /scanner/.
  // ScannerApp owns every other /scanner/* URL (see ./scanner/scannerRoutes).
  if (isScannerCallback) return <ScannerCallbackPage />
  if (isScanner) {
    return (
      <Routes>
        <Route path={`${SCANNER_BASE}/*`} element={<ScannerApp />} />
      </Routes>
    )
  }
  if (isCallback) return <CallbackPage />
  // The phone app's sign-in: it runs the normal login itself when needed.
  if (location.pathname === MOBILE_LOGIN_PATH) return <MobileLoginPage />
  // An invitee following an email link has no session yet -- same reasoning
  // as isCallback/isScanner, checked before the isAuthenticated gate below.
  if (isAcceptInvite) return <AcceptInvite />
  // A customer answering a quote has no account: the link is the key.
  const answering = quoteToken(location.pathname)
  if (answering) return <QuoteAnswerPage token={answering} />
  // A customer confirming a new email address, the same way (#344).
  const confirmingEmail = emailChangeToken(location.pathname)
  if (confirmingEmail) return <EmailChangeConfirmPage token={confirmingEmail} />
  if (!isAuthenticated) return <LoginPage />

  return (
    <AppProvider>
      <CompanyLanguage token={token ?? ''} />
      <DateFormatProvider token={token ?? ''}>
        <AppearanceProvider token={token ?? ''}>
          <AmountVisibilityProvider>
            <ModulesProvider token={token ?? ''}>
              <LineChoicesProvider token={token ?? ''} canAddVat={isTenantAdmin(user?.role)}>
                <AppContent />
              </LineChoicesProvider>
            </ModulesProvider>
          </AmountVisibilityProvider>
        </AppearanceProvider>
      </DateFormatProvider>
    </AppProvider>
  )
}

export function App() {
  return (
    <BrowserRouter>
      <AuthProvider>
        <AppShell />
      </AuthProvider>
    </BrowserRouter>
  )
}
