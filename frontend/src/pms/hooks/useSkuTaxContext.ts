import { useAuth } from '../../auth/AuthContext'
import { useSalesVatCodes } from '../../bookkeeping/useSalesVatCodes'
import { useTenantSettings } from '../../settings/hooks/useTenantSettings'
import { resolveSkuVatCode } from '../skuTax'

// Everything a SKU editor needs to show tax: the shop's sales VAT codes
// (for a picker), the default one, its settings (currency,
// prices_include_tax), and the code a SKU is sold at.
export function useSkuTaxContext() {
  const { token } = useAuth()
  const { codes: vatCodes, defaultCode: defaultVatCode } = useSalesVatCodes(token ?? '')
  const { settings: tenantSettings } = useTenantSettings(token ?? '')
  const rateFor = (vatCodeId: string | null | undefined) => resolveSkuVatCode(vatCodes, vatCodeId)
  return { vatCodes, defaultVatCode, tenantSettings, rateFor }
}
