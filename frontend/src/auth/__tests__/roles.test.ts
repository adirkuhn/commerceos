import { describe, it, expect } from 'vitest'
import { isReadOnlyRole, isTenantAdmin } from '../roles'

describe('isTenantAdmin', () => {
  it('is true for owners, admins and super admins only', () => {
    expect(isTenantAdmin('customer_owner')).toBe(true)
    expect(isTenantAdmin('customer_admin')).toBe(true)
    expect(isTenantAdmin('super_admin')).toBe(true)
    expect(isTenantAdmin('customer_user')).toBe(false)
    expect(isTenantAdmin(undefined)).toBe(false)
  })
})


describe('isReadOnlyRole', () => {
  it('is true for customer_user only', () => {
    expect(isReadOnlyRole('customer_user')).toBe(true)
    expect(isReadOnlyRole('customer_owner')).toBe(false)
    expect(isReadOnlyRole('customer_admin')).toBe(false)
    expect(isReadOnlyRole('super_admin')).toBe(false)
    expect(isReadOnlyRole(undefined)).toBe(false)
  })
})
