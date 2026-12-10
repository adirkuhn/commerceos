import { useEffect } from 'react'
import { X } from 'lucide-react'
import i18next from 'i18next'
import { useTranslation } from 'react-i18next'
import type { SalesOrder, SalesOrderLineItem, Address } from '../../oms/types'
import type { CompanyProfile } from '../../settings/company/types'
import { formatMoney } from '../../format/money'
import { useDateFormat } from '../../format/DateFormatProvider'
import { PrintSheet } from '../../components/print/PrintSheet'

// A company is addressed first, its contact person below as "Attn.".
function addressBlock(address?: Address): string[] {
  if (!address) return []
  const name = [address.first_name, address.last_name].filter(Boolean).join(' ')
  const recipient = address.company
    ? [address.company, name && i18next.t('orders:print.attn', { name })]
    : [name]
  return [
    ...recipient,
    address.address_1,
    address.address_2,
    [address.city, address.state, address.postcode].filter(Boolean).join(', '),
    address.country,
  ].filter((l): l is string => Boolean(l))
}

// The seller's lines as printed on the invoice; empty values are left out.
function sellerBlock(seller: CompanyProfile): string[] {
  const a = seller.address
  return [
    seller.legal_name,
    [a.street, a.house_number].filter(Boolean).join(' '),
    [a.postal_code, a.city].filter(Boolean).join(' '),
    seller.vat_number && i18next.t('orders:print.vat', { value: seller.vat_number }),
    seller.chamber_of_commerce && i18next.t('orders:print.coc', { value: seller.chamber_of_commerce }),
    seller.iban && i18next.t('orders:print.iban', { value: seller.iban }),
    seller.email,
    seller.phone,
  ].filter((l): l is string => Boolean(l))
}

interface InvoicePrintViewProps {
  order: SalesOrder
  lineItems: SalesOrderLineItem[]
  // The tenant's company profile; null when it hasn't been filled in.
  seller: CompanyProfile | null
  onClose: () => void
}

// Plain-HTML printable view, same zero-dependency approach as
// PickingListPrintView -- no PDF library, just Tailwind print: variants
// and the browser's own print dialog.
export function InvoicePrintView({ order, lineItems, seller, onClose }: InvoicePrintViewProps) {
  const { formatDate } = useDateFormat()
  const { t } = useTranslation(['orders', 'common'])
  useEffect(() => { window.print() }, [])

  const billing = addressBlock(order.billing)
  const shipping = addressBlock(order.shipping)

  return (
    <PrintSheet>
      <button aria-label={t('common:actions.close')}
        onClick={onClose}
        className="print:hidden fixed top-4 right-4 w-9 h-9 flex items-center justify-center rounded-lg bg-gray-100 hover:bg-gray-200 text-gray-600"
        title={t('common:actions.close')}
      >
        <X size={16} />
      </button>
      <div className="max-w-2xl mx-auto p-10 print:p-0 print:max-w-none text-gray-900">
        <div className="flex items-start justify-between mb-8">
          <div>
            <h1 className="text-2xl font-bold">{t('print.invoice')}</h1>
            {seller && seller.legal_name ? (
              <section aria-label={t('print.seller')} className="mt-3 text-sm">
                {sellerBlock(seller).map((l, i) => <p key={i} className={i === 0 ? 'font-medium' : 'text-gray-700'}>{l}</p>)}
              </section>
            ) : (
              <p className="print:hidden mt-3 text-sm text-amber-800 bg-amber-50 rounded-lg px-3 py-2">
                {t('print.noSeller')}
              </p>
            )}
          </div>
          <div className="text-right text-sm">
            <p className="font-medium">#{order.number || order.external_order_id}</p>
            <p className="text-gray-600">{formatDate(order.occurred_at)}</p>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-6 mb-8 text-sm">
          <div>
            <p className="font-medium mb-1">{t('print.billing')}</p>
            {billing.length === 0 ? <p className="text-gray-500">—</p> : billing.map((l, i) => <p key={i}>{l}</p>)}
          </div>
          <div>
            <p className="font-medium mb-1">{t('print.shipping')}</p>
            {shipping.length === 0 ? <p className="text-gray-500">—</p> : shipping.map((l, i) => <p key={i}>{l}</p>)}
          </div>
        </div>

        <table className="w-full text-sm border-collapse">
          <thead>
            <tr className="border-b-2 border-gray-900">
              <th className="text-left py-2">{t('common:fields.product')}</th>
              <th className="text-right py-2">{t('detail.qty')}</th>
              <th className="text-right py-2">{t('common:fields.price')}</th>
              <th className="text-right py-2">{t('common:fields.total')}</th>
            </tr>
          </thead>
          <tbody>
            {lineItems.map(li => (
              <tr key={li.id} className="border-b border-gray-300">
                <td className="py-2.5">{li.name}</td>
                <td className="py-2.5 text-right">{li.quantity}</td>
                <td className="py-2.5 text-right">{formatMoney(li.price_minor_units, order.currency_code)}</td>
                <td className="py-2.5 text-right font-medium">{formatMoney(li.total_minor_units, order.currency_code)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {/* The lines' prices are already after the order's discount. */}
        {order.discount_total_minor_units > 0 && (
          <p className="mt-1.5 text-right text-xs text-gray-600">
            {t('print.discountIncl', { amount: formatMoney(order.discount_total_minor_units, order.currency_code) })}
          </p>
        )}

        <div className="flex justify-end mt-4 print-keep">
          <div className="w-56 space-y-1 text-sm">
            <div className="flex justify-between text-gray-600">
              <span>{t('detail.shipping')}</span>
              <span>{formatMoney(order.shipping_total_minor_units, order.currency_code)}</span>
            </div>
            {(order.fee_total_minor_units ?? 0) !== 0 && (
              <div className="flex justify-between text-gray-600">
                <span>{order.fee_label || t('form.feeLabel')}</span>
                <span>{formatMoney(order.fee_total_minor_units ?? 0, order.currency_code)}</span>
              </div>
            )}
            <div className="flex justify-between text-gray-600">
              <span>{t('detail.tax')}</span>
              <span>{formatMoney(order.tax_total_minor_units, order.currency_code)}</span>
            </div>
            <div className="flex justify-between font-bold pt-1 border-t border-gray-900">
              <span>{t('common:fields.total')}</span>
              <span>{formatMoney(order.total_minor_units, order.currency_code)}</span>
            </div>
          </div>
        </div>
      </div>
    </PrintSheet>
  )
}
