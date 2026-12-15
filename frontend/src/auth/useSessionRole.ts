import { useContext } from 'react'
import { AuthContext } from './authContextObject'

// useSessionRole is the signed-in session's role, or undefined outside
// the app's AuthProvider (the scanner app, tests).
export function useSessionRole(): string | undefined {
  return useContext(AuthContext)?.user?.role ?? undefined
}
