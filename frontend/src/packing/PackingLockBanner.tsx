import { Lock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatLockAge } from './lockDisplay'
import { EntityHoverCard } from '../entities/EntityHoverCard'

interface PackingLockBannerProps {
  // Who holds the lock: their user id, for their card, and their name.
  holderId: string
  holderName: string
  lockedSince: string | null | undefined
  canTakeOver: boolean
  onTakeOver: () => void
}

// Someone else holds this session's lock -- it's view only here.
export function PackingLockBanner({ holderId, holderName, lockedSince, canTakeOver, onTakeOver }: PackingLockBannerProps) {
  const { t } = useTranslation('packing')
  return (
    <div role="status" className="flex items-center gap-2 px-6 py-2 border-b border-line bg-warning/10 text-xs text-ink-2">
      <Lock size={12} className="shrink-0" />
      <span className="flex-1">
        <EntityHoverCard type="user" id={holderId}>
          {t('lock.message', { name: holderName, since: lockedSince ? ` · ${formatLockAge(lockedSince)}` : '' })}
        </EntityHoverCard>
      </span>
      {canTakeOver && (
        <button type="button" onClick={onTakeOver} className="px-2 py-0.5 rounded-md border border-line bg-raised font-medium hover:bg-hover">
          {t('lock.takeOver')}
        </button>
      )}
    </div>
  )
}
