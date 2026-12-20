import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { MobileConnectCard } from './MobileConnectCard'
import { PhonesList } from './PhonesList'
import { useMemberNames } from '../team/hooks/useMemberNames'

// MobileAppSection (Settings ▸ Account ▸ Mobile app): how to connect the
// CommerceOS app (MobileConnectCard) and the phones signed in with it.
export function MobileAppSection() {
  const { t } = useTranslation('devices')
  const { token, user } = useAuth()
  const admin = isTenantAdmin(user?.role)
  const [all, setAll] = useState(false)
  const names = useMemberNames(admin && all ? (token ?? '') : '')

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('title')}</h2>
        <p className="text-xs text-ink-4">{t('subtitle')}</p>
      </div>
      <MobileConnectCard />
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
