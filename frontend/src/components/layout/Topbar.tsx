import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Sun, Moon, Monitor, QrCode, Eye, EyeOff, Menu } from 'lucide-react'
import { useApp } from '../../context/AppContext'
import { useAuth } from '../../auth/AuthContext'
import { ConnectDeviceModal } from './ConnectDeviceModal'
import NotificationBell from './NotificationBell'
import TopbarSearch from './TopbarSearch'
import type { ThemePreference } from '../../theme/themePreference'
import { navTitle } from './navConfig'
import { LanguageSelect } from './LanguageSelect'
import { useAmountVisibility } from '../../format/amountVisibility'

const APPEARANCE_ICON: Record<ThemePreference, React.ElementType> = { system: Monitor, light: Sun, dark: Moon }

export default function Topbar() {
  const { activeNav, themePreference, cycleThemePreference, navOpen, setNavOpen } = useApp()
  const { t } = useTranslation('layout')
  const appearanceLabel = { system: t('ui.appearanceSystem'), light: t('ui.appearanceLight'), dark: t('ui.appearanceDark') }[themePreference]
  const AppearanceIcon = APPEARANCE_ICON[themePreference]
  const { token } = useAuth()
  const [connectOpen, setConnectOpen] = useState(false)
  const amounts = useAmountVisibility()
  const amountsLabel = amounts.visible ? t('ui.hideAmounts') : t('ui.showAmounts')
  const AmountsIcon = amounts.visible ? Eye : EyeOff

  return (
    <header className="relative h-14 shrink-0 flex items-center gap-2 sm:gap-4 px-3 sm:px-5 border-b border-line bg-surface">
      {/* Small screens: the sidebar is a drawer (see Sidebar). */}
      <button
        onClick={() => setNavOpen(!navOpen)}
        aria-label={t('ui.menu')}
        aria-expanded={navOpen}
        aria-controls="main-sidebar"
        className="lg:hidden w-9 h-9 -ml-1 flex items-center justify-center rounded-md hover:bg-hover transition-colors"
      >
        <Menu size={18} className="text-ink-2" />
      </button>

      <h1 className="min-w-0 truncate text-sm font-bold text-ink sm:mr-2">
        {navTitle(activeNav)}
      </h1>

      <TopbarSearch />

      <div className="flex items-center gap-1 sm:gap-2 ml-auto">
        {/* Money privacy: amounts start hidden; this global choice is remembered */}
        <button
          onClick={() => amounts.setVisible(!amounts.visible)}
          aria-pressed={amounts.visible}
          aria-label={amountsLabel}
          title={amountsLabel}
          className="w-8 h-8 flex items-center justify-center rounded-lg hover:bg-hover transition-colors"
        >
          <AmountsIcon size={16} className="text-ink-3" />
        </button>

        {/* Connect the CommerceOS app or pair a web scanner -- global, not tied to any one page */}
        <button
          onClick={() => setConnectOpen(true)}
          title={t('ui.connectDevice')}
          aria-label={t('ui.connectDevice')}
          className="hidden sm:flex w-8 h-8 items-center justify-center rounded-lg hover:bg-hover transition-colors"
        >
          <QrCode size={16} className="text-ink-3" />
        </button>

        <div className="hidden md:block"><LanguageSelect /></div>

        {/* Notifications */}
        <NotificationBell />

        {/* Appearance: follows the OS by default, click to override */}
        <button
          onClick={cycleThemePreference}
          aria-label={t('ui.appearance', { mode: appearanceLabel })}
          title={t('ui.appearance', { mode: appearanceLabel })}
          className="w-8 h-8 flex items-center justify-center rounded-lg hover:bg-hover transition-colors"
        >
          <AppearanceIcon size={16} className="text-ink-3" />
        </button>
      </div>

      {connectOpen && token && (
        <ConnectDeviceModal token={token} onClose={() => setConnectOpen(false)} />
      )}
    </header>
  )
}
