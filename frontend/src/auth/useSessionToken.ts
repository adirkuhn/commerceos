import { useContext } from 'react'
import { AuthContext } from './authContextObject'

// useSessionToken is the signed-in session's token, or undefined outside
// the app's AuthProvider (the scanner app, tests).
export function useSessionToken(): string | undefined {
  return useContext(AuthContext)?.token ?? undefined
}
