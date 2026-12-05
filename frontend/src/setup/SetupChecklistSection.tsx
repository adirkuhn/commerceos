import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { SetupChecklistPanel } from './SetupChecklistPanel'
import { useSetupChecklist } from './useSetupChecklist'

// Settings > Company > Set-up checklist: always there, also once done or
// hidden from Today, with a way to bring it back.
export function SetupChecklistSection() {
  const { token, user } = useAuth()
  const { t } = useTranslation('setup')
  const admin = isTenantAdmin(user?.role)
  const { data, error, busy, run } = useSetupChecklist(token ?? '', admin)
  if (!admin) return <p className="text-sm text-ink-3">{t('adminOnly')}</p>
  if (!data) return error ? <p role="alert" className="text-sm text-danger">{error}</p> : null
  return <SetupChecklistPanel data={data} busy={busy} error={error} run={run} placement="settings" />
}
