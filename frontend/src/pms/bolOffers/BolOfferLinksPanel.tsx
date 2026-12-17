import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import type { BolOfferLink } from '../../integrations/types'
import { EntityLink } from '../../entities/EntityLink'
import { useDateFormat } from '../../format/DateFormatProvider'

// The product's Bol offers: which offer each variant is linked to, the
// EAN that offer was made for, how the last push went, and what needs the
// user. A Bol offer belongs to one EAN for good, so a product whose EAN
// changed is not pushed to its old offer.
export function BolOfferLinksPanel({ links, loading, error, showSkus }: {
  links: BolOfferLink[]
  loading: boolean
  error: string | null
  // A product with several variants names each variant's SKU.
  showSkus: boolean
}) {
  const { t } = useTranslation('pms')
  if (loading) return null
  if (error) return <p className="text-2xs text-danger">{t('bol.offers.loadFailed')}</p>
  if (links.length === 0) return null
  return (
    <section aria-label={t('bol.offers.title')} className="space-y-2">
      <h4 className="text-xs font-semibold text-ink">{t('bol.offers.title')}</h4>
      <ul className="space-y-2">
        {links.map(link => <OfferRow key={link.variant_id ?? 'product'} link={link} showSku={showSkus} />)}
      </ul>
    </section>
  )
}

function OfferRow({ link, showSku }: { link: BolOfferLink; showSku: boolean }) {
  const { t } = useTranslation('pms')
  const { formatDateTime } = useDateFormat()
  const listing = link.listing
  const push = link.last_push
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
        </dl>
      ) : (
        link.state === 'not_linked' && <p className="text-ink-4">{t('bol.offers.notLinked')}</p>
      )}

      {link.state === 'ean_changed' && listing && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 space-y-1">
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
        </div>
      )}

      {link.state === 'linked_elsewhere' && link.held_by && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 space-y-1">
          <p className="font-medium text-danger">
            {t('bol.offers.linkedElsewhere', { ean: link.ean })}{' '}
            <EntityLink type="product" id={link.held_by.product_id} className="text-accent hover:underline">{link.held_by.product_name || link.held_by.product_id}</EntityLink>
          </p>
          <p className="text-ink-2">{t('bol.offers.linkedElsewhereHint')}</p>
        </div>
      )}

      {link.state === 'linked' && push?.status === 'error' && push.error_message && (
        <p className="text-danger">{push.error_message}</p>
      )}
    </li>
  )
}
