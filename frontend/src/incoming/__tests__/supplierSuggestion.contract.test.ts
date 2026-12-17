import { describe, expect, it } from 'vitest'
import incomingSpec from '../../../../backend/api/incoming/openapi.yaml?raw'
import type { SupplierSuggestion } from '../types'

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
