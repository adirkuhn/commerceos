import type { TFunction } from 'i18next'
import type { TriggerSubject } from './types'

// triggerLabels names every trigger subject for the admin.
export const triggerLabels = (t: TFunction<'messages'>): Record<TriggerSubject, string> => ({
  'pms.product.deleted': t('trigger.productDeleted'),
  'storefront.order.placed': t('trigger.storefrontOrderPlaced'),
  'pms.category.changed': t('trigger.categoryChanged'),
  'pms.product.changed': t('trigger.productChanged'),
  'payments.refund.manual_review_required': t('trigger.refundReview'),
  'payments.refund.issued': t('trigger.refundIssued'),
  'integrations.connection.connected': t('trigger.integrationConnected'),
  'oms.sales_order.status_changed': t('trigger.orderStatusChanged'),
  'inventory.stock.changed': t('trigger.stockChanged'),
  'shipping.shipment.fulfillment_signal': t('trigger.shipmentUpdate'),
  'shipping.shipment.stage_reached': t('trigger.shipmentStage'),
  'inventory.stock.close_to_expiry_reported': t('trigger.stockCloseToExpiry'),
  'inventory.product_stock.low_reached': t('trigger.productStockLow'),
  'inventory.product_stock.out_reached': t('trigger.productStockOut'),
  'oms.sales_order.created': t('trigger.orderCreated'),
  'oms.sales_order.items_changed': t('trigger.itemsChanged'),
  'documents.invoice.email_due': t('trigger.invoiceDue'),
  'documents.invoice.email_paid': t('trigger.invoicePaid'),
  'documents.credit_note.email': t('trigger.creditNote'),
  'documents.invoice.email_reminder': t('trigger.invoiceReminder'),
  'documents.quote.email': t('trigger.quote'),
  'documents.quote.email_online': t('trigger.quoteOnline'),
  'documents.quote.email_signed': t('trigger.quoteSigned'),
  'documents.sales_order.email': t('trigger.orderDocument'),
  'storefront.customer.email_sign_in': t('trigger.signInLink'),
  'newsletter.subscriber.email_confirmation': t('trigger.newsletterConfirmation'),
  'customers.email_change.email_confirm': t('trigger.emailChangeConfirm'),
  'customers.email_change.email_changed': t('trigger.emailChangedNotice'),
  'customers.channel_contact.email_whatsapp_link': t('trigger.whatsAppLink'),
  'procurement.supplier_issues.email': t('trigger.supplierIssues'),
  'notifications.notification.email': t('trigger.staffNotification'),
})

