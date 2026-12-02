import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import * as integrationsApi from '../integrations/api'
import type { BolVariantOverride, ProductChannelListing, ProductChannelListingSyncStatus } from '../integrations/types'
import type { VariantWithSKUs } from './types'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { inputClass, labelClass } from './BolContentFields'
import { parseMinor, toInput } from './bolPricing/bolPricingForm'

const STATUS_STYLE: Record<ProductChannelListingSyncStatus, string> = {
  pending: 'text-warning',
  synced: 'text-success',
  error: 'text-danger',
  missing: 'text-danger',
}

// Each variant of a product on Bol: its barcode, its offer and how it last
// synced, and the values it sends instead of the product's (EAN, title,
// price, reference). A product with variants goes to Bol as one offer per
// variant, each under its own EAN.
export function BolVariantRows({ token, connectionId, productId, variants, onSaveBarcode }: {
  token: string
  connectionId: string
  productId: string
  variants: VariantWithSKUs[]
  onSaveBarcode?: (skuId: string, barcode: string) => Promise<void>
}) {
  const { t } = useTranslation(['pms', 'common'])
  const [listings, setListings] = useState<ProductChannelListing[]>([])
  const [overrides, setOverrides] = useState<BolVariantOverride[]>([])
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const [l, o] = await Promise.all([
        integrationsApi.listProductChannelListings(token, connectionId, productId),
        integrationsApi.listBolVariantOverrides(token, connectionId, productId),
      ])
      setListings(l)
      setOverrides(o)
      setError(null)
    } catch (err) {
      setError(apiErrorText(err) ?? t('bol.variants.loadFailed'))
    }
  }, [token, connectionId, productId, t])

  useEffect(() => { load() }, [load])

  return (
    <section aria-labelledby="bol-variants-title" className="space-y-2">
      <div>
        <h4 id="bol-variants-title" className="text-xs font-semibold text-ink">{t('bol.variants.title')}</h4>
        <p className="text-2xs text-ink-4 mt-0.5">{t('bol.variants.intro')}</p>
      </div>
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      <ul className="space-y-2">
        {variants.map(v => (
          <BolVariantRow key={v.id} token={token} connectionId={connectionId} productId={productId} variant={v}
            listing={listings.find(l => l.variant_id === v.id) ?? null}
            override={overrides.find(o => o.variant_id === v.id) ?? null}
            onSaveBarcode={onSaveBarcode}
            onSaved={saved => setOverrides(prev => [...prev.filter(o => o.variant_id !== v.id), ...(saved ? [saved] : [])])} />
        ))}
      </ul>
    </section>
  )
}

function BolVariantRow({ token, connectionId, productId, variant, listing, override, onSaveBarcode, onSaved }: {
  token: string
  connectionId: string
  productId: string
  variant: VariantWithSKUs
  listing: ProductChannelListing | null
  override: BolVariantOverride | null
  onSaveBarcode?: (skuId: string, barcode: string) => Promise<void>
  onSaved: (saved: BolVariantOverride | null) => void
}) {
  const { t } = useTranslation(['pms', 'common'])
  const { formatDateTime } = useDateFormat()
  const sku = variant.skus?.[0] ?? null
  const statusLabel: Record<ProductChannelListingSyncStatus, string> = {
    pending: t('woo.pending'), synced: t('woo.synced'), error: t('woo.error'), missing: t('woo.missing'),
  }

  const [barcode, setBarcode] = useState(sku?.barcode ?? '')
  const [open, setOpen] = useState(false)
  const [ean, setEan] = useState('')
  const [title, setTitle] = useState('')
  const [price, setPrice] = useState('')
  const [reference, setReference] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    setEan(override?.ean_override ?? '')
    setTitle(override?.name_override ?? '')
    setPrice(override?.custom_price_minor_units != null ? toInput(override.custom_price_minor_units) : '')
    setReference(override?.reference_override ?? '')
  }, [override])

  async function run(action: () => Promise<void>) {
    setBusy(true)
    setError(null)
    try {
      await action()
    } catch (err) {
      setError(apiErrorText(err) ?? t('bol.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  const saveOverride = () => run(async () => {
    const saved = await integrationsApi.saveBolVariantOverride(token, connectionId, productId, variant.id, {
      eanOverride: ean.trim() || null, nameOverride: title.trim() || null,
      customPriceMinorUnits: parseMinor(price), referenceOverride: reference.trim() || null,
    })
    onSaved(saved)
  })

  const id = (field: string) => `bol-variant-${variant.id}-${field}`
  const own = override != null

  return (
    <li data-testid={`bol-variant-${variant.id}`} className="rounded-lg bg-sunken px-3 py-2 space-y-2 text-2xs">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <div className="flex-1 min-w-[8rem]">
          <div className="font-medium text-ink truncate">{variant.name}</div>
          {sku && <div className="text-ink-4 truncate">{sku.sku_code}</div>}
        </div>
        {listing ? (
          <>
            <span className="text-ink-3">{t('bol.variants.offer', { id: listing.external_id })}</span>
            <span className={clsx('font-medium', STATUS_STYLE[listing.sync_status])}>{statusLabel[listing.sync_status]}</span>
            {listing.last_synced_at && <span className="text-ink-4">{formatDateTime(listing.last_synced_at)}</span>}
          </>
        ) : (
          <span className="text-ink-4">{t('bol.variants.notOnBol')}</span>
        )}
        {own && <span className="rounded px-1.5 py-0.5 bg-accent/10 text-accent font-medium">{t('bol.variants.ownValues')}</span>}
      </div>
      {listing?.not_for_sale_note && <p className="text-warning">{listing.not_for_sale_note}</p>}

      {sku && (
        <div className="flex items-end gap-2">
          <div className="flex-1">
            <label htmlFor={id('barcode')} className={labelClass}>{t('bol.ean')}</label>
            <input id={id('barcode')} value={barcode} onChange={e => setBarcode(e.target.value)} disabled={!onSaveBarcode}
              className={clsx(inputClass, !onSaveBarcode && 'cursor-not-allowed opacity-70')} />
          </div>
          {onSaveBarcode && barcode !== (sku.barcode ?? '') && (
            <button type="button" disabled={busy} onClick={() => run(() => onSaveBarcode(sku.id, barcode))}
              className="px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
              {t('common:actions.save')}
            </button>
          )}
        </div>
      )}

      <button type="button" aria-expanded={open} aria-controls={id('own')} onClick={() => setOpen(o => !o)}
        className="text-accent font-medium hover:underline">
        {open ? t('bol.variants.hideOwn') : t('bol.variants.showOwn')}
      </button>
      {open && (
        <div id={id('own')} className="space-y-2">
          <p className="text-ink-4">{t('bol.variants.ownHint')}</p>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label htmlFor={id('ean')} className={labelClass}>{t('bol.eanOverride')}</label>
              <input id={id('ean')} value={ean} onChange={e => setEan(e.target.value)} placeholder={sku?.barcode ?? ''} className={inputClass} />
            </div>
            <div>
              <label htmlFor={id('title')} className={labelClass}>{t('bol.titleOverride')}</label>
              <input id={id('title')} value={title} onChange={e => setTitle(e.target.value)} className={inputClass} />
            </div>
            <div>
              <label htmlFor={id('price')} className={labelClass}>{t('bol.variants.price')}</label>
              <input id={id('price')} inputMode="decimal" value={price} onChange={e => setPrice(e.target.value)}
                placeholder={sku?.price_minor_units != null ? toInput(sku.price_minor_units) : ''} className={inputClass} />
            </div>
            <div>
              <label htmlFor={id('reference')} className={labelClass}>{t('bol.reference')}</label>
              <input id={id('reference')} value={reference} maxLength={100} onChange={e => setReference(e.target.value)} className={inputClass} />
            </div>
          </div>
          <button type="button" disabled={busy} onClick={saveOverride}
            className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('common:actions.saving') : t('common:actions.save')}
          </button>
        </div>
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </li>
  )
}
