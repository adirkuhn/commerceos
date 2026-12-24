import { describe, expect, it } from 'vitest'
import incomingSpec from '../../../../backend/api/incoming/openapi.yaml?raw'
import type { IncomingLine, ReadLine, SupplierSuggestion } from '../types'

// Pins the hand-written type to the backend contract.
function requiredFields(yaml: string, schema: string): string[] {
  const block = yaml.replace(/\r\n/g, '\n').split(`\n    ${schema}:\n`)[1] ?? ''
  const m = /\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)
  return m ? m[1].split(',').map(s => s.trim()).sort() : []
}

const suggestion: Record<keyof SupplierSuggestion, true> = { id: true, name: true }

describe('supplier suggestion contract', () => {
  it('has exactly the fields the spec requires', () => {
    expect(Object.keys(suggestion).sort()).toEqual(requiredFields(incomingSpec, 'SupplierSuggestion'))
  })
})

// The optional fields of a line, which the spec does not require.
const optionalLine = ['vat_code_id', 'ledger_account_id']
const line: Record<keyof IncomingLine, true> = { id: true, description: true, quantity_milli: true, unit_price_minor: true, unit_price: true,
  vat_code_id: true, vat_rate_basis_points: true, ledger_account_id: true, amount_minor: true }
const readLine: Record<keyof ReadLine, true> = { description: true, quantity_milli: true, unit_price_minor: true, unit_price: true,
  vat_code_id: true, vat_rate_basis_points: true, ledger_account_id: true, amount_minor: true }

describe('line contract', () => {
  it('has the fields the spec requires, the exact unit price among them', () => {
    const required = (o: object) => Object.keys(o).filter(k => !optionalLine.includes(k)).sort()
    expect(required(line)).toEqual(requiredFields(incomingSpec, 'Line'))
    expect(required(readLine)).toEqual(requiredFields(incomingSpec, 'ReadLine'))
  })
})
