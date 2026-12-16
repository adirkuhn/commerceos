import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { listProductCollections } from '../collections/api'
import type { ProductCollection } from '../collections/types'
import { EntityLink } from '../entities/EntityLink'
import { ENTITY_MODULE } from '../entities/entityTypes'
import { useModules } from '../modules/ModulesProvider'
import { apiErrorText } from '../api/apiErrorText'
import { labelClass } from './formStyles'

const COLLECTION = 'collection'

type Load =
  | { state: 'loading' }
  | { state: 'failed'; error: string }
  | { state: 'loaded'; collections: ProductCollection[] }

// ProductCollections lists, read only, the collections the product is in:
// hand-picked ones and smart ones whose conditions it matches. Each opens
// its collection, with the collection's hover card. A new product has no
// collections yet, so it gets a hint instead. Hidden while the module
// collections belong to is off.
export function ProductCollections({ productId }: { productId: string | null }) {
  const { t } = useTranslation(['pms', 'collections', 'common'])
  const { token } = useAuth()
  const { isOn } = useModules()
  const labelId = useId()
  const [load, setLoad] = useState<Load>({ state: 'loading' })
  const module = ENTITY_MODULE[COLLECTION]
  const enabled = !module || isOn(module)

  useEffect(() => {
    if (!productId || !enabled) return
    let cancelled = false
    setLoad({ state: 'loading' })
    listProductCollections(token ?? '', productId)
      .then(collections => { if (!cancelled) setLoad({ state: 'loaded', collections }) })
      .catch((err: unknown) => {
        if (!cancelled) setLoad({ state: 'failed', error: apiErrorText(err) ?? t('pms:sidebar.collectionsLoadFailed') })
      })
    return () => { cancelled = true }
  }, [token, productId, enabled, t])

  if (!enabled) return null
  return (
    <div>
      <p id={labelId} className={labelClass}>{t('pms:sidebar.collections')}</p>
      {!productId ? (
        <p className="text-xs text-ink-3">{t('pms:sidebar.collectionsSaveFirst')}</p>
      ) : load.state === 'loading' ? (
        <p className="text-xs text-ink-3">{t('common:status.loading')}</p>
      ) : load.state === 'failed' ? (
        <p role="alert" className="text-xs text-danger">{load.error}</p>
      ) : load.collections.length === 0 ? (
        <p className="text-xs text-ink-3">{t('pms:sidebar.collectionsNone')}</p>
      ) : (
        <ul aria-labelledby={labelId} className="space-y-1.5">
          {load.collections.map(c => (
            <li key={c.id} className="flex items-baseline justify-between gap-2 text-sm">
              <EntityLink type={COLLECTION} id={c.id} className="text-ink-2 hover:underline truncate">{c.name}</EntityLink>
              <span className="shrink-0 text-2xs text-ink-3">
                {c.type === 'manual' ? t('collections:list.handPicked') : t('pms:sidebar.collectionsByConditions')}
                {!c.published && ` · ${t('collections:list.hidden')}`}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
