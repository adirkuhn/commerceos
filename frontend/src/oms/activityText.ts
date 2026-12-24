import type { TFunction } from 'i18next'
import { providerLabel } from '../webhooks/providerLabel'
import { SHIPPING_PROVIDERS } from '../shipping/shippingProviders'

// activityText is an order activity (timeline, a user's activity) in the
// reader's language, by its type (backend domain/oms ActivityType*).
// Unknown types show the stored English summary.
export function activityText(t: TFunction<'orders'>, a: { activity_type: string; summary: string; metadata?: Record<string, unknown> }): string {
  switch (a.activity_type) {
    case 'marked_picked': return t('activity.markedPicked')
    case 'marked_paid': return t('activity.markedPaid')
    case 'refund_paid': return t('activity.refundPaid', { item: metaText(a.metadata, 'item_name') })
    case 'paid_by_invoice': return t('activity.paidByInvoice', { number: metaText(a.metadata, 'invoice_number') })
    case 'unpaid_by_invoice': return t('activity.unpaidByInvoice', { number: metaText(a.metadata, 'invoice_number') })
    case 'payment_removed': return metaText(a.metadata, 'invoice_number')
      ? t('activity.paymentRemovedWithInvoice', { number: metaText(a.metadata, 'invoice_number') })
      : t('activity.paymentRemoved')
    case 'myparcel_shipment_created': return t('activity.shipmentCreated', { provider: shippingProviderName(a.metadata) })
    case 'myparcel_shipment_failed': return t('activity.shipmentFailed', { provider: shippingProviderName(a.metadata) })
    case 'myparcel_shipment_cancelled': return t('activity.shipmentCancelled')
    case 'myparcel_order_exported': return t('activity.orderExported')
    case 'myparcel_order_export_failed': return t('activity.orderExportFailedLabelContinues')
    case 'myparcel_error': return t('activity.orderExportFailed')
    case 'invoice_by_rule': return t('activity.invoiceByRule', { rule: metaText(a.metadata, 'rule_name') })
    case 'invoice_rule_failed': return t('activity.invoiceRuleFailed', { rule: metaText(a.metadata, 'rule_name'), error: metaText(a.metadata, 'error') })
    case 'invoice_rule_held': return metaText(a.metadata, 'reason') === 'email_needs_settle'
      ? t('activity.invoiceRuleHeldUnsettled', { rule: metaText(a.metadata, 'rule_name') })
      : t('activity.invoiceRuleHeld', { rule: metaText(a.metadata, 'rule_name'), lines: metaNumber(a.metadata, 'lines') })
    case 'untaxed_lines_taxed': return t('activity.untaxedLinesTaxed', { lines: metaNumber(a.metadata, 'lines') })
    default: return a.summary
  }
}

// metaText is a text the activity's metadata carries, or "".
function metaText(metadata: Record<string, unknown> | undefined, key: string): string {
  const v = metadata?.[key]
  return typeof v === 'string' ? v : ''
}

// metaNumber is a number the activity's metadata carries, or 0.
function metaNumber(metadata: Record<string, unknown> | undefined, key: string): number {
  const v = metadata?.[key]
  return typeof v === 'number' ? v : 0
}

// The provider a shipment activity was recorded for. Activities from
// before PostNL existed carry none -- those were all MyParcel.
function shippingProviderName(metadata: Record<string, unknown> | undefined): string {
  const provider = metadata?.provider
  return providerLabel(typeof provider === 'string' && provider ? provider : SHIPPING_PROVIDERS.myparcel)
}
