import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { idFromPath } from '../routes'
import { useBooks } from '../journal/useBooks'
import { AssetForm, type AssetDraft } from '../fixedassets/AssetForm'
import { AssetList } from '../fixedassets/AssetList'
import { AssetPage } from '../fixedassets/AssetPage'
import { getAssetAccounts, type AssetAccounts } from '../fixedassets/api'
import { entityPath } from '../entities/entityTypes'

// draftFrom reads a new asset's start from the URL: "Make asset" on a
// booked purchase line passes the line (document, position), its
// description, net amount and the document's date.
export function draftFrom(search: string): AssetDraft | undefined {
  const q = new URLSearchParams(search)
  const doc = q.get('document')
  const pos = q.get('position')
  if (!doc || pos === null) return undefined
  const cost = Number(q.get('cost'))
  return {
    name: q.get('name') ?? undefined,
    purchaseDate: q.get('date') ?? undefined,
    costMinor: Number.isFinite(cost) && cost > 0 ? cost : undefined,
    purchaseLine: { document_id: doc, position: Number(pos) },
  }
}

// Assets (Financial ▸ Fixed assets): the list at /assets, a new asset at
// /assets/new (?document=&position=&name=&cost=&date= from a purchase
// line), one asset at /assets/<id>. Owners and admins change them;
// everyone reads.
export default function Assets() {
  const { t } = useTranslation('journal')
  const { token, user } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const books = useBooks(token ?? '')
  const [setup, setSetup] = useState<AssetAccounts | null>(null)
  const [error, setError] = useState('')
  const canEdit = user?.role !== 'customer_user'
  const sub = idFromPath(location.pathname, '/assets') ?? ''

  useEffect(() => {
    let live = true
    getAssetAccounts(token ?? '')
      .then(a => { if (live) setSetup(a) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, t])

  if (books.accounts === null || (!setup && !error)) return null
  if (books.accounts.length === 0 || setup?.ledger === false) {
    return (
      <div className="p-5 max-w-xl space-y-3">
        <h1 className="text-sm font-semibold text-ink">{t('assets.title')}</h1>
        <p className="text-xs text-ink-3">{t('noChart')}</p>
        <Link to="/settings/chart" className="inline-block text-xs text-accent hover:underline">{t('noChartLink')}</Link>
      </div>
    )
  }
  const shared = { token: token ?? '', accounts: books.accounts, currency: books.currency }
  const back = () => navigate('/assets')

  if (sub && sub !== 'new') {
    return <AssetPage key={sub} {...shared} id={sub} canEdit={canEdit} onBack={back} />
  }
  return (
    <div className="p-5 space-y-4 max-w-6xl">
      <h1 className="text-sm font-semibold text-ink">{sub === 'new' ? t('assets.newTitle') : t('assets.title')}</h1>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {setup && !setup.complete && (
        <p className="rounded-lg border border-line p-3 text-xs text-ink-3" data-testid="asset-accounts-missing">
          {t('assets.accounts.missing')} <Link to="/settings/bookkeeping" className="text-accent hover:underline">{t('assets.accounts.settingsLink')}</Link>
        </p>
      )}
      {sub === 'new' ? (
        canEdit && setup?.complete ? (
          <AssetForm token={shared.token} accounts={shared.accounts} draft={draftFrom(location.search)}
            onSaved={a => navigate(entityPath('fixed-asset', a.id))} onCancel={back} />
        ) : null
      ) : (
        <>
          <p className="text-xs text-ink-3">{t('assets.intro')}</p>
          <AssetList token={shared.token} currency={shared.currency} canEdit={canEdit}
            onOpen={id => navigate(entityPath('fixed-asset', id))} onNew={setup?.complete ? () => navigate('/assets/new') : undefined} />
        </>
      )}
    </div>
  )
}
