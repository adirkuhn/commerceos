import { describe, expect, it } from 'vitest'
import customersSpec from '../../../../backend/api/customers/openapi.yaml?raw'
import suppliersSpec from '../../../../backend/api/suppliers/openapi.yaml?raw'
import type { DuplicatePair, PartySummary } from '../types'

// Pins the hand-written types to both backend contracts: a field added,
// renamed or dropped on one side fails here.
function requiredFields(yaml: string, schema: string): string[] {
  const block = yaml.replace(/\r\n/g, '\n').split(`\n    ${schema}:\n`)[1] ?? ''
  const m = /\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)
  return m ? m[1].split(',').map(s => s.trim()).sort() : []
}

const party: Record<keyof PartySummary, true> = {
  id: true, name: true, email: true, phone: true, vat_number: true, kvk_number: true, iban: true, address: true,
  postcode: true, city: true, country: true, created_at: true, sources: true,
}
const pair: Record<keyof DuplicatePair<PartySummary>, true> = { keep: true, drop: true, reasons: true, strong: true }

describe('party duplicates contract', () => {
  it.each([
    ['customers', customersSpec, 'CustomerDuplicatePair'],
    ['suppliers', suppliersSpec, 'SupplierDuplicatePair'],
  ])('%s: the types have exactly the fields the spec requires', (_, spec, pairSchema) => {
    expect(Object.keys(party).sort()).toEqual(requiredFields(spec, 'PartySummary'))
    expect(Object.keys(pair).sort()).toEqual(requiredFields(spec, pairSchema))
  })

  it.each([
    ['customers', customersSpec],
    ['suppliers', suppliersSpec],
  ])('%s: the spec sends the reasons PartyDuplicates labels', (_, spec) => {
    const m = /\n {4}PartyReason:\n(?: {6}.*\n)*? {6}enum: \[([^\]]*)\]/.exec(spec.replace(/\r\n/g, '\n'))
    expect(m?.[1].split(',').map(s => s.trim()).sort()).toEqual(['email', 'iban', 'kvk', 'name', 'name_postcode', 'vat'])
  })
})
