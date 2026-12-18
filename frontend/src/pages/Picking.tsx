import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { usePickingMode } from '../picking/usePickingMode'
import { PickingListMode } from '../picking/PickingListMode'
import { ScanPicking } from '../picking/ScanPicking'
import { PICKING_PATH } from '../picking/pickingDisplay'
import { useQueueView } from '../oms/queueView/useQueueView'
import { PackedOrdersSection } from '../packing/packed/PackedOrdersSection'
import { useMemberNames } from '../team/hooks/useMemberNames'

// Picking follows the tenant's picking mode (Settings > Fulfillment): list
// mode is just "see the items, mark the order picked"; scan mode is the
// full scan-into-a-session flow below. Both get the Packed tab
// (?queue=packed): the orders packing finished, as on the packing page.
export default function Picking() {
  const { token } = useAuth()
  const { mode, error } = usePickingMode(token ?? '')
  const { t } = useTranslation(['picking', 'common'])
  const queueView = useQueueView({ withPacked: true })
  const nameFor = useMemberNames(token ?? '')
  // An open session (/picking/<id>) shows the session, whatever the tab.
  const onSession = useLocation().pathname.startsWith(`${PICKING_PATH}/`)
  if (!token || mode === null) {
    return <div className="flex h-full items-center justify-center text-sm text-ink-4">{t('common:status.loading')}</div>
  }
  if (queueView.tab === 'packed' && !onSession) {
    return <PackedOrdersSection token={token} queueView={queueView} nameFor={nameFor} />
  }
  return (
    <div className="flex flex-col h-full">
      {error && <p role="alert" className="px-4 py-2 text-2xs text-danger border-b border-line">{t('page.modeFailed', { error })}</p>}
      <div className="flex-1 min-h-0">
        {mode === 'list' ? <PickingListMode token={token} queueView={queueView} /> : <ScanPicking queueView={queueView} />}
      </div>
    </div>
  )
}
