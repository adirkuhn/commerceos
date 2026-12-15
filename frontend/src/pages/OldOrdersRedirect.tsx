import { Navigate } from 'react-router-dom'
import { navItemToPath } from '../routes'

// /orders was a demo page with made-up orders; the real ones live under
// Sales Orders. Old links and bookmarks go on there.
export const OLD_ORDERS_PATH = '/orders'

export default function OldOrdersRedirect() {
  return <Navigate to={navItemToPath('sales-orders')} replace />
}
