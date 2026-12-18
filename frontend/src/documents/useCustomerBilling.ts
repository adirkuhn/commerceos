import { useEffect, useState } from 'react'
import { getCustomer } from '../customers/api'
import type { Customer } from '../customers/types'
import { showApiError } from '../components/common/errorToast'

// The picked customer in full, for its address block; null without one
// (or until it has loaded).
export function useCustomerBilling(token: string, id: string | null): Customer | null {
  const [customer, setCustomer] = useState<Customer | null>(null)
  useEffect(() => {
    setCustomer(null)
    if (!id) return
    let live = true
    getCustomer(token, id).then(c => { if (live) setCustomer(c) }).catch(showApiError)
    return () => { live = false }
  }, [token, id])
  return customer
}

// A customer's billing address as printed lines.
export function billingLines(c: Customer | null): string[] {
  const b = c?.billing
  if (!b) return []
  return [b.address_1 ?? '', b.address_2 ?? '', [b.postcode, b.city].filter(Boolean).join(' '), b.country ?? '']
}
