import { describe, expect, it } from 'vitest'
import customersSpec from '../../../../../backend/api/customers/openapi.yaml?raw'
import type { CompanyNameCandidate } from '../../types'

// Pins the hand-written type to the backend contract.
function requiredFields(yaml: string, schema: string): string[] {
  const block = yaml.replace(/\r\n/g, '\n').split(`\n    ${schema}:\n`)[1] ?? ''
  const m = /\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)
  return m ? m[1].split(',').map(s => s.trim()).sort() : []
}

const candidate: Record<keyof CompanyNameCandidate, true> = {
  id: true, customer_type: true, client_number: true, display_name: true, email: true, billing_company: true,
}

describe('company names from billing contract', () => {
  it('the type has exactly the fields the spec requires', () => {
    expect(Object.keys(candidate).sort()).toEqual(requiredFields(customersSpec, 'CompanyNameCandidate'))
  })
})
