import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { X } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import * as api from './api'
import type { Connection } from './types'
import { Dialog } from '../components/common/Dialog'
import { appEnv } from '../config/appEnv'
import { CodedApiError } from '../api/codedApiError'
import { PaymentWebhookSetupStep } from './PaymentWebhookSetupStep'

const PAYMENT_PROVIDERS: Record<string, { label: string; dashboardKey: 'payment.stripeWebhookHint' | 'payment.revolutWebhookHint' }> = {
  stripe: { label: 'Stripe', dashboardKey: 'payment.stripeWebhookHint' },
  revolut: { label: 'Revolut', dashboardKey: 'payment.revolutWebhookHint' },
}

// The provider's webhook URL, as the backend's providerWebhookIngestURL
// builds it.
function webhookURL(tenantId: string, provider: string): string {
  const apiBase = (appEnv().VITE_API_BASE_URL as string) ?? ''
  return `${apiBase}/webhooks/v1/${tenantId}/${provider}`
}

// PaymentWebhookModal sets up an existing Stripe or Revolut connection's
// webhook at the provider (#413); when the provider refuses, it says why
// and offers the by-hand step (register the URL, paste the secret).
export function PaymentWebhookModal({ connection, tenantId, onClose }: {
  connection: Connection
  tenantId: string
  onClose: () => void
}) {
  const { token } = useAuth()
  const { t } = useTranslation(['integrations', 'common'])
  const provider = PAYMENT_PROVIDERS[connection.provider]
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  const [secret, setSecret] = useState('')
  const [savingSecret, setSavingSecret] = useState(false)
  const [secretError, setSecretError] = useState('')
  const [secretSaved, setSecretSaved] = useState(false)

  if (!provider) return null

  async function setUp() {
    setBusy(true)
    setFailure(null)
    try {
      await api.registerPaymentWebhook(token ?? '', connection.id)
      setDone(true)
    } catch (err) {
      setFailure(err instanceof CodedApiError ? err.code : 'INTERNAL')
    } finally {
      setBusy(false)
    }
  }

  async function saveSecret(e: React.FormEvent) {
    e.preventDefault()
    setSavingSecret(true)
    setSecretError('')
    try {
      await api.setWebhookSecret(token ?? '', connection.id, secret)
      setSecretSaved(true)
    } catch (err) {
      setSecretError(err instanceof Error ? err.message : t('connect.webhookSecretFailed'))
    } finally {
      setSavingSecret(false)
    }
  }

  return (
    <Dialog onClose={onClose} className="fixed inset-0 z-50 flex items-center justify-center">
      <div className="absolute inset-0 dark:bg-black/60 bg-black/30" onClick={onClose} />
      <div className="relative w-full max-w-sm bg-raised rounded-xl shadow-2xl border border-line p-5">
        <div className="flex items-center justify-between mb-4">
          <h3 className="text-sm font-semibold text-ink">{t('payment.webhookTitle', { provider: provider.label })}</h3>
          <button onClick={onClose} aria-label={t('common:actions.close')}>
            <X size={14} className="text-ink-4" />
          </button>
        </div>
        {done ? (
          <p role="status" className="text-xs text-success bg-green-50 dark:bg-green-500/10 rounded-lg px-2 py-1.5">
            {t('payment.webhookSetUp', { provider: provider.label })}
          </p>
        ) : failure ? (
          <PaymentWebhookSetupStep
            errorCode={failure}
            providerLabel={provider.label}
            dashboardHint={t(provider.dashboardKey)}
            webhookUrl={webhookURL(tenantId, connection.provider)}
            secret={secret}
            onSecretChange={setSecret}
            onSubmit={e => { void saveSecret(e) }}
            saving={savingSecret}
            error={secretError}
            saved={secretSaved}
            onDone={onClose}
          />
        ) : (
          <>
            <p className="text-xs text-ink-4 mb-4">{t('payment.webhookIntro', { provider: provider.label })}</p>
            <button
              type="button"
              disabled={busy}
              onClick={() => { void setUp() }}
              className="w-full py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50 transition-colors"
            >
              {busy ? t('payment.settingUp') : t('payment.setUpAuto')}
            </button>
          </>
        )}
      </div>
    </Dialog>
  )
}
