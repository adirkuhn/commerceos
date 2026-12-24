import { useEffect, useState } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { getSalesOrderRefund } from '../oms/api'
import { apiErrorText } from '../api/apiErrorText'
import { REFUND_PATH, entityPath } from '../entities/entityTypes'

type Target = { state: 'loading' } | { state: 'found'; orderId: string } | { state: 'failed'; message: string }

// A refund is shown on its order's page: /refunds/:id looks the refund
// up and goes on to its order, replacing itself in history so Back skips
// it.
export default function RefundRedirect() {
  const { token } = useAuth()
  const { t } = useTranslation('entities')
  const id = idFromPath(useLocation().pathname, REFUND_PATH) ?? ''
  const [target, setTarget] = useState<Target>({ state: 'loading' })

  useEffect(() => {
    if (!token || !id) return
    let live = true
    setTarget({ state: 'loading' })
    getSalesOrderRefund(token, id).then(
      r => { if (live) setTarget({ state: 'found', orderId: r.sales_order_id }) },
      err => { if (live) setTarget({ state: 'failed', message: apiErrorText(err) ?? t('failed') }) },
    )
    return () => { live = false }
  }, [token, id, t])

  if (target.state === 'failed') return <p role="alert" className="p-5 text-xs text-danger">{target.message}</p>
  if (target.state === 'loading') return null
  return <Navigate replace to={entityPath('order', target.orderId)} />
}
