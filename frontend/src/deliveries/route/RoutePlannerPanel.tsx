import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Route as RouteIcon } from 'lucide-react'
import { removeDeliveryRoutingKey, setDeliveryRoutingKey } from '../routeApi'
import { apiErrorText } from '../../api/apiErrorText'
import type { RoutingState } from './useRouting'

const BUTTON = 'h-8 px-3 rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink disabled:opacity-50'

// Connects the shop's route planner (an OpenRouteService key, saved
// encrypted and never shown again) and says where routes start.
export function RoutePlannerPanel({ token, state }: { token: string; state: RoutingState }) {
  const { t } = useTranslation('deliveries')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const routing = state.routing

  async function run(change: () => Promise<void>, done: string) {
    setBusy(true)
    setNotice('')
    setError('')
    try {
      await change()
      setNotice(done)
      setKey('')
      state.refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('planner.failed'))
    } finally {
      setBusy(false)
    }
  }

  function save(e: FormEvent) {
    e.preventDefault()
    if (key.trim()) void run(() => setDeliveryRoutingKey(token, key.trim()), t('planner.saved'))
  }

  return (
    <section className="rounded-lg border border-line bg-raised p-4 text-xs space-y-2 print:hidden" aria-labelledby="route-planner-title">
      <h3 id="route-planner-title" className="flex items-center gap-1.5 caps-label-widest text-2xs font-bold text-ink">
        <RouteIcon size={12} className="text-accent" aria-hidden /> {t('planner.title')}
      </h3>
      {state.error && <p role="alert" className="text-danger">{state.error}</p>}
      {routing && <p className="text-ink-2">{routing.connected ? t('planner.connected') : t('planner.notConnected')}</p>}
      {routing && (routing.start ? <p className="text-ink-3">{t('planner.start', { address: routing.start })}</p> : <p className="text-warning">{t('route.noStart')}</p>)}
      <form onSubmit={save} className="flex flex-wrap items-center gap-2">
        <input
          type="password" autoComplete="off" aria-label={t('planner.key')} placeholder={t('planner.key')} value={key}
          onChange={e => setKey(e.target.value)} disabled={busy}
          className="h-8 w-72 max-w-full px-2 rounded-md bg-surface border border-line text-ink outline-none focus-visible:ring-2 focus-visible:ring-focus/60"
        />
        <button type="submit" className={BUTTON} disabled={busy || !key.trim()}>{t('planner.save')}</button>
        {routing?.connected && (
          <button type="button" className={BUTTON} disabled={busy} onClick={() => run(() => removeDeliveryRoutingKey(token), t('planner.removed'))}>
            {t('planner.remove')}
          </button>
        )}
      </form>
      {notice && <p role="status" className="text-success">{notice}</p>}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </section>
  )
}
