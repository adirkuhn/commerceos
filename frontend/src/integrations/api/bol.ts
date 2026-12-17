import type { BolLiveOffer, BolOfferActionResult, BolOfferLink, BolOfferRemoval, BolOfferSearchMatch, ProductChannelListing, BolProductOverride, BolVariantOverride, BolProductContent, BolCommission, BolBundleTier, BolPricingDraft, BolPricingPreview } from '../types'
import { base, request } from './client'

export function pushProductToBol(token: string, connectionId: string, productId: string): Promise<ProductChannelListing[]> {
  return request<ProductChannelListing[]>(
    `${base()}/connections/${connectionId}/push-product-bol`,
    { method: 'POST', body: JSON.stringify({ product_id: productId }) },
    token,
  )
}

// How each sellable variant of the product stands with its Bol offer
// (read from CommerceOS, Bol is not called).
export function listBolOfferLinks(token: string, connectionId: string, productId: string): Promise<BolOfferLink[]> {
  return request<BolOfferLink[]>(`${base()}/connections/${connectionId}/bol-offers/${productId}`, { method: 'GET' }, token)
}

// Unlinks a Bol offer from its product; onBol says what happens to it on Bol.
export function unlinkBolOffer(token: string, connectionId: string, listingId: string, onBol: BolOfferRemoval): Promise<null> {
  return request<null>(`${base()}/connections/${connectionId}/bol-listings/${listingId}?on_bol=${onBol}`, { method: 'DELETE' }, token)
}

// A product whose EAN changed lets go of its offer and gets one for its EAN now.
export function createNewBolOffer(token: string, connectionId: string, listingId: string, oldOffer: BolOfferRemoval): Promise<BolOfferActionResult> {
  return request<BolOfferActionResult>(
    `${base()}/connections/${connectionId}/bol-listings/${listingId}/new-offer`,
    { method: 'POST', body: JSON.stringify({ old_offer: oldOffer }) },
    token,
  )
}

// Moves a listing's offer to the product carrying the offer's EAN.
export function moveBolOffer(token: string, connectionId: string, listingId: string, productId: string): Promise<BolOfferActionResult> {
  return request<BolOfferActionResult>(
    `${base()}/connections/${connectionId}/bol-listings/${listingId}/move`,
    { method: 'POST', body: JSON.stringify({ product_id: productId }) },
    token,
  )
}

// Links an offer that exists on Bol to a variant of the product.
export function linkBolOffer(token: string, connectionId: string, productId: string, offerId: string, variantId: string | null): Promise<BolOfferActionResult> {
  return request<BolOfferActionResult>(
    `${base()}/connections/${connectionId}/bol-offers/${productId}/link`,
    { method: 'POST', body: JSON.stringify({ offer_id: offerId, variant_id: variantId }) },
    token,
  )
}

// Looks offers up on Bol by EAN, or else by reference.
export function searchBolOffers(token: string, connectionId: string, q: { ean?: string; reference?: string }): Promise<BolOfferSearchMatch[]> {
  const qs = new URLSearchParams()
  if (q.ean) qs.set('ean', q.ean)
  else if (q.reference) qs.set('reference', q.reference)
  return request<BolOfferSearchMatch[]>(`${base()}/connections/${connectionId}/bol-offer-search?${qs}`, { method: 'GET' }, token)
}

// The listing's offer as Bol has it now (stock and prices on Bol).
export function getBolListingOffer(token: string, connectionId: string, listingId: string): Promise<BolLiveOffer> {
  return request<BolLiveOffer>(`${base()}/connections/${connectionId}/bol-listings/${listingId}/offer`, { method: 'GET' }, token)
}

// The product's variants that send their own values to Bol.
export function listBolVariantOverrides(token: string, connectionId: string, productId: string): Promise<BolVariantOverride[]> {
  return request<BolVariantOverride[]>(`${base()}/connections/${connectionId}/bol-overrides/${productId}/variants`, { method: 'GET' }, token)
}

export interface SaveBolVariantOverridePayload {
  eanOverride: string | null
  nameOverride: string | null
  customPriceMinorUnits: number | null
  referenceOverride: string | null
}

// Saves one variant's own Bol values; all blank removes them (null back).
export function saveBolVariantOverride(token: string, connectionId: string, productId: string, variantId: string, p: SaveBolVariantOverridePayload): Promise<BolVariantOverride | null> {
  return request<BolVariantOverride | null>(
    `${base()}/connections/${connectionId}/bol-overrides/${productId}/variants/${variantId}`,
    {
      method: 'PUT',
      body: JSON.stringify({
        ean_override: p.eanOverride, name_override: p.nameOverride,
        custom_price_minor_units: p.customPriceMinorUnits, reference_override: p.referenceOverride,
      }),
    },
    token,
  )
}

// Returns null (not an error) when this product has no Bol-specific
// overrides saved yet -- the common/default state.
export function getBolProductOverride(token: string, connectionId: string, productId: string): Promise<BolProductOverride | null> {
  return request<BolProductOverride | null>(`${base()}/connections/${connectionId}/bol-overrides/${productId}`, { method: 'GET' }, token)
}

export interface UpsertBolProductOverridePayload {
  eanOverride?: string | null
  gpcCode?: string | null
  conditionCategory?: BolProductOverride['condition_category']
  fulfilmentMethod?: BolProductOverride['fulfilment_method']
  commissionOverrideBasisPoints?: number | null
  referenceOverride?: string | null
  customPriceMinorUnits?: number | null
  nameOverride?: string | null
  bundlePricingEnabled?: boolean
  bundleTiers?: BolBundleTier[]
}

export function upsertBolProductOverride(token: string, connectionId: string, productId: string, payload: UpsertBolProductOverridePayload): Promise<BolProductOverride> {
  return request<BolProductOverride>(
    `${base()}/connections/${connectionId}/bol-overrides/${productId}`,
    {
      method: 'PUT',
      body: JSON.stringify({
        ean_override: payload.eanOverride ?? null,
        gpc_code: payload.gpcCode ?? null,
        condition_category: payload.conditionCategory ?? null,
        fulfilment_method: payload.fulfilmentMethod ?? null,
        commission_override_basis_points: payload.commissionOverrideBasisPoints ?? null,
        reference_override: payload.referenceOverride ?? null,
        custom_price_minor_units: payload.customPriceMinorUnits ?? null,
        name_override: payload.nameOverride ?? null,
        bundle_pricing_enabled: payload.bundlePricingEnabled ?? false,
        bundle_tiers: payload.bundleTiers ?? [],
      }),
    },
    token,
  )
}

// Returns null (not an error) when this product has no Bol product-content
// fields saved yet -- the common/default state.
export function getBolProductContent(token: string, connectionId: string, productId: string): Promise<BolProductContent | null> {
  return request<BolProductContent | null>(`${base()}/connections/${connectionId}/bol-product-content/${productId}`, { method: 'GET' }, token)
}

export type UpsertBolProductContentPayload = Omit<BolProductContent, 'product_id' | 'connection_id'>

export function upsertBolProductContent(token: string, connectionId: string, productId: string, payload: UpsertBolProductContentPayload): Promise<BolProductContent> {
  return request<BolProductContent>(
    `${base()}/connections/${connectionId}/bol-product-content/${productId}`,
    { method: 'PUT', body: JSON.stringify(payload) },
    token,
  )
}

// Live per-EAN/price commission from Bol's Commissions API, or the
// merchant's own override when one is saved (see BolCommission.overridden).
export function getBolCommission(token: string, connectionId: string, productId: string, skuId: string): Promise<BolCommission> {
  return request<BolCommission>(`${base()}/connections/${connectionId}/bol-commission/${productId}/${skuId}`, { method: 'GET' }, token)
}

// The exact price levels a push would send to Bol, for the saved settings
// or the given unsaved draft.
export function previewBolPricing(token: string, connectionId: string, productId: string, skuId: string, draft?: BolPricingDraft): Promise<BolPricingPreview> {
  return request<BolPricingPreview>(
    `${base()}/connections/${connectionId}/bol-pricing/${productId}/${skuId}/preview`,
    { method: 'POST', body: JSON.stringify(draft ? { draft } : {}) },
    token,
  )
}

export interface BolEconomicOperator {
  id: string
  name: string
  status: 'PENDING' | 'VALID' | 'INVALID'
}

// Fetches every GPSR economic operator registered against this Bol
// account, straight from Bol -- powers a "fetch from Bol" button so the id
// doesn't have to be copied manually out of Bol's Partner Platform. Can
// reject with a 502 if the connection's app registration lacks the
// economic-operators.read/.manage scope -- callers should fall back to
// manual entry, not treat it as fatal.
export function listBolEconomicOperators(token: string, connectionId: string): Promise<BolEconomicOperator[]> {
  return request<BolEconomicOperator[]>(`${base()}/connections/${connectionId}/bol-economic-operators`, { method: 'GET' }, token)
}
