import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { SenderBlock } from '../documents/DocumentBlocks'
import { MetaRow, Sheet, SheetCaption, SheetHead, SheetTotals, TotalRow } from '../documents/DocumentSheet'
import { channelLabel } from '../dashboard/widgets'
import { PaymentStatusBadge } from './PaymentStatusBadge'
import { SalesOrderLinesTable } from './lines/SalesOrderLinesTable'
import { useVatRates } from '../bookkeeping/useVatRates'
import { linesIncludeTax } from './lines/lineMoney'
import { addressesEqual } from './salesOrderDisplay'
import type { SalesOrder, SalesOrderLineChange, SalesOrderLineItem } from './types'
import { OrderAddress, OrderBillTo } from './OrderBillTo'

// A saved sales order drawn as its confirmation, as the customer gets it on
// paper: the shop's details, who it is billed (and, when elsewhere, shipped)
// to, the title and facts, the lines, the totals on their band, and the
// note. What the shop does with it sits beside the sheet, not on it; the
// customer is chosen on the sheet itself, in Bill to (onChangeCustomer).
export function OrderSheet({ token, order, lines, changesByLine, onChangeCustomer, children }: {
  token: string
  order: SalesOrder
  lines: SalesOrderLineItem[]
  changesByLine: Map<string, SalesOrderLineChange[]>
  onChangeCustomer?: (customerId: string) => Promise<unknown>
  // Under the lines, such as what picking or packing did not add.
  children?: ReactNode
}) {
  const { t } = useTranslation(['orders', 'common', 'documents'])
  const { formatDate } = useDateFormat()
  const currency = order.currency_code
  const shipElsewhere = !!order.shipping && !addressesEqual(order.billing, order.shipping)
  const title = `${t('documents:kind.order')} ${order.number}`
  // An order entered with prices including VAT totals that way too: the
  // total with VAT, then the VAT in it.
  const inclusive = linesIncludeTax(lines)
  const { rates, error: ratesError } = useVatRates(token)

  return (
    <Sheet label={t('documents:kind.order')}>
      <SheetHead
        sender={<SenderBlock token={token} />}
        title={title}
        recipient={
          <div className="grid gap-4 sm:grid-cols-2">
            <OrderBillTo token={token} order={order} onChangeCustomer={onChangeCustomer} />
            {shipElsewhere && (
              <section aria-label={t('detail.shipTo')}>
                <SheetCaption>{t('detail.shipTo')}</SheetCaption>
                <OrderAddress address={order.shipping} customerId={order.customer_id} />
              </section>
            )}
          </div>
        }
        meta={<>
          <MetaRow label={t('detail.orderDate')}><span className="inline-block py-1 text-ink">{formatDate(order.occurred_at)}</span></MetaRow>
          {order.customer_reference && <MetaRow label={t('detail.yourReference')}><span className="inline-block py-1 text-ink">{order.customer_reference}</span></MetaRow>}
          <MetaRow label={t('detail.channel')}><span className="inline-block py-1 text-ink">{channelLabel(order.source)}</span></MetaRow>
          <MetaRow label={t('detail.paymentFact')}><span className="inline-block py-1"><PaymentStatusBadge status={order.payment_status} /></span></MetaRow>
        </>}
      />
      <div className="space-y-2">
        <SalesOrderLinesTable lines={lines} changesByLine={changesByLine} currency={currency} rates={rates} />
        {ratesError !== null && <p role="alert" className="text-xs text-danger">{[t('detail.vatRatesFailed'), ratesError].filter(Boolean).join(' ')}</p>}
        {children}
      </div>
      <SheetTotals>
        <TotalRow label={t('detail.discount')}><Money minor={order.discount_total_minor_units} currency={currency} /></TotalRow>
        <TotalRow label={t('detail.shipping')}><Money minor={order.shipping_total_minor_units} currency={currency} /></TotalRow>
        {(order.fee_total_minor_units ?? 0) > 0 && (
          <TotalRow label={order.fee_label || t('form.feeLabel')}><Money minor={order.fee_total_minor_units ?? 0} currency={currency} /></TotalRow>
        )}
        {!inclusive && <TotalRow label={t('detail.vat')} testId="order-vat"><Money minor={order.tax_total_minor_units} currency={currency} /></TotalRow>}
        <TotalRow label={t(inclusive ? 'detail.totalInclVat' : 'common:fields.total')} grand testId="order-total"><Money minor={order.total_minor_units} currency={currency} /></TotalRow>
        {inclusive && <TotalRow label={t('detail.ofWhichVat')} testId="order-vat"><Money minor={order.tax_total_minor_units} currency={currency} /></TotalRow>}
      </SheetTotals>
      {order.customer_note && <p className="text-sm text-ink-2 whitespace-pre-line border-t border-line pt-4">{order.customer_note}</p>}
    </Sheet>
  )
}
