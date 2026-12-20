import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import { ExternalLink } from 'lucide-react'
import { appEnv } from '../config/appEnv'
import { connectLink, mobileServerAddress } from './mobileLogin'

// Where the Android app is published.
// The newest Android APK: the release pipeline (android.yml) keeps it on the
// fixed android-latest release, also when a tag changed no app code.
export const APP_DOWNLOAD_URL = 'https://github.com/adirkuhn/commerceos/releases/download/android-latest/commerceos-android.apk'

// MobileConnectCard: the QR code and the address the CommerceOS app
// connects to, and where to get the app. Shown on Settings ▸ Account ▸
// Mobile app and in the top bar's connect dialog. The link holds the server
// address only -- never a sign-in or pairing token: the app signs in
// through /mobile-login on its own.
export function MobileConnectCard({ className = 'bg-raised rounded-xl border border-line p-5' }: { className?: string }) {
  const { t } = useTranslation('devices')
  const server = mobileServerAddress(appEnv().VITE_API_BASE_URL as string, window.location.origin)
  const link = connectLink(server)

  return (
    <div className={`${className} flex flex-wrap gap-6 items-start`}>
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
  )
}
