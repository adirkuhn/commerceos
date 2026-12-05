import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, CheckCircle2, Circle } from 'lucide-react'
import clsx from 'clsx'
import { useAuth } from '../auth/AuthContext'
import { updateTenantSettings } from '../settings/api'
import { dismissSetupChecklist, keepSetupModules, restoreSetupChecklist } from './api'
import { SETUP_PATHS } from './steps'
import { browserTimeZone } from './timezone'
import type { SetupChecklist, SetupItem } from './types'

// The first-run set-up checklist. On Today it shows until every step is
// done or someone hides it; in Settings it always shows, with a way to
// bring it back to Today.

type T = (key: string, opts?: Record<string, unknown>) => string

interface Props {
  data: SetupChecklist
  busy: boolean
  error: string | null
  run: (change: () => Promise<unknown>) => Promise<void>
  placement: 'today' | 'settings'
}

function StatusIcon({ status }: { status: SetupItem['status'] }) {
  if (status === 'done') return <CheckCircle2 size={18} className="shrink-0 text-success" aria-hidden />
  if (status === 'attention') return <AlertTriangle size={18} className="shrink-0 text-warning" aria-hidden />
  return <Circle size={18} className="shrink-0 text-ink-4" aria-hidden />
}

// What the step still lacks, in words; nothing for a done step without an
// optional extra.
function hint(item: SetupItem, t: T): string {
  if (item.status === 'attention') return t(`steps.${item.step}.attention`)
  if (item.missing.length > 0) return item.missing.map(m => t(`missing.${item.step}.${m}`)).join(' · ')
  return item.status === 'done' ? '' : t(`steps.${item.step}.todo`)
}

const actionClass = 'shrink-0 h-8 px-3 rounded-md text-xs font-semibold transition-colors inline-flex items-center'

export function SetupChecklistPanel({ data, busy, error, run, placement }: Props) {
  const { token } = useAuth()
  const { t } = useTranslation('setup')
  const tr = t as T
  const zone = browserTimeZone()
  const pct = data.total ? Math.round((data.done / data.total) * 100) : 100

  function quickAction(item: SetupItem) {
    if (item.status === 'done') return null
    if (item.step === 'timezone' && zone) {
      return (
        <button type="button" disabled={busy} onClick={() => run(() => updateTenantSettings(token ?? '', { timezone: zone }))}
          className={clsx(actionClass, 'bg-accent-solid text-white hover:bg-accent-solid-hover disabled:opacity-50')}>
          {t('steps.timezone.use', { zone })}
        </button>
      )
    }
    if (item.step === 'modules') {
      return (
        <button type="button" disabled={busy} onClick={() => run(() => keepSetupModules(token ?? ''))}
          className={clsx(actionClass, 'bg-accent-solid text-white hover:bg-accent-solid-hover disabled:opacity-50')}>
          {t('steps.modules.keep')}
        </button>
      )
    }
    return null
  }

  return (
    <section aria-labelledby={`setup-${placement}`} className="bg-raised rounded-lg border border-line shadow-panel">
      <div className="flex flex-wrap items-start gap-3 px-5 pt-4 pb-3">
        <div className="flex-1 min-w-[12rem]">
          <h3 id={`setup-${placement}`} className="text-sm font-semibold text-ink">{t('title')}</h3>
          <p className="mt-0.5 text-xs text-ink-3">{data.complete ? t('allDone') : t('intro')}</p>
        </div>
        <p className="text-xs font-medium text-ink-2 tabular-nums" aria-live="polite">{t('progress', { done: data.done, total: data.total })}</p>
        {placement === 'today' && (
          <button type="button" disabled={busy} onClick={() => run(() => dismissSetupChecklist(token ?? ''))}
            className={clsx(actionClass, 'border border-line text-ink-2 hover:bg-hover hover:text-ink disabled:opacity-50')}>
            {t('hide')}
          </button>
        )}
        {placement === 'settings' && data.dismissed_at && (
          <button type="button" disabled={busy} onClick={() => run(() => restoreSetupChecklist(token ?? ''))}
            className={clsx(actionClass, 'border border-line text-ink-2 hover:bg-hover hover:text-ink disabled:opacity-50')}>
            {t('showOnToday')}
          </button>
        )}
      </div>
      <div className="mx-5 h-1.5 rounded-full bg-hover overflow-hidden" role="progressbar" aria-valuemin={0} aria-valuemax={data.total}
        aria-valuenow={data.done} aria-label={t('progress', { done: data.done, total: data.total })}>
        <div className="h-full bg-success transition-[width]" style={{ width: `${pct}%` }} />
      </div>
      {error && <p role="alert" className="px-5 pt-3 text-sm text-danger">{error}</p>}
      <ol className="mt-3 divide-y divide-line">
        {data.items.map(item => {
          const text = hint(item, tr)
          return (
            <li key={item.step} data-step={item.step} data-status={item.status} className="flex items-center gap-3 px-5 py-3">
              <StatusIcon status={item.status} />
              <div className="flex-1 min-w-0">
                <p className={clsx('text-sm', item.status === 'done' ? 'text-ink-3' : 'text-ink font-medium')}>
                  {t(`steps.${item.step}.title`)}
                  <span className="sr-only"> — {t(`status.${item.status}`)}</span>
                </p>
                {text && <p className="text-xs text-ink-3">{text}</p>}
              </div>
              {quickAction(item)}
              <Link to={SETUP_PATHS[item.step]}
                className={clsx(actionClass, 'border border-line text-ink-2 hover:bg-hover hover:text-ink')}>
                {item.status === 'done' ? t('review') : t(item.step === 'timezone' && zone ? 'chooseOther' : 'setUp')}
              </Link>
            </li>
          )
        })}
      </ol>
    </section>
  )
}
