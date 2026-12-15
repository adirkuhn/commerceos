import { useEffect, useState } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { getSKUSummary } from '../pms/api'
import { apiErrorText } from '../api/apiErrorText'
import { SKU_PATH, entityPath } from '../entities/entityTypes'

type Target = { state: 'loading' } | { state: 'found'; productId: string } | { state: 'failed'; message: string }

// A SKU has no page of its own: /skus/:id looks the SKU up and goes on to
// its product's page, replacing itself in history so Back skips it.
export default function SkuRedirect() {
  const { token } = useAuth()
  const { t } = useTranslation('entities')
  const skuId = idFromPath(useLocation().pathname, SKU_PATH) ?? ''
  const [target, setTarget] = useState<Target>({ state: 'loading' })

  useEffect(() => {
    if (!token || !skuId) return
    let live = true
    setTarget({ state: 'loading' })
    getSKUSummary(token, skuId).then(
      s => { if (live) setTarget({ state: 'found', productId: s.product_id }) },
      err => { if (live) setTarget({ state: 'failed', message: apiErrorText(err) ?? t('failed') }) },
    )
    return () => { live = false }
  }, [token, skuId, t])

  if (target.state === 'failed') return <p role="alert" className="p-5 text-xs text-danger">{target.message}</p>
  if (target.state === 'loading') return null
  return <Navigate replace to={entityPath('product', target.productId)} />
}
