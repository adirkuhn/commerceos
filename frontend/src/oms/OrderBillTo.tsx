import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { CustomerPicker, type PickedCustomer } from '../customers/CustomerPicker'
import { SheetCaption } from '../documents/DocumentSheet'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { EntityLink } from '../entities/EntityLink'
import type { Address, SalesOrder } from './types'

// An address on the order's sheet. Its first line (the company, else the
// person) names the customer: a link to them when the order has one.
// withEmail adds the address's email, the order's contact.
export function OrderAddress({ address, customerId, link = false, withEmail = false }: {
  address?: Address
  customerId?: string | null
  link?: boolean
  withEmail?: boolean
}) {
  if (!address) return <p className="text-sm text-ink-4">—</p>
  const name = [address.first_name, address.last_name].filter(Boolean).join(' ')
  const lines = [
    address.company,
    name,
    address.address_1,
    address.address_2,
    [address.postcode, address.city].filter(Boolean).join(' '),
    address.state,
    address.country,
    withEmail ? address.email : '',
  ].filter(Boolean) as string[]
  if (lines.length === 0) return <p className="text-sm text-ink-4">—</p>
  const [first, ...rest] = lines
  return (
    <address className="not-italic text-sm leading-relaxed text-ink-2">
      <span className="block font-medium text-ink">
        {customerId && link
          ? <EntityLink type="customer" id={customerId} className="hover:underline">{first}</EntityLink>
          : <EntityHoverCard type="customer" id={customerId}>{first}</EntityHoverCard>}
      </span>
      {rest.map((line, i) => <span key={i} className="block">{line}</span>)}
    </address>
  )
}

// Who the order is billed to, on its sheet. The customer is chosen right
// here: Change (or Choose a customer) opens the search under the address,
// and a pick is saved at once -- its addresses replace the order's.
// Without onChangeCustomer the address is only shown.
export function OrderBillTo({ token, order, onChangeCustomer }: {
  token: string
  order: SalesOrder
  onChangeCustomer?: (customerId: string) => Promise<unknown>
}) {
  const { t } = useTranslation(['orders', 'common', 'documents'])
  const [picking, setPicking] = useState(false)
  const [picked, setPicked] = useState<PickedCustomer | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  function close() {
    setPicking(false)
    setPicked(null)
    setError('')
  }

  async function pick(customer: PickedCustomer | null) {
    setPicked(customer)
    setError('')
    if (!customer || !onChangeCustomer) return
    setSaving(true)
    try {
      await onChangeCustomer(customer.id)
      close()
    } catch (e) {
      setPicked(null)
      setError(apiErrorText(e) ?? t('detail.customerChangeFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <section aria-label={t('detail.billTo')}>
      <SheetCaption>{t('detail.billTo')}</SheetCaption>
      {picking ? (
        <div className="space-y-2" aria-busy={saving || undefined}>
          <CustomerPicker token={token} value={picked} onChange={pick} />
          <p className="text-2xs text-ink-4">{saving ? t('detail.savingCustomer') : t('detail.chooseCustomerHint')}</p>
          {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
          <button type="button" onClick={close} disabled={saving} className="text-2xs text-accent hover:underline disabled:opacity-40">
            {t('common:actions.cancel')}
          </button>
        </div>
      ) : (
        <div className="space-y-1">
          <OrderAddress address={order.billing} customerId={order.customer_id} link withEmail />
          {order.billing?.vat_number && (
            <p className="text-sm text-ink-2">{t('detail.vatNumber', { number: order.billing.vat_number })}</p>
          )}
          {onChangeCustomer && (
            <button type="button" onClick={() => setPicking(true)} className="text-2xs text-accent hover:underline">
              {order.customer_id ? t('documents:contact.change') : t('detail.chooseCustomer')}
            </button>
          )}
        </div>
      )}
    </section>
  )
}
