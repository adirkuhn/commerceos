import { INTEGRATIONS_PATH } from '../integrations/integrationsPaths'

// The shipping addresses setting sits on the Integrations page; this anchor
// scrolls to it, so label flows can link straight there.
export const SHIPPING_ADDRESSES_ANCHOR = 'shipping-addresses'
export const SHIPPING_ADDRESSES_PATH = `${INTEGRATIONS_PATH}#${SHIPPING_ADDRESSES_ANCHOR}`

// The Shipping module's setup page (method mappings).
export const SHIPPING_SETUP_PATH = '/shipping'

// Opens the mapping dialog for one shop shipping method.
export function mapMethodPath(method: string): string {
  return `${SHIPPING_SETUP_PATH}?map=${encodeURIComponent(method)}`
}
