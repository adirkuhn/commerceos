import type { ReactNode } from 'react'
import { AuthContext } from '../auth/authContextObject'

// AsRole renders children inside a signed-in session with the given role,
// for pieces that offer more to some roles (an owner's user cards).
export function AsRole({ role, children }: { role: string; children: ReactNode }) {
  const value = {
    token: 'tok', isAuthenticated: true, login: () => {}, logout: () => {},
    user: { user_id: 'me', tenant_id: 't', role, exp: 0, iat: 0 },
  }
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
