import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import * as api from './api'
import type { Connection } from './types'
import { apiErrorText } from '../api/apiErrorText'

const asText = (keys?: string[]) => (keys ?? []).join('\n')

// Which WooCommerce order meta keys the order sync reads the buyer's VAT
// number from, one per line, first with a value wins. Saving goes through
// the connection's settings, so the connection's saved currency and
// location are sent along unchanged. An emptied list goes back to the
// defaults, which the server then shows here.
export function WooVATNumberKeysCard({ token, connection, onSaved }: {
  token: string
  connection: Connection
  onSaved: (c: Connection) => void
}) {
  const { t } = useTranslation(['integrations', 'common'])
  const [text, setText] = useState(() => asText(connection.woo_vat_number_meta_keys))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  async function save() {
    setSaving(true)
    setError('')
    setSaved(false)
    const keys = text.split('\n').map(k => k.trim()).filter(Boolean)
    try {
      const result = await api.updateConnectionSettings(token, connection.id, connection.default_currency ?? '',
        connection.default_warehouse_id ?? null, null, null, undefined, keys)
      setText(asText(result.woo_vat_number_meta_keys))
      setSaved(true)
      onSaved(result)
    } catch (err) {
      setError(apiErrorText(err) ?? t('woo.vatKeysSaveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="bg-raised rounded-xl border border-line p-4">
      <h2 className="text-sm font-semibold text-ink mb-1">{t('woo.vatKeysTitle')}</h2>
      <p className="text-xs text-ink-4 mb-3">{t('woo.vatKeysIntro')}</p>
      <label htmlFor="woo-vat-keys" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('woo.vatKeysLabel')}</label>
      <textarea
        id="woo-vat-keys"
        rows={6}
        spellCheck={false}
        value={text}
        onChange={e => { setText(e.target.value); setSaved(false) }}
        className="w-full max-w-md px-3 py-2 text-xs font-mono rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus"
      />
      <p className="text-2xs text-ink-4 mt-1">{t('woo.vatKeysHint')}</p>
      <button
        type="button"
        onClick={() => { void save() }}
        disabled={saving}
        className="mt-2 px-3 py-2 rounded-lg bg-fill text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50 transition-colors"
      >
        {saving ? t('common:actions.saving') : t('woo.vatKeysSave')}
      </button>
      {error && <p role="alert" className="text-2xs text-danger mt-1.5">{error}</p>}
      {saved && <p className="text-2xs text-success mt-1.5">{t('woo.saved')}</p>}
    </div>
  )
}
