import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { SetupChecklistPanel } from './SetupChecklistPanel'
import { UnmappedMethodsNotice } from './UnmappedMethodsNotice'
import { useSetupChecklist } from './useSetupChecklist'

// The checklist on Today: for owners and admins, until every step is done
// or someone hides it. A payment method without a place for its money is
// told of on its own after that (#118).
export function SetupChecklistToday() {
  const { token, user } = useAuth()
  const show = isTenantAdmin(user?.role)
  const { data, error, busy, run } = useSetupChecklist(token ?? '', show)
  if (!show || !data) return null
  if (data.complete || data.dismissed_at) {
    const unmapped = data.items.some(i => i.step === 'payment_methods' && i.missing.includes('unmapped'))
    return unmapped ? <UnmappedMethodsNotice /> : null
  }
  return <SetupChecklistPanel data={data} busy={busy} error={error} run={run} placement="today" />
}
