// A pair of records that look like one stored twice, as a duplicates
// list returns it: keep is the one a merge keeps, drop the one it
// removes; reasons say what they share. Generic over the record shown,
// so every kind of record (customers, suppliers, later invoices or
// products) lists its duplicates the same way.
export interface DuplicatePair<T extends { id: string }> {
  keep: T
  drop: T
  reasons: string[]
  // strong: they share an identifier that tells them apart for sure; a
  // weak pair (only a name at one address, say) is for the shop to judge.
  strong: boolean
}

// A row of the side-by-side view: what a record shows for it.
export interface PairField<T> {
  key: string
  label: string
  value: (record: T) => string
}

// A customer or supplier as the duplicates list shows it.
export interface PartySummary {
  id: string
  name: string
  email: string
  phone: string
  vat_number: string
  kvk_number: string
  iban: string
  address: string
  postcode: string
  city: string
  country: string
  created_at: string
  sources: string[]
}
