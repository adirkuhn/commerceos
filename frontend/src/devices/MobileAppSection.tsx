import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import { ExternalLink } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { appEnv } from '../config/appEnv'
import { connectLink, mobileServerAddress } from './mobileLogin'
import { PhonesList } from './PhonesList'
import { useMemberNames } from '../team/hooks/useMemberNames'

// Where the Android app is published.
export const APP_DOWNLOAD_URL = 'https://github.com/adirkuhn/commerceos/releases'

// MobileAppSection (Settings ▸ Account ▸ Mobile app): the QR code and the
// address the CommerceOS app connects to, where to get the app, and the
// phones signed in with it.
export function MobileAppSection() {
  const { t } = useTranslation('devices')
  const { token, user } = useAuth()
  const admin = isTenantAdmin(user?.role)
  const [all, setAll] = useState(false)
  const server = mobileServerAddress(appEnv().VITE_API_BASE_URL as string, window.location.origin)
  const link = connectLink(server)
  const names = useMemberNames(admin && all ? (token ?? '') : '')

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('title')}</h2>
        <p className="text-xs text-ink-4">{t('subtitle')}</p>
      </div>
      <div className="bg-raised rounded-xl border border-line p-5 flex flex-wrap gap-6 items-start">
        <div role="img" aria-label={t('qrTitle')} className="bg-white p-3 rounded-lg">
          <QRCodeSVG value={link} size={168} aria-hidden />
        </div>
        <div className="flex-1 min-w-[14rem] space-y-3 text-sm text-ink-2">
          <p>{t('scanHint')}</p>
          <div>
            <p className="text-xs text-ink-4 mb-1">{t('address')}</p>
            <code data-testid="mobile-server-address" className="block break-all rounded-lg bg-canvas border border-line px-3 py-2 text-xs text-ink">{server}</code>
          </div>
          <a href={link} className="text-xs text-accent hover:underline break-all">{t('openOnPhone')}</a>
          <div>
            <a href={APP_DOWNLOAD_URL} target="_blank" rel="noopener noreferrer"
              className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-accent-solid text-white text-sm font-medium hover:bg-accent-solid-hover">
              {t('download')} <ExternalLink size={14} aria-hidden />
            </a>
          </div>
        </div>
      </div>
      {admin && (
        <label className="flex items-center gap-2 text-xs text-ink-2">
          <input type="checkbox" checked={all} onChange={e => setAll(e.target.checked)} />
          {t('showAll')}
        </label>
      )}
      {token && <PhonesList token={token} all={admin && all} userName={names} />}
    </div>
  )
}
