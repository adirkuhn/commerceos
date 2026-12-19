import { useEffect, useRef, useState } from 'react'
import { UserPlus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { getCustomer } from '../../customers/api'
import { CustomerPicker } from '../../customers/CustomerPicker'
import type { ContactPerson, Customer } from '../../customers/types'
import { useContactPersons } from '../../customers/hooks/useContactPersons'
import { NewCustomerDialog } from './NewCustomerDialog'
import { customerName } from '../../customers/identity/customerIdentity'
import { AddressBlock } from '../../documents/DocumentBlocks'
import type { Address } from '../types'

// The name an order is billed to: the company, else the person.
function billingName(b: Address): string {
  return b.company || [b.first_name, b.last_name].filter(Boolean).join(' ')
}

// The address under that name: the person (for a company), the street, the
// town, the country and the email.
function addressLines(b: Address): string[] {
  const person = b.company ? [b.first_name, b.last_name].filter(Boolean).join(' ') : ''
  return [person, b.address_1 ?? '', b.address_2 ?? '', [b.postcode, b.city].filter(Boolean).join(' '), b.country ?? '', b.email ?? '']
}

const displayName = (c: Customer) => customerName(c) || c.billing?.phone || c.id

// Who the order is for, at the head of its sheet: picks an existing
// customer or creates one; the page copies its addresses.
// For a company it also picks who the order is for (onContactPerson): its
// first contact person, or the one chosen.
export function OrderCustomerCard({ token, customer, billing = {}, onEditAddress, onChange, onContactPerson, current }: {
  token: string
  customer: Customer | null
  // The order's billing address, shown as the customer's address block.
  billing?: Address
  // Opens the address fields to change it for this order only.
  onEditAddress?: () => void
  onChange: (c: Customer | null) => void
  onContactPerson?: (p: ContactPerson | null) => void
  // The billing name of an order being edited: its customer's contact
  // persons load with that one selected, and nothing is filled in.
  current?: { first_name?: string; last_name?: string }
}) {
  const { t } = useTranslation(['orders', 'customers', 'documents'])
  const [creating, setCreating] = useState(false)
  // Adding a customer from here is the customers' own rule.
  const canAddCustomer = useCanWrite(actionRules('customers.create'))
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const company = customer?.customer_type === 'company'
  const contacts = useContactPersons(token, company && onContactPerson ? customer?.id ?? null : null)
  const [contactId, setContactId] = useState('')

  // A newly loaded company starts on its main (first) contact person --
  // except the edited order's own customer, which shows who the order is
  // addressed to.
  const keep = useRef(current)
  const keptCustomer = useRef(customer?.id)
  const firstContact = contacts.persons[0]
  useEffect(() => {
    if (!firstContact) return
    if (keep.current && customer?.id === keptCustomer.current) {
      const { first_name = '', last_name = '' } = keep.current
      keep.current = undefined
      setContactId(contacts.persons.find(p => p.first_name === first_name && p.last_name === last_name)?.id ?? '')
      return
    }
    setContactId(firstContact.id)
    onContactPerson?.(firstContact)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [firstContact?.id])

  function chooseContact(id: string) {
    setContactId(id)
    onContactPerson?.(contacts.persons.find(p => p.id === id) ?? null)
  }

  async function pick(id: string) {
    setLoading(true)
    setError('')
    try {
      onChange(await getCustomer(token, id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('detail.customerChangeFailed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <p className="text-2xs font-medium caps-label text-ink-4">{t('form.billTo')}</p>
        {!customer && canAddCustomer && (
          <button type="button" onClick={() => setCreating(true)} className="flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
            <UserPlus size={12} /> {t('form.newCustomer')}
          </button>
        )}
      </div>
      {customer ? (
        <AddressBlock name={billingName(billing) || displayName(customer)} customerId={customer.id} lines={addressLines(billing)} onChange={() => onChange(null)}>
          {onEditAddress && (
            <button type="button" onClick={onEditAddress} className="text-accent hover:underline">{t('documents:contact.editAddress')}</button>
          )}
        </AddressBlock>
      ) : null}
      {customer && company && contacts.persons.length > 0 && (
        <label className="block text-2xs font-medium text-ink-4 caps-label">
          {t('form.contactPerson')}
          <select value={contactId} onChange={e => chooseContact(e.target.value)}
            className="mt-1 w-full px-2.5 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus normal-case">
            {contactId === '' && <option value="">—</option>}
            {contacts.persons.map(p => (
              <option key={p.id} value={p.id}>{[p.first_name, p.last_name].filter(Boolean).join(' ')}{p.role ? ` — ${p.role}` : ''}</option>
            ))}
          </select>
        </label>
      )}
      {contacts.error && <p role="alert" className="text-2xs text-danger">{contacts.error}</p>}
      {customer ? null : (
        <div className="space-y-1.5">
          <CustomerPicker token={token} value={null} onChange={c => { if (c) void pick(c.id) }} />
          <p className="text-2xs text-ink-4">{loading ? t('form.loadingCustomer') : t('form.noCustomer')}</p>
        </div>
      )}
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      {creating && <NewCustomerDialog token={token} onClose={() => setCreating(false)} onCreated={c => { setCreating(false); onChange(c) }} />}
    </div>
  )
}
