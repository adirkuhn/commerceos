import { useCallback, useEffect, useState } from 'react'
import { Pencil, RotateCcw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { listLayouts, listPresets, resetLayout, saveLayout } from './api'
import { LayoutEditor } from './LayoutEditor'
import { LAYOUT_KINDS, withOptions, type Layout, type LayoutInput, type LayoutKind } from './types'

const toInput = ({ style, accent_color, font, logo_side, address_side, footer, logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr }: Layout | LayoutInput): LayoutInput =>
  withOptions({ style, accent_color, font, logo_side, address_side, footer: footer ?? '', logo: logo ?? null, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr })

// Settings > Document layouts: one entry per type of document -- quotes,
// sales orders, invoices -- each in its own layout or the standard one,
// edited beside a preview of a sample of that type.
export function DocumentLayoutsSection() {
  const { t } = useTranslation('layouts')
  const { token } = useAuth()
  const { confirm, confirmDialog } = useConfirm()
  const [layouts, setLayouts] = useState<Layout[] | null>(null)
  const [standard, setStandard] = useState<LayoutInput | null>(null)
  const [editing, setEditing] = useState<LayoutKind | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    listLayouts(token ?? '').then(setLayouts).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [token, t])
  useEffect(() => {
    load()
    listPresets(token ?? '').then(p => setStandard(p[0] ?? null)).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [load, token, t])

  async function run(action: () => Promise<unknown>, failed: string) {
    setError('')
    try {
      await action()
      load()
      return true
    } catch (e) {
      setError(apiErrorText(e) ?? failed)
      return false
    }
  }

  const own = (k: LayoutKind) => layouts?.find(l => l.kind === k)

  async function save(input: LayoutInput) {
    if (!editing) return
    setSaving(true)
    const ok = await run(() => saveLayout(token ?? '', editing, input), t('saveFailed'))
    setSaving(false)
    if (ok) setEditing(null)
  }

  async function reset(k: LayoutKind) {
    const name = t(`titles.${k}`)
    if (!(await confirm({ title: t('resetTitle', { name }), message: t('resetMessage'), confirmLabel: t('reset'), destructive: true }))) return
    await run(() => resetLayout(token ?? '', k), t('resetFailed'))
  }

  if (editing && standard) {
    const current = own(editing)
    return (
      <LayoutEditor token={token ?? ''} kind={editing} saving={saving} error={error}
        initial={toInput(current ?? standard)} title={t(`titles.${editing}`)}
        onSave={save} onBack={() => { setEditing(null); setError('') }} />
    )
  }

  return (
    <div className="max-w-3xl space-y-6">
      {confirmDialog}
      <div>
        <h2 className="text-base font-semibold text-ink">{t('title')}</h2>
        <p className="text-xs text-ink-3">{t('intro')}</p>
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {layouts !== null && standard && (
        <ul className="space-y-2">
          {LAYOUT_KINDS.map(k => {
            const l = own(k)
            const look = l ?? standard
            const name = t(`titles.${k}`)
            return (
              <li key={k} data-testid={`layout-${k}`} className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-3">
                <span aria-hidden className="h-6 w-6 rounded-full border border-line" style={{ backgroundColor: look.accent_color }} />
                <div className="flex-1 min-w-0">
                  <p className="text-sm font-medium text-ink truncate">{name}</p>
                  <p className="text-2xs text-ink-4">
                    {l ? t('own') : t('standard')} · {t(`styles.${look.style}`)} · {t(`fonts.${look.font}`)}
                  </p>
                </div>
                <button type="button" onClick={() => setEditing(k)} aria-label={t('editNamed', { name })}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line text-xs font-medium text-ink-2 hover:bg-hover">
                  <Pencil size={12} /> {t('customise')}
                </button>
                {l && (
                  <button type="button" onClick={() => reset(k)} aria-label={t('resetNamed', { name })} title={t('reset')}
                    className="p-1.5 rounded-lg text-ink-3 hover:text-danger hover:bg-hover"><RotateCcw size={13} /></button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
