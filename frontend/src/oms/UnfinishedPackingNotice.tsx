import { AlertTriangle } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { PACKING_PATH } from '../packing/usePackingSession'

// The order shipped while its packing was still open with changes waiting
// (a refund, a replacement, an added item): they are applied only when that
// packing is finished (#337). Nothing when there is no such packing.
export function UnfinishedPackingNotice({ sessionId }: { sessionId?: string | null }) {
  const { t } = useTranslation('orders')
  if (!sessionId) return null
  return (
    <p role="status" className="mt-2 flex flex-wrap items-center gap-1.5 rounded-md bg-warning/10 px-2.5 py-1.5 text-xs text-warning">
      <AlertTriangle size={13} aria-hidden />
      <span>{t('detail.unfinishedPacking')}</span>
      <Link to={`${PACKING_PATH}/${encodeURIComponent(sessionId)}`} className="font-semibold underline">
        {t('detail.finishPacking')}
      </Link>
    </p>
  )
}
