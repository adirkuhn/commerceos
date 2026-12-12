import { useTranslation } from 'react-i18next'
import { useOpenRouteServiceConnectForm } from '../hooks/useOpenRouteServiceConnectForm'
import { ConnectFormFooter } from './ConnectFormFooter'

interface Props {
  token: string
  onConnected: () => void
  onDone: () => void
}

// Connects the shop's route planner for delivery days with its
// OpenRouteService API key.
export function OpenRouteServiceConnectForm({ token, onConnected, onDone }: Props) {
  const { t } = useTranslation('integrations')
  const form = useOpenRouteServiceConnectForm(token, onConnected, onDone)
  return (
    <form onSubmit={form.connect} className="space-y-3">
      <p className="text-2xs text-ink-4">{t('openrouteservice.hint')}</p>
      <div>
        <label htmlFor="ors-api-key" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('openrouteservice.apiKey')}</label>
        <input id="ors-api-key" type="password" required autoFocus autoComplete="off" value={form.apiKey}
          onChange={e => form.setApiKey(e.target.value)}
          className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus" />
      </div>
      <ConnectFormFooter error={form.error} starting={form.starting} />
    </form>
  )
}
