import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import * as integrationsApi from '../../integrations/api'
import type { BolOfferActionResult, BolOfferLink, BolOfferRemoval } from '../../integrations/types'
import { EntityLink } from '../../entities/EntityLink'
import { useDateFormat } from '../../format/DateFormatProvider'
import { apiErrorText } from '../../api/apiErrorText'
import { useConfirm } from '../../components/common/useConfirm'
import { BolOfferRemovalDialog } from './BolOfferRemovalDialog'
import { BolOfferSearch } from './BolOfferSearch'
import { BolLiveOfferLine } from './BolLiveOfferLine'
import { pushErrorText } from './pushErrorText'

const buttonClass = 'px-2.5 py-1 rounded-lg text-2xs font-medium bg-fill text-ink-2 hover:bg-hover disabled:opacity-50'
const primaryClass = 'px-2.5 py-1 rounded-lg text-2xs font-medium bg-accent-solid text-white hover:bg-accent-solid-hover disabled:opacity-50'

// Runs one action at a time, then reloads the links. An action may come
// back with the push that followed it failing: the action stands, the
// push's reason is shown.
type Run = (action: () => Promise<BolOfferActionResult | null | void>) => Promise<void>

// The product's Bol offers: which offer each variant is linked to, the EAN
// that offer was made for, how the last push went, and what needs the
// user, with the actions to fix it. A Bol offer belongs to one EAN for
// good, so a product whose EAN changed is not pushed to its old offer.
export function BolOfferLinksPanel({ token, connectionId, productId, links, loading, error, showSkus, onChanged }: {
  token: string | null
  connectionId: string
  productId: string
  links: BolOfferLink[]
  loading: boolean
  error: string | null
  // A product with several variants names each variant's SKU.
  showSkus: boolean
  onChanged: () => void
}) {
  const { t } = useTranslation(['pms', 'common'])
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null)

  const run: Run = async action => {
    setBusy(true)
    setNotice(null)
    try {
      const result = await action()
      const pushError = result ? result.push_error : null
      setNotice(pushError
        ? { ok: false, text: t('bol.offers.pushAfterFailed', { reason: pushErrorText(pushError) }) }
        : { ok: true, text: t('bol.offers.done') })
    } catch (err) {
      setNotice({ ok: false, text: apiErrorText(err) ?? t('bol.offers.actionFailed') })
    } finally {
      setBusy(false)
      onChanged()
    }
  }

  const pushNow = () => run(async () => {
    if (!token) return
    await integrationsApi.pushProductToBol(token, connectionId, productId)
  })

  if (loading && links.length === 0) return null
  if (error) return <p className="text-2xs text-danger">{t('bol.offers.loadFailed')}</p>
  if (links.length === 0) return null
  return (
    <section aria-label={t('bol.offers.title')} className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-xs font-semibold text-ink">{t('bol.offers.title')}</h4>
        {token && (
          <button type="button" onClick={() => void pushNow()} disabled={busy} className={buttonClass}>
            {busy ? t('bol.offers.working') : t('bol.offers.pushNow')}
          </button>
        )}
      </div>
      {notice && <p role="status" className={clsx('text-2xs', notice.ok ? 'text-success' : 'text-danger')}>{notice.text}</p>}
      <ul className="space-y-2">
        {links.map(link => (
          <OfferRow key={link.variant_id ?? 'product'} link={link} showSku={showSkus} busy={busy} run={run}
            token={token} connectionId={connectionId} productId={productId} />
        ))}
      </ul>
    </section>
  )
}

function OfferRow({ link, showSku, busy, run, token, connectionId, productId }: {
  link: BolOfferLink
  showSku: boolean
  busy: boolean
  run: Run
  token: string | null
  connectionId: string
  productId: string
}) {
  const { t } = useTranslation(['pms', 'common'])
  const { formatDateTime } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [removal, setRemoval] = useState<'unlink' | 'newOffer' | null>(null)
  const [searching, setSearching] = useState(false)
  const listing = link.listing
  const push = link.last_push

  const unlinkOrReplace = (choice: BolOfferRemoval) => {
    const mode = removal
    setRemoval(null)
    if (!token || !listing) return
    void run(() => mode === 'newOffer'
      ? integrationsApi.createNewBolOffer(token, connectionId, listing.id, choice)
      : integrationsApi.unlinkBolOffer(token, connectionId, listing.id, choice))
  }

  const moveTo = async (targetId: string, targetName: string) => {
    if (!token || !listing) return
    const ok = await confirm({
      title: t('bol.offers.moveToTitle', { name: targetName }),
      message: t('bol.offers.moveToMessage', { id: listing.external_id, ean: listing.external_ean, name: targetName }),
      confirmLabel: t('bol.offers.moveConfirm'),
    })
    if (ok) await run(() => integrationsApi.moveBolOffer(token, connectionId, listing.id, targetId))
  }

  const moveHere = async () => {
    if (!token || !link.held_by) return
    const holder = link.held_by
    const ok = await confirm({
      title: t('bol.offers.moveHereTitle'),
      message: t('bol.offers.moveHereMessage', { id: holder.offer_id, ean: link.ean, name: holder.product_name || holder.product_id }),
      confirmLabel: t('bol.offers.moveConfirm'),
    })
    if (ok) await run(() => integrationsApi.moveBolOffer(token, connectionId, holder.listing_id, productId))
  }

  const linkOffer = (offerId: string) => {
    if (!token) return
    setSearching(false)
    void run(() => integrationsApi.linkBolOffer(token, connectionId, productId, offerId, link.variant_id ?? null))
  }

  return (
    <li data-testid={`bol-offer-${link.variant_id ?? 'product'}`} className="rounded-lg bg-sunken px-3 py-2 space-y-1.5 text-2xs">
      {showSku && <div className="font-medium text-ink">{link.sku_code}</div>}
      {listing ? (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
          <dt className="text-ink-4">{t('bol.offers.offerId')}</dt>
          <dd className="text-ink font-mono break-all">{listing.external_id}</dd>
          <dt className="text-ink-4">{t('bol.offers.eanOnBol')}</dt>
          <dd className="text-ink font-mono">{listing.external_ean || <span className="font-sans text-ink-4">{t('bol.offers.eanUnknown')}</span>}</dd>
          <dt className="text-ink-4">{t('bol.offers.eanNow')}</dt>
          <dd className="text-ink font-mono">{link.ean || '—'}</dd>
          {push && (
            <>
              <dt className="text-ink-4">{t('bol.offers.lastPush')}</dt>
              <dd>
                <span className={clsx('font-medium', push.status === 'success' ? 'text-success' : 'text-danger')}>
                  {push.status === 'success' ? t('bol.offers.pushOk') : t('bol.offers.pushFailed')}
                </span>
                <span className="text-ink-4"> · {formatDateTime(push.synced_at)}</span>
              </dd>
            </>
          )}
          {token && (
            <>
              <dt className="text-ink-4">{t('bol.offers.onBol')}</dt>
              <dd><BolLiveOfferLine token={token} connectionId={connectionId} listingId={listing.id} /></dd>
            </>
          )}
        </dl>
      ) : (
        link.state === 'not_linked' && <p className="text-ink-4">{t('bol.offers.notLinked')}</p>
      )}

      {link.state === 'ean_changed' && listing && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 space-y-1.5">
          <p className="font-medium text-danger">{t('bol.offers.eanChanged', { from: listing.external_ean, to: link.ean })}</p>
          <p className="text-ink-2">{t('bol.offers.eanChangedHint')}</p>
          {link.offer_ean_products.length > 0 && (
            <p className="text-ink-2">
              {t('bol.offers.offerEanProducts', { ean: listing.external_ean })}{' '}
              {link.offer_ean_products.map((p, i) => (
                <span key={p.product_id}>
                  {i > 0 && ', '}
                  <EntityLink type="product" id={p.product_id} className="text-accent hover:underline">{p.product_name || p.product_id}</EntityLink>
                </span>
              ))}
            </p>
          )}
          {token && (
            <div className="flex flex-wrap gap-2">
              <button type="button" disabled={busy} onClick={() => setRemoval('newOffer')} className={primaryClass}>
                {t('bol.offers.newOffer', { ean: link.ean })}
              </button>
              {link.offer_ean_products.map(p => (
                <button key={p.product_id} type="button" disabled={busy} onClick={() => void moveTo(p.product_id, p.product_name || p.product_id)} className={buttonClass}>
                  {t('bol.offers.moveTo', { name: p.product_name || p.product_id })}
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {link.state === 'linked_elsewhere' && link.held_by && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 space-y-1.5">
          <p className="font-medium text-danger">
            {t('bol.offers.linkedElsewhere', { ean: link.ean })}{' '}
            <EntityLink type="product" id={link.held_by.product_id} className="text-accent hover:underline">{link.held_by.product_name || link.held_by.product_id}</EntityLink>
          </p>
          <p className="text-ink-2">{t('bol.offers.linkedElsewhereHint')}</p>
          {token && (
            <button type="button" disabled={busy} onClick={() => void moveHere()} className={primaryClass}>{t('bol.offers.moveHere')}</button>
          )}
        </div>
      )}

      {link.state === 'linked' && push?.status === 'error' && push.error_message && (
        <p className="text-danger">{push.error_message}</p>
      )}

      {token && link.state === 'linked' && listing && (
        <button type="button" disabled={busy} onClick={() => setRemoval('unlink')} className={buttonClass}>{t('bol.offers.unlink')}</button>
      )}
      {token && link.state === 'not_linked' && !searching && (
        <button type="button" disabled={busy} onClick={() => setSearching(true)} className={buttonClass}>{t('bol.offers.linkExisting')}</button>
      )}
      {token && searching && (
        <BolOfferSearch token={token} connectionId={connectionId} ean={link.ean} busy={busy} onLink={linkOffer} onCancel={() => setSearching(false)} />
      )}

      {removal && listing && (
        <BolOfferRemovalDialog
          title={removal === 'newOffer' ? t('bol.offers.newOfferTitle', { ean: link.ean }) : t('bol.offers.unlinkTitle')}
          message={removal === 'newOffer' ? t('bol.offers.newOfferMessage', { id: listing.external_id }) : t('bol.offers.unlinkMessage', { id: listing.external_id })}
          confirmLabel={removal === 'newOffer' ? t('bol.offers.newOfferConfirm') : t('bol.offers.unlinkConfirm')}
          onCancel={() => setRemoval(null)}
          onConfirm={unlinkOrReplace}
        />
      )}
      {confirmDialog}
    </li>
  )
}
