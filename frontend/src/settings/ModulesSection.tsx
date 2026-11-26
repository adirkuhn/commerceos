import { useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useModules } from '../modules/ModulesProvider'
import type { ModuleId, ModuleState } from '../modules/modules'

// Same roles as the backend's RequireRoleForWrites on the settings routes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

// Settings > Modules: which parts of CommerceOS the shop uses. Every module
// can be turned off; each says what it needs and what needs it. Turning a
// module off takes its pages out of the menu, search and shortcuts, and its
// API answers as if it were not there. Data stays.
export function ModulesSection() {
  const { t } = useTranslation(['settings', 'common'])
  const { user } = useAuth()
  const { modules, setEnabled } = useModules()
  const isOn = (id: ModuleId) => modules?.some(x => x.id === id && x.enabled) ?? false
  // "Sales", "Sales and Buying", "Sales, Buying and Reports".
  const list = (names: string[]) => names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} ${t('modules.and')} ${names[names.length - 1]}`
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [busy, setBusy] = useState<ModuleId | null>(null)
  const [error, setError] = useState('')

  async function toggle(m: ModuleState) {
    setError('')
    // Say what has to change first, rather than letting the server refuse.
    const blockers = m.enabled
      ? m.needed_by.filter(id => isOn(id))
      : m.requires.filter(id => !isOn(id))
    if (blockers.length > 0) {
      const modules = list(blockers.map(name))
      setError(m.enabled ? t('modules.turnOffFirst', { modules }) : t('modules.turnOnFirst', { modules }))
      return
    }
    setBusy(m.id)
    try {
      await setEnabled(m.id, !m.enabled)
    } catch (e) {
      setError(apiErrorText(e) ?? t('modules.saveFailed'))
    } finally {
      setBusy(null)
    }
  }

  const name = (id: ModuleId) => t(`modules.name.${id}`)

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('modules.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{t('modules.intro')}</p>
        {!canEdit && <p className="mt-2 text-xs text-ink-3">{t('modules.readOnly')}</p>}
        {error && <p role="alert" className="mt-2 text-sm text-danger">{error}</p>}
      </div>

      {modules === null ? (
        <p className="text-sm text-ink-4">{t('common:status.loading')}</p>
      ) : (
        <ul className="bg-raised rounded-xl border border-line divide-y divide-line">
          {modules.map(m => {
            const label = name(m.id)
            return (
              <li key={m.id} className="flex items-center gap-4 px-4 py-3">
                <div className="flex-1 min-w-0">
                  <p className="text-sm font-medium text-ink">{label}</p>
                  <p className="text-xs text-ink-4 mt-0.5">{t(`modules.text.${m.id}`)}</p>
                  {m.requires.length > 0 && (
                    <p className="text-2xs text-ink-4 mt-1">{t('modules.requires', { modules: m.requires.map(name).join(', ') })}</p>
                  )}
                  {m.needed_by.length > 0 && (
                    <p className="text-2xs text-ink-4 mt-0.5">{t('modules.neededBy', { modules: m.needed_by.map(name).join(', ') })}</p>
                  )}
                </div>
                <button
                    type="button"
                    role="switch"
                    aria-checked={m.enabled}
                    aria-label={label}
                    disabled={!canEdit || busy !== null}
                    onClick={() => toggle(m)}
                    className={clsx(
                      'relative w-9 h-5 rounded-full shrink-0 transition-colors disabled:opacity-50',
                      m.enabled ? 'bg-accent-solid' : 'bg-line',
                    )}
                  >
                    <span className={clsx(
                      'absolute top-0.5 left-0.5 w-4 h-4 rounded-full bg-white transition-transform',
                      m.enabled ? 'translate-x-4' : 'translate-x-0',
                    )} />
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
