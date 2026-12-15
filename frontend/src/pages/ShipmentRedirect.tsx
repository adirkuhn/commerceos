import { useEffect, useState } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { getShipment } from '../shipping/api'
import { apiErrorText } from '../api/apiErrorText'
import { SHIPMENT_PATH, entityPath } from '../entities/entityTypes'

type Target = { state: 'loading' } | { state: 'found'; orderId: string } | { state: 'failed'; message: string }

// A shipment is shown on its order's page: /shipments/:id looks the
// shipment up and goes on to its order, replacing itself in history so
// Back skips it.
export default function ShipmentRedirect() {
  const { token } = useAuth()
  const { t } = useTranslation('entities')
  const id = idFromPath(useLocation().pathname, SHIPMENT_PATH) ?? ''
  const [target, setTarget] = useState<Target>({ state: 'loading' })

  useEffect(() => {
    if (!token || !id) return
    let live = true
    setTarget({ state: 'loading' })
    getShipment(token, id).then(
      s => { if (live) setTarget({ state: 'found', orderId: s.sales_order_id }) },
      err => { if (live) setTarget({ state: 'failed', message: apiErrorText(err) ?? t('failed') }) },
    )
    return () => { live = false }
  }, [token, id, t])

  if (target.state === 'failed') return <p role="alert" className="p-5 text-xs text-danger">{target.message}</p>
  if (target.state === 'loading') return null
  return <Navigate replace to={entityPath('order', target.orderId)} />
}
