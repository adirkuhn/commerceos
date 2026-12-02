import { createContext } from 'react'
import type { AuthContextValue } from './AuthContext'

// The session's React context, apart from AuthContext.tsx so that shared
// pieces can read the session when there is one (see useSessionToken)
// without depending on the provider module.
export const AuthContext = createContext<AuthContextValue | null>(null)
