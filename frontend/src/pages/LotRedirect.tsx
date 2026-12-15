import { useEffect, useState } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { getBatch } from '../inventory/api'
import { getSKUSummary } from '../pms/api'
import { apiErrorText } from '../api/apiErrorText'
import { LOT_PATH } from '../entities/entityTypes'
import { inventoryPaths } from '../inventory/inventoryRoutes'

type Target = { state: 'loading' } | { state: 'found'; to: string } | { state: 'failed'; message: string }

// A lot's movement history is addressed by its product and SKU: /lots/:id
// looks the lot and its SKU up and goes on there, replacing itself in
// history so Back skips it.
export default function LotRedirect() {
  const { token } = useAuth()
  const { t } = useTranslation('entities')
  const id = idFromPath(useLocation().pathname, LOT_PATH) ?? ''
  const [target, setTarget] = useState<Target>({ state: 'loading' })

  useEffect(() => {
    if (!token || !id) return
    let live = true
    setTarget({ state: 'loading' })
    getBatch(token, id)
      .then(b => getSKUSummary(token, b.sku_id).then(s => inventoryPaths.batchHistory(s.product_id, b.sku_id, b.id)))
      .then(
        to => { if (live) setTarget({ state: 'found', to }) },
        err => { if (live) setTarget({ state: 'failed', message: apiErrorText(err) ?? t('failed') }) },
      )
    return () => { live = false }
  }, [token, id, t])

  if (target.state === 'failed') return <p role="alert" className="p-5 text-xs text-danger">{target.message}</p>
  if (target.state === 'loading') return null
  return <Navigate replace to={target.to} />
}
