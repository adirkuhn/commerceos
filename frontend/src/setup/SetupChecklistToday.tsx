import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { SetupChecklistPanel } from './SetupChecklistPanel'
import { useSetupChecklist } from './useSetupChecklist'

// The checklist on Today: for owners and admins, until every step is done
// or someone hides it.
export function SetupChecklistToday() {
  const { token, user } = useAuth()
  const show = isTenantAdmin(user?.role)
  const { data, error, busy, run } = useSetupChecklist(token ?? '', show)
  if (!show || !data || data.complete || data.dismissed_at) return null
  return <SetupChecklistPanel data={data} busy={busy} error={error} run={run} placement="today" />
}
