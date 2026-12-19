import { describe, expect, it } from 'vitest'
import actions from '../actionRules.json'
import { actionRules, type Action } from '../actionRules'
import { expectWritesCoveredBy } from '../../test/actionWrites'

// The admin's actions for read-only users (#222). The backend test
// TestEveryAdminActionIsCoveredByItsRules sends every route listed here
// as a read-only user holding the action's rules.
describe('actionRules.json', () => {
  it('lists rules and write routes in the backend\'s forms', () => {
    for (const [name, a] of Object.entries(actions)) {
      expect(a.button, name).not.toBe('')
      expect(a.rules.length, name).toBeGreaterThan(0)
      for (const rule of a.rules) expect(rule, name).toMatch(/^[a-z]+\.[a-z_]+\.[a-z_]+$/)
      for (const route of a.routes) expect(route, name).toMatch(/^(POST|PUT|PATCH|DELETE) \/api\/v1\/\S+$/)
    }
  })

  it('needs the update rule too where the new record then saves itself as it is typed', () => {
    expect(actionRules('invoices.create')).toEqual(['oms.invoices.create', 'oms.invoices.update'])
    expect(actionRules('incoming.new')).toEqual(['finance.incoming_documents.create', 'finance.incoming_documents.update'])
  })

  it('fails an action that calls a route it does not list', () => {
    const action: Action = 'products.create'
    expect(() => expectWritesCoveredBy(action, ['POST /api/v1/pms/products', 'POST /api/v1/pms/variants/v1/skus'])).not.toThrow()
    expect(() => expectWritesCoveredBy(action, ['POST /api/v1/pms/products', 'PATCH /api/v1/pms/skus/s1'])).toThrow(/missing from/)
    expect(() => expectWritesCoveredBy(action, [])).toThrow()
  })
})
