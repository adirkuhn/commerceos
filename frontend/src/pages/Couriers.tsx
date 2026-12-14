import { Navigate, useLocation } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { subPathSegments } from '../routes'
import { CourierList } from '../deliveries/couriers/CourierList'
import { CourierForm } from '../deliveries/couriers/CourierForm'
import { CourierStatementView } from '../deliveries/couriers/CourierStatementView'
import { PayoutView } from '../deliveries/couriers/PayoutView'
import { useCourier, useCouriers, usePayout } from '../deliveries/couriers/useCouriers'
import { payoutPath } from '../deliveries/couriers/PayoutList'

// The people and companies who deliver the shop's orders, and what they
// are owed: /couriers (list), /couriers/new, /couriers/:id (deliveries and
// pay for a period), /couriers/:id/edit, /couriers/:id/payouts/:payoutId
// (one payment); /couriers/payouts/:payoutId, a payment's short link, goes
// on to its page under its courier.
export default function Couriers() {
  const { token, user } = useAuth()
  const canEdit = isTenantAdmin(user?.role)
  const [first, second, third] = subPathSegments(useLocation().pathname, '/couriers')

  if (first === 'new') return <CourierForm token={token ?? ''} courier={null} canEdit={canEdit} />
  if (first === 'payouts' && second) return <PayoutRedirect token={token ?? ''} payoutId={second} />
  if (first && second === 'payouts' && third) {
    return <PayoutView key={third} token={token ?? ''} courierId={first} payoutId={third} canEdit={canEdit} />
  }
  if (first && second === 'edit') return <EditCourier token={token ?? ''} courierId={first} canEdit={canEdit} />
  if (first) return <CourierStatementView key={first} token={token ?? ''} courierId={first} canEdit={canEdit} />
  return <CourierListPage token={token ?? ''} canEdit={canEdit} />
}

function CourierListPage({ token, canEdit }: { token: string; canEdit: boolean }) {
  const { data, loading, error } = useCouriers(token)
  return <CourierList couriers={data} loading={loading} error={error} canEdit={canEdit} />
}

function PayoutRedirect({ token, payoutId }: { token: string; payoutId: string }) {
  const { data, error } = usePayout(token, payoutId)
  if (error) return <p role="alert" className="p-5 text-xs text-danger">{error}</p>
  if (!data) return null
  return <Navigate replace to={payoutPath(data.courier_id, data.id)} />
}

function EditCourier({ token, courierId, canEdit }: { token: string; courierId: string; canEdit: boolean }) {
  const { data, error } = useCourier(token, courierId)
  if (error) return <p role="alert" className="p-5 text-xs text-danger">{error}</p>
  if (!data) return null
  return <CourierForm key={data.id} token={token} courier={data} canEdit={canEdit} />
}
