import type { Supplier, SupplierDetails } from '../types'

export function emptyDetails(): SupplierDetails {
  return { address_1: '', address_2: '', postcode: '', city: '', vat_number: '', kvk_number: '', iban: '', bic: '' }
}

export function detailsOf(supplier: Supplier | null): SupplierDetails {
  return { ...emptyDetails(), ...supplier?.details }
}
