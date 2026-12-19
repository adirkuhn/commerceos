import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useQueryEnum, useQueryString } from '../routing/useQueryState'
import clsx from 'clsx'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { ProductBolTab } from './ProductBolTab'
import type { Category, CreateSimpleProductPayload, Product, ProductDetail, ProductStatus } from './types'
import { parsePriceToMinorUnits } from './productFormat'
import { ProductWooCommerceTab } from './ProductWooCommerceTab'
import { MediaSection } from './MediaSection'
import { FormCard } from './FormCard'
import { MarginInsightCard, PriceHistoryCard, ProductHistoryCard } from './ProductPricingCards'
import { SupplierCostsCard } from './SupplierCostsCard'
import { useChannelConnections } from './hooks/useChannelConnections'
import { useSkuTaxContext } from './hooks/useSkuTaxContext'
import { useProductEditForm } from './hooks/useProductEditForm'
import { computeTaxPreview } from './skuTax'
import { skuPassThroughPayload } from './skuPayloads'
import { EDITOR_TABS, ProductEditorTabs, type EditorTab } from './ProductEditorTabs'
import { ProductEditHeader } from './ProductEditHeader'
import { ProductDetailsCard } from './ProductDetailsCard'
import { ProductTranslationsCard } from './ProductTranslationsCard'
import { ProductLowStockCard, isWeighedProduct } from './ProductLowStockCard'
import { ProductVariantsCard } from './ProductVariantsCard'
import { ProductSidebar } from './ProductSidebar'
import { FlatSkuPricingCard } from './FlatSkuPricingCard'
import { FlatSkuCasePackCard } from './FlatSkuCasePackCard'
import { FlatSkuScaleBarcodeCard } from './FlatSkuScaleBarcodeCard'
import { FlatSkuWeightPoolCard } from './FlatSkuWeightPoolCard'
import { FlatSkuShippingCard } from './FlatSkuShippingCard'
import { MergeProductDialog } from './MergeProductDialog'
import { notifyProductsChanged } from './productsBus'
import { isTenantAdmin } from '../auth/roles'
import { apiErrorText } from '../api/apiErrorText'

// ── Product Edit Page ────────────────────────────────────────────────────────
//
// Dedicated full page (not a slide-over) for creating/editing a product.
// "General" tab holds the shared data every provider needs (name, price,
// variants...). Additional tabs hold provider-specific values — only
// WooCommerce for now, one tab per connected integration eventually
// (Shopify, Lightspeed, ...), each mapping the same product to that
// channel's own fields without polluting the generic model.
//
// This component only composes: form state lives in useProductEditForm,
// each card is its own component.

interface ProductEditorProps {
  productId: string | null
  categories: Category[]
  onCreateCategory: (payload: { name: string }) => Promise<{ id: string; name: string }>
  onUpdateCategory: (id: string, payload: { name: string; parent_id?: string | null; target_markup_basis_points?: number | null }) => Promise<Category>
  onCreate: (payload: { name: string; description?: string; category_id?: string | null; status: ProductStatus; has_variants?: boolean; sync_variants_as_woo_variations?: boolean; tags?: string[] }) => Promise<Product>
  onCreateSimple: (payload: CreateSimpleProductPayload, key?: string) => Promise<ProductDetail>
  onUpdate: (id: string, payload: { name: string; slug?: string; description?: string; category_id?: string | null; status: ProductStatus; has_variants?: boolean; sync_variants_as_woo_variations?: boolean; tags?: string[] }) => Promise<Product>
  onClose: () => void
}

const MERGE_CHOOSING = 'choose'

export function ProductEditPage({ productId, categories, onCreateCategory, onUpdateCategory, onCreate, onCreateSimple, onUpdate, onClose }: ProductEditorProps) {
  const { token, user } = useAuth()
  const { t } = useTranslation('pms')
  // Adding a category and setting its margin are changes of their own.
  const canAddCategory = useCanWrite(actionRules('categories.create'))
  const canUpdateCategory = useCanWrite(actionRules('categories.update'))
  // A new product with variants is the product, then its variants and
  // their SKUs: each its own rule (#231).
  const canCreateWithVariants = useCanWrite(actionRules('products.createWithVariants'))
  const navigate = useNavigate()
  // ?merge=choose while picking the existing product, then ?merge=<its id>.
  const [mergeParam, setMergeParam] = useQueryString('merge', { history: 'push' })
  const mergeTargetId = mergeParam && mergeParam !== MERGE_CHOOSING ? mergeParam : null
  const { vatCodes, defaultVatCode, tenantSettings, rateFor } = useSkuTaxContext()
  const form = useProductEditForm({ token, productId, tenantSettings, onCreate, onCreateSimple, onUpdate })
  const { savedProductId, detail, fields, setField, sku, setSkuField, patchSku, currentSku, showFlatSKU } = form
  const connections = useChannelConnections(token)
  const [requestedTab, setActiveTab] = useQueryEnum<EditorTab>('tab', EDITOR_TABS, 'general')

  const tabAvailable: Record<EditorTab, boolean> = {
    general: true,
    woocommerce: !!(savedProductId && connections.woo),
    bol: !!(savedProductId && connections.bol),
  }
  const availableTabs = EDITOR_TABS.filter(tab => tabAvailable[tab])
  // ?tab= can name a channel tab this product doesn't have (stale link, or
  // connections still loading) -- show General rather than an empty page.
  const activeTab: EditorTab = availableTabs.includes(requestedTab) ? requestedTab : 'general'

  const taxRateForPreview = rateFor(sku.vatCodeId)
  const taxPreview = computeTaxPreview(
    sku.price.trim() === '' ? null : parsePriceToMinorUnits(sku.price), taxRateForPreview, tenantSettings?.prices_include_tax,
  )

  const handleAddCategory = async (name: string) => {
    try {
      const category = await onCreateCategory({ name })
      setField('categoryId', category.id)
      return true
    } catch (err) {
      form.setFormError(apiErrorText(err) ?? t('sidebar.createCategoryFailed'))
      return false
    }
  }

  return (
    <div className="flex flex-col h-full">
      <ProductEditHeader
        token={token} savedProductId={savedProductId} name={fields.name} showResync={!!connections.woo}
        saving={form.saving} saveDisabled={activeTab !== 'general'} onClose={onClose}
        onMerge={savedProductId && isTenantAdmin(user?.role) ? () => setMergeParam(MERGE_CHOOSING) : undefined}
      />

      {mergeParam && savedProductId && (
        <MergeProductDialog
          token={token ?? ''} duplicate={{ id: savedProductId, name: form.existing?.name ?? fields.name }} currency={sku.currency}
          targetId={mergeTargetId} onChooseTarget={id => setMergeParam(id ?? MERGE_CHOOSING)} onClose={() => setMergeParam(null)}
          onMerged={result => {
            notifyProductsChanged()
            navigate(`/products/${encodeURIComponent(result.target_product_id)}`, { replace: true })
          }}
        />
      )}

      <ProductEditorTabs tabs={availableTabs} active={activeTab} onSelect={setActiveTab} />

      {form.formError && (
        // Rendered here (shrink-0, above the scrolling form body) rather
        // than inline in the General tab -- a save error must be visible
        // without the user having to scroll past every FormCard to the
        // bottom of the page to notice the save silently failed.
        <div className="px-6 pt-3 shrink-0">
          <p className="text-xs text-danger bg-red-50 dark:bg-red-500/10 rounded-lg px-3 py-2">{form.formError}</p>
        </div>
      )}

      <div className="flex-1 overflow-y-auto">
        <div className={clsx('max-w-5xl mx-auto p-6', activeTab !== 'general' && 'hidden')}>
          <form id="product-general-form" onSubmit={form.handleSave}>
            <div className="grid grid-cols-1 lg:grid-cols-3 gap-5">
              {/* Main column */}
              <div className="lg:col-span-2 space-y-5">
                <ProductDetailsCard fields={fields} setField={setField} showSlug={!!savedProductId} />

                <FormCard title={t('media.title')}>
                  {savedProductId ? (
                    <MediaSection productId={savedProductId} />
                  ) : (
                    <p className="text-2xs text-ink-4">{t('media.saveFirst')}</p>
                  )}
                </FormCard>

                {detail.detail?.product && <ProductTranslationsCard product={detail.detail.product} />}

                {detail.detail?.product && (
                  <ProductLowStockCard product={detail.detail.product} weighed={isWeighedProduct(detail.detail.variants)} />
                )}

                {savedProductId && <ProductHistoryCard productId={savedProductId} />}

                <ProductVariantsCard
                  detail={detail} savedProductId={savedProductId} variantsMode={form.variantsMode}
                  showWooVariationsToggle={!!connections.woo}
                  syncVariantsAsWooVariations={form.syncVariantsAsWooVariations}
                  onSyncVariantsAsWooVariationsChange={form.setSyncVariantsAsWooVariations}
                  enablingVariants={form.enablingVariants} enableVariantsError={form.enableVariantsError}
                  onEnableVariants={form.handleEnableVariants} onDisableVariants={() => form.setVariantsMode(false)}
                  canEnableVariants={!!savedProductId || canCreateWithVariants}
                />

                {showFlatSKU && (
                  <FlatSkuPricingCard
                    form={sku} setField={setSkuField} currentSkuId={currentSku?.id ?? null}
                    vatCodes={vatCodes} defaultVatCode={defaultVatCode} taxPreview={taxPreview}
                  />
                )}

                {showFlatSKU && currentSku && (
                  <MarginInsightCard
                    skuId={currentSku.id} currency={sku.currency}
                    taxRateBasisPoints={taxRateForPreview?.rate_basis_points ?? null}
                    pricesIncludeTax={tenantSettings?.prices_include_tax ?? false}
                    draft={{
                      price: sku.price, salePrice: sku.salePrice,
                      savedPriceMinorUnits: currentSku.price_minor_units,
                      savedSalePriceMinorUnits: currentSku.sale_price_minor_units ?? null,
                    }}
                  />
                )}

                {showFlatSKU && currentSku && (
                  <SupplierCostsCard skuId={currentSku.id} inventoryCostMinorUnits={currentSku.inventory_cost_minor_units} />
                )}

                {showFlatSKU && currentSku && (
                  <PriceHistoryCard skuId={currentSku.id} currency={sku.currency} />
                )}

                {showFlatSKU && currentSku && (
                  <FlatSkuCasePackCard form={sku} setField={setSkuField} patch={patchSku} currentSkuId={currentSku.id} />
                )}

                {showFlatSKU && (
                  <FlatSkuScaleBarcodeCard form={sku} setField={setSkuField} currentSkuId={currentSku?.id ?? null} />
                )}

                {showFlatSKU && (
                  <FlatSkuWeightPoolCard
                    form={sku} patch={patchSku} currentSkuId={currentSku?.id ?? null}
                    token={token ?? ''} savedSku={currentSku} onPackagesCreated={form.handlePackagesCreated}
                  />
                )}

                {showFlatSKU && (
                  <FlatSkuShippingCard form={sku} setField={setSkuField} patch={patchSku} />
                )}

              </div>

              {/* Sidebar column */}
              <ProductSidebar
                productId={savedProductId ?? null}
                status={fields.status} onStatusChange={s => setField('status', s)}
                categoryId={fields.categoryId} onCategoryChange={id => setField('categoryId', id)}
                categories={categories} onAddCategory={canAddCategory ? handleAddCategory : undefined}
                onUpdateCategoryMargin={canUpdateCategory
                  ? (id, margin) => onUpdateCategory(id, { name: categories.find(c => c.id === id)!.name, target_markup_basis_points: margin })
                  : undefined}
              />
            </div>
          </form>
        </div>
        {activeTab === 'woocommerce' && savedProductId && connections.woo && (
          <div className="max-w-5xl mx-auto p-6">
            <ProductWooCommerceTab
              productId={savedProductId} connection={connections.woo} sku={currentSku}
              hasVariants={form.variantsMode} variants={detail.detail?.variants ?? []}
            />
          </div>
        )}
        {activeTab === 'bol' && savedProductId && connections.bol && (
          <div className="max-w-5xl mx-auto p-6">
            <ProductBolTab
              productId={savedProductId} connection={connections.bol} sku={currentSku} productName={form.existing?.name}
              hasVariants={form.variantsMode} variants={detail.detail?.variants ?? []}
              onSaveBarcode={async (skuId, newBarcode) => {
                const target = (detail.detail?.variants ?? []).flatMap(v => v.skus ?? []).find(s => s.id === skuId) ?? currentSku
                if (!target) return
                await detail.updateSKU(skuId, {
                  ...skuPassThroughPayload(target),
                  barcode: newBarcode || undefined,
                  vat_code_id: target.vat_code_id,
                })
              }}
            />
          </div>
        )}
      </div>
    </div>
  )
}
