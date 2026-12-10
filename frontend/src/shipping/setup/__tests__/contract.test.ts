import { describe, expect, it } from 'vitest'
import spec from '../../../../../backend/api/shippingsetup/openapi.yaml?raw'
import type { Carrier, MethodMapping, MethodMappingInput, ShippingProvider } from '../types'

// Pins the hand-written types to the backend OpenAPI contract: a field
// added, renamed or dropped on one side fails here.
function requiredFields(yaml: string, schema: string): string[] {
  const block = yaml.replace(/\r\n/g, '\n').split(`\n    ${schema}:\n`)[1] ?? ''
  const m = /\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)
  return m ? m[1].split(',').map(s => s.trim()).sort() : []
}

const carrier: Record<keyof Carrier, true> = { key: true, name: true, built_in: true }
const provider: Record<keyof ShippingProvider, true> = { id: true, kind: true, store_url: true, enabled: true, carriers: true }
const mapping: Record<keyof MethodMapping, true> = { id: true, shipping_method: true, carrier: true, providers: true, created_at: true, updated_at: true }
const mappingInput: Record<keyof MethodMappingInput, true> = { shipping_method: true, carrier: true, providers: true }

describe('shipping setup contract', () => {
  it.each([
    ['Carrier', carrier],
    ['Provider', provider],
    ['MethodMapping', mapping],
    ['MethodMappingInput', mappingInput],
  ])('%s has exactly the fields the spec requires', (schema, sample) => {
    expect(Object.keys(sample).sort()).toEqual(requiredFields(spec, schema))
  })

  it('the suggestion always says whether the method is mapped', () => {
    expect(requiredFields(spec, 'Suggestion')).toEqual(['mapped'])
  })
})
