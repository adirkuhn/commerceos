// The tenant admin roles (owner, admin, super admin) -- mirrors the
// backend's tenant.IsTenantAdmin. Only decides what the UI offers; the
// backend enforces.
const TENANT_ADMIN_ROLES = new Set(['super_admin', 'customer_owner', 'customer_admin'])

export function isTenantAdmin(role: string | undefined): boolean {
  return role !== undefined && TENANT_ADMIN_ROLES.has(role)
}

// The shop's owner (or a super admin acting as one).
export function isTenantOwner(role: string | undefined): boolean {
  return role === 'customer_owner' || role === 'super_admin'
}

// customer_user only reads unless an owner grants it rules; the backend's
// role guard refuses its other writes (READ_ONLY_ROLE), so the UI leaves
// out the actions it would only be refused.
export function isReadOnlyRole(role: string | undefined): boolean {
  return role === 'customer_user'
}
