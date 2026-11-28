import { useCompanyProfile } from '../settings/company/useCompanyProfile'

/** How the shop signs its emails: its trading name, else its legal name. */
export function useCompanyName(token: string): string {
  const { profile } = useCompanyProfile(token)
  return profile?.trading_name || profile?.legal_name || ''
}
