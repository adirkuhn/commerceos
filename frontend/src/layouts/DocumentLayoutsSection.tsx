import { useCallback, useEffect, useState } from 'react'
import { Check, Pencil, Plus, Star, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { createLayout, deleteLayout, listLayouts, listPresets, makeDefaultLayout, updateLayout } from './api'
import { LayoutEditor } from './LayoutEditor'
import { withOptions, type Layout, type LayoutInput } from './types'

type Editing = { kind: 'new'; from: LayoutInput } | { kind: 'edit'; layout: Layout }

const toInput = ({ name, style, accent_color, font, logo_side, address_side, footer, logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text }: Layout | LayoutInput): LayoutInput =>
  withOptions({ name, style, accent_color, font, logo_side, address_side, footer: footer ?? '', logo: logo ?? null, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text })

// Settings > Document layouts: how invoices and quotes look. The shop's
// layouts (the default marked), new ones started from a preset, each
// edited beside a preview of the PDF it makes.
export function DocumentLayoutsSection() {
  const { t } = useTranslation('layouts')
  const { token } = useAuth()
  const { confirm, confirmDialog } = useConfirm()
  const [layouts, setLayouts] = useState<Layout[] | null>(null)
  const [presets, setPresets] = useState<LayoutInput[]>([])
  const [editing, setEditing] = useState<Editing | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    listLayouts(token ?? '').then(setLayouts).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [token, t])
  useEffect(() => {
    load()
    listPresets(token ?? '').then(setPresets).catch(() => {})
  }, [load, token])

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

  async function save(input: LayoutInput) {
    if (!editing) return
    setSaving(true)
    const ok = await run(() => editing.kind === 'new' ? createLayout(token ?? '', input) : updateLayout(token ?? '', editing.layout.id, input), t('saveFailed'))
    setSaving(false)
    if (ok) setEditing(null)
  }

  async function remove(l: Layout) {
    if (!(await confirm({ title: t('deleteTitle', { name: l.name }), message: t('deleteMessage'), confirmLabel: t('delete'), destructive: true }))) return
    await run(() => deleteLayout(token ?? '', l.id), t('deleteFailed'))
  }

  if (editing) {
    return (
      <LayoutEditor token={token ?? ''} saving={saving} error={error}
        initial={editing.kind === 'new' ? editing.from : toInput(editing.layout)}
        title={editing.kind === 'new' ? t('newTitle') : editing.layout.name}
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
      {layouts !== null && layouts.length === 0 && <p className="text-xs text-ink-3">{t('none')}</p>}
      <ul className="space-y-2">
        {layouts?.map(l => (
          <li key={l.id} data-testid={`layout-${l.id}`} className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-3">
            <span aria-hidden className="h-6 w-6 rounded-full border border-line" style={{ backgroundColor: l.accent_color }} />
            <div className="flex-1 min-w-0">
              <p className="text-sm font-medium text-ink truncate">{l.name}</p>
              <p className="text-2xs text-ink-4">{t(`styles.${l.style}`)} · {t(`fonts.${l.font}`)}</p>
            </div>
            {l.is_default
              ? <span className="flex items-center gap-1 px-2 py-0.5 rounded bg-accent/10 text-2xs font-semibold text-accent"><Check size={11} /> {t('default')}</span>
              : <button type="button" onClick={() => run(() => makeDefaultLayout(token ?? '', l.id), t('saveFailed'))}
                  className="flex items-center gap-1 px-2 py-1 rounded-lg text-2xs font-medium text-ink-3 hover:bg-hover">
                  <Star size={11} /> {t('makeDefault')}
                </button>}
            <button type="button" onClick={() => setEditing({ kind: 'edit', layout: l })} aria-label={t('edit', { name: l.name })}
              className="p-1.5 rounded-lg text-ink-3 hover:bg-hover"><Pencil size={13} /></button>
            <button type="button" onClick={() => remove(l)} aria-label={t('deleteNamed', { name: l.name })}
              className="p-1.5 rounded-lg text-ink-3 hover:text-danger hover:bg-hover"><Trash2 size={13} /></button>
          </li>
        ))}
      </ul>
      <section>
        <h3 className="text-xs font-semibold text-ink-2 mb-2">{t('startFrom')}</h3>
        <div className="grid gap-2 sm:grid-cols-3">
          {presets.map(p => (
            <button key={p.style} type="button" onClick={() => setEditing({ kind: 'new', from: toInput(p) })}
              className="flex flex-col items-start gap-1 rounded-xl border border-line bg-surface px-4 py-3 text-left hover:border-accent">
              <span className="flex items-center gap-1.5 text-sm font-medium text-ink"><Plus size={13} /> {t(`styles.${p.style}`)}</span>
              <span className="text-2xs text-ink-4">{t(`styles.${p.style}Text`)}</span>
            </button>
          ))}
        </div>
      </section>
    </div>
  )
}
