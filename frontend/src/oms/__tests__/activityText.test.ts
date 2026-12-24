import { describe, it, expect } from 'vitest'
import i18next from 'i18next'
import { activityText } from '../activityText'

const t = (lng: string) => i18next.getFixedT(lng, 'orders')

describe('activityText', () => {
  it('names every known activity in the reader’s language', () => {
    const nl = t('nl')
    for (const type of ['marked_picked', 'myparcel_shipment_created', 'myparcel_shipment_failed', 'myparcel_shipment_cancelled',
      'myparcel_order_exported', 'myparcel_order_export_failed', 'myparcel_error', 'marked_paid', 'paid_by_invoice', 'unpaid_by_invoice', 'payment_removed', 'refund_paid']) {
      const text = activityText(nl, { activity_type: type, summary: 'English summary' })
      expect(text, type).not.toBe('English summary')
      expect(text, type).not.toMatch(/^activity\./)
    }
    expect(activityText(t('en'), { activity_type: 'marked_picked', summary: 'x' })).toBe('Marked as picked')
  })

  it('says a rule kept the invoice as draft for lines at 0% VAT', () => {
    expect(activityText(t('en'), { activity_type: 'invoice_rule_held', summary: 'x', metadata: { rule_name: 'POS', lines: 2 } }))
      .toBe('Rule “POS” kept the invoice as draft: 2 line(s) at 0% VAT')
    expect(activityText(t('nl'), { activity_type: 'invoice_rule_held', summary: 'x', metadata: { rule_name: 'POS', lines: 2 } })).toContain('0% btw')
  })

  it('says a rule kept a paid order\'s invoice as draft rather than email it asking to be paid (#205)', () => {
    const held = { activity_type: 'invoice_rule_held', summary: 'x', metadata: { rule_name: 'Woo', invoice_id: 'i', reason: 'email_needs_settle' } }
    expect(activityText(t('en'), held)).toBe('Rule “Woo” kept the invoice as draft: it emails without recording the payment, and the order is paid')
    expect(activityText(t('nl'), held)).toContain('betaald')
  })

  it('says the till charged no VAT on lines that were taxed', () => {
    expect(activityText(t('en'), { activity_type: 'untaxed_lines_taxed', summary: 'x', metadata: { lines: 2 } }))
      .toBe("The till charged no VAT on 2 line(s): taxed at the product's VAT code, else the shop's default. Check the till's tax settings.")
    expect(activityText(t('nl'), { activity_type: 'untaxed_lines_taxed', summary: 'x', metadata: { lines: 2 } })).toContain('2')
  })

  it('names the invoice that paid the order', () => {
    const en = t('en')
    const metadata = { invoice_id: 'inv-1', invoice_number: '2026-0001' }
    expect(activityText(en, { activity_type: 'marked_paid', summary: 'x' })).toBe('Marked as paid')
    expect(activityText(en, { activity_type: 'paid_by_invoice', summary: 'x', metadata })).toBe('Paid through invoice 2026-0001')
    expect(activityText(en, { activity_type: 'unpaid_by_invoice', summary: 'x', metadata })).toBe('Payment on invoice 2026-0001 removed: awaiting payment again')
  })

  it('names the shipping provider the label was made with', () => {
    const en = t('en')
    expect(activityText(en, { activity_type: 'myparcel_shipment_created', summary: 'x', metadata: { provider: 'postnl' } })).toBe('Shipment created via PostNL')
    expect(activityText(en, { activity_type: 'myparcel_shipment_failed', summary: 'x', metadata: { provider: 'postnl' } })).toBe('Failed to create PostNL shipment')
    expect(activityText(t('nl'), { activity_type: 'myparcel_shipment_created', summary: 'x', metadata: { provider: 'postnl' } })).toBe('Zending aangemaakt via PostNL')
  })

  it('older shipment activities without a provider were MyParcel', () => {
    expect(activityText(t('en'), { activity_type: 'myparcel_shipment_created', summary: 'x', metadata: {} })).toBe('Shipment created via MyParcel')
    expect(activityText(t('en'), { activity_type: 'myparcel_shipment_failed', summary: 'x' })).toBe('Failed to create MyParcel shipment')
  })

  it('names the order -> invoice rule that made or failed the invoice', () => {
    expect(activityText(t('en'), { activity_type: 'invoice_by_rule', summary: 'x', metadata: { rule_name: 'POS sales' } }))
      .toBe('Invoice made by rule “POS sales”')
    expect(activityText(t('nl'), { activity_type: 'invoice_rule_failed', summary: 'x', metadata: { rule_name: 'Woo', error: 'no email' } }))
      .toBe('Regel “Woo” kon de factuur niet afronden: no email')
  })

  it('shows the stored summary for an unknown activity', () => {
    expect(activityText(t('nl'), { activity_type: 'something_new', summary: 'Stored' })).toBe('Stored')
  })

  it('says the payment was removed, and the invoice payment that went with it (#282)', () => {
    const en = t('en')
    expect(activityText(en, { activity_type: 'payment_removed', summary: 'x' })).toBe('Payment removed: awaiting payment again')
    expect(activityText(en, { activity_type: 'payment_removed', summary: 'x', metadata: { invoice_id: 'inv-1', invoice_number: '2026-0007' } }))
      .toBe('Payment removed, with its payment on invoice 2026-0007: awaiting payment again')
  })

  it('names the item a refund was paid back for', () => {
    expect(activityText(t('en'), { activity_type: 'refund_paid', summary: 'x', metadata: { item_name: 'Product B' } }))
      .toBe('Refund for Product B paid back')
  })
})
