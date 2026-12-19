import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { apiErrorText } from '../../api/apiErrorText'
import type { PermissionRule } from '../types'

const SYSTEMS = [
  'pms', 'oms', 'wms', 'buying', 'contacts', 'shipping', 'deliveries', 'finance',
  'marketing', 'messages', 'settings', 'integrations', 'iam', 'assistant', 'storefront', 'platform',
] as const
type System = typeof SYSTEMS[number]

const ACTIONS = ['create', 'update', 'delete'] as const
type Action = typeof ACTIONS[number]

function words(s: string): string {
  const w = s.replace(/_/g, ' ')
  return w.charAt(0).toUpperCase() + w.slice(1)
}

// systemLabel: the translated name of a rule's system ({system}.…).
export function systemLabel(t: TFunction<['iam', 'common']>, system: string): string {
  return (SYSTEMS as readonly string[]).includes(system) ? t(`rules.systems.${system as System}`) : system
}

// ruleLabel reads a rule ({system}.{resource}.{action}) as words: the
// record and what the rule lets one do to it.
export function ruleLabel(t: TFunction<['iam', 'common']>, rule: string): string {
  const [, resource = '', action = ''] = rule.split('.')
  const verb = (ACTIONS as readonly string[]).includes(action) ? t(`rules.actions.${action as Action}`) : words(action).toLowerCase()
  return t('rules.label', { resource: words(resource), action: verb })
}

interface Props {
  rules: PermissionRule[]
  granted: string[]
  onAssign: (rule: string) => Promise<void>
}

// RulePicker offers exactly the rules the API checks (GET
// /iam/permission-rules), grouped by system, instead of free text: a rule
// typed by hand could name nothing and grant nothing (#208).
export function RulePicker({ rules, granted, onAssign }: Props) {
  const { t } = useTranslation(['iam', 'common'])
  const [query, setQuery] = useState('')
  const [picked, setPicked] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const groups = useMemo(() => {
    const q = query.trim().toLowerCase()
    const bySystem = new Map<string, PermissionRule[]>()
    for (const r of rules) {
      if (granted.includes(r.rule)) continue
      if (q && !r.rule.toLowerCase().includes(q) && !ruleLabel(t, r.rule).toLowerCase().includes(q)) continue
      const system = r.rule.split('.')[0]
      bySystem.set(system, [...(bySystem.get(system) ?? []), r])
    }
    return [...bySystem.entries()].sort(([a], [b]) => systemLabel(t, a).localeCompare(systemLabel(t, b)))
  }, [rules, granted, query, t])

  const pickedRule = rules.find(r => r.rule === picked)

  const assign = async () => {
    if (!picked) return
    setBusy(true)
    setError(null)
    try {
      await onAssign(picked)
      setPicked('')
    } catch (e) {
      setError(apiErrorText(e) ?? t('permissions.assignFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-2">
      <input
        type="search"
        aria-label={t('rules.search')}
        placeholder={t('rules.search')}
        value={query}
        onChange={e => setQuery(e.target.value)}
        className="w-full px-2 py-1 text-xs rounded border border-line bg-sunken text-ink"
      />
      <div className="flex gap-2">
        <select
          aria-label={t('groups.newRule')}
          value={picked}
          onChange={e => setPicked(e.target.value)}
          className="flex-1 min-w-0 px-2 py-1 text-xs rounded border border-line bg-sunken text-ink"
        >
          <option value="">{t('rules.pick')}</option>
          {groups.map(([system, list]) => (
            <optgroup key={system} label={systemLabel(t, system)}>
              {list.map(r => (
                <option key={r.rule} value={r.rule}>{ruleLabel(t, r.rule)} ({r.rule})</option>
              ))}
            </optgroup>
          ))}
        </select>
        <button
          onClick={assign}
          disabled={!picked || busy}
          className="px-3 py-1 text-xs rounded bg-accent-solid text-white disabled:opacity-50"
        >
          {busy ? t('permissions.assigning') : t('groups.assign')}
        </button>
      </div>
      {pickedRule && (
        <div className="text-2xs text-ink-4">
          {pickedRule.routes.length === 0 ? (
            <p>{t('rules.actionOwnCheck')}</p>
          ) : (
            <>
              <p>{t('rules.allows')}</p>
              <ul className="font-mono">
                {pickedRule.routes.map(route => <li key={route}>{route.replace('/api/v1', '')}</li>)}
              </ul>
            </>
          )}
        </div>
      )}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
    </div>
  )
}
