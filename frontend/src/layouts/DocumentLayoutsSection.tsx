import { useCallback, useEffect, useState } from 'react'
import { ChevronDown, Pencil, Plus, Star, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { createLayout, deleteLayout, listLayouts, listPresets, makeLayoutDefault, updateLayout } from './api'
import { LayoutEditor } from './LayoutEditor'
import { LAYOUT_KINDS, withOptions, type Layout, type LayoutInput, type LayoutKind } from './types'

const toInput = ({ style, accent_color, font, logo_side, address_side, footer, logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr }: Layout | LayoutInput): LayoutInput =>
  withOptions({ style, accent_color, font, logo_side, address_side, footer: footer ?? '', logo: logo ?? null, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr })

type Editing =
  | { mode: 'new'; kind: LayoutKind; name: string; from: LayoutInput }
  | { mode: 'edit'; layout: Layout }

// Settings > Document layouts: for each type of document -- quotes, sales
// orders, invoices -- its named layouts, one of them its default, each
// edited beside a preview of a sample of that type. A type without layouts
// prints in the standard layout.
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
    listPresets(token ?? '').then(setPresets).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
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

  async function save(name: string, input: LayoutInput) {
    if (!editing) return
    setSaving(true)
    const ok = await run(() => editing.mode === 'new'
      ? createLayout(token ?? '', editing.kind, name, input)
      : updateLayout(token ?? '', editing.layout.id, name, input), t('saveFailed'))
    setSaving(false)
    if (ok) setEditing(null)
  }

  async function remove(l: Layout) {
    if (!(await confirm({ title: t('deleteTitle', { name: l.name }), message: t('deleteMessage'), confirmLabel: t('delete'), destructive: true }))) return
    await run(() => deleteLayout(token ?? '', l.id), t('deleteFailed'))
  }

  if (editing) {
    const kind = editing.mode === 'new' ? editing.kind : editing.layout.kind
    return (
      <LayoutEditor token={token ?? ''} kind={kind} saving={saving} error={error}
        initial={editing.mode === 'new' ? editing.from : toInput(editing.layout)}
        initialName={editing.mode === 'new' ? editing.name : editing.layout.name}
        title={editing.mode === 'new' ? t(`newTitles.${kind}`) : editing.layout.name}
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
      {layouts !== null && LAYOUT_KINDS.map(k => {
        const own = layouts.filter(l => l.kind === k)
        return (
          <section key={k} data-testid={`layouts-${k}`} aria-labelledby={`layouts-${k}-title`} className="space-y-2">
            <div className="flex items-center justify-between gap-3">
              <h3 id={`layouts-${k}-title`} className="text-sm font-semibold text-ink">{t(`kinds.${k}`)}</h3>
              <AddMenu label={t('addNamed', { kind: t(`kinds.${k}`) })} text={t('add')} options={[
                ...presets.map(p => ({ key: p.style, text: t('startFrom', { style: t(`styles.${p.style}`) }),
                  pick: () => setEditing({ mode: 'new', kind: k, name: t(`styles.${p.style}`), from: toInput(p) }) })),
                ...own.map(l => ({ key: l.id, text: t('copyOf', { name: l.name }),
                  pick: () => setEditing({ mode: 'new', kind: k, name: t('copyOf', { name: l.name }), from: toInput(l) }) })),
              ]} />
            </div>
            {own.length === 0 && <p className="text-2xs text-ink-4 rounded-xl border border-dashed border-line px-4 py-3">{t('none')}</p>}
            <ul className="space-y-2">
              {own.map(l => (
                <li key={l.id} data-testid={`layout-${l.id}`} className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-3">
                  <span aria-hidden className="h-6 w-6 rounded-full border border-line" style={{ backgroundColor: l.accent_color }} />
                  <div className="flex-1 min-w-0">
                    <p className="flex items-center gap-2 text-sm font-medium text-ink">
                      <span className="truncate">{l.name}</span>
                      {l.is_default && <span className="px-1.5 py-0.5 rounded-md bg-accent/10 text-accent text-2xs font-semibold">{t('default')}</span>}
                    </p>
                    <p className="text-2xs text-ink-4">{t(`styles.${l.style}`)} · {t(`fonts.${l.font}`)}</p>
                  </div>
                  {!l.is_default && (
                    <button type="button" onClick={() => run(() => makeLayoutDefault(token ?? '', l.id), t('saveFailed'))}
                      aria-label={t('makeDefaultNamed', { name: l.name })}
                      className="flex items-center gap-1 px-2 py-1 rounded-lg text-2xs font-medium text-ink-3 border border-line hover:bg-hover">
                      <Star size={11} /> {t('makeDefault')}
                    </button>
                  )}
                  <button type="button" onClick={() => setEditing({ mode: 'edit', layout: l })} aria-label={t('editNamed', { name: l.name })}
                    className="p-1.5 rounded-lg text-ink-3 hover:bg-hover"><Pencil size={13} /></button>
                  <button type="button" onClick={() => remove(l)} aria-label={t('deleteNamed', { name: l.name })}
                    className="p-1.5 rounded-lg text-ink-3 hover:text-danger hover:bg-hover"><Trash2 size={13} /></button>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}

// "Add layout" with what to start from: a style, or a copy of one of the
// type's layouts.
function AddMenu({ label, text, options }: { label: string; text: string; options: { key: string; text: string; pick: () => void }[] }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="relative">
      <button type="button" aria-label={label} aria-expanded={open} onClick={() => setOpen(o => !o)}
        className="flex items-center gap-1 px-3 py-1.5 rounded-lg border border-line text-xs font-medium text-ink-2 hover:bg-hover">
        <Plus size={12} /> {text} <ChevronDown size={11} />
      </button>
      {open && (
        <ul role="menu" className="absolute right-0 z-10 mt-1 min-w-48 rounded-lg border border-line bg-raised py-1 shadow-lg">
          {options.map(o => (
            <li key={o.key} role="none">
              <button type="button" role="menuitem" onClick={() => { setOpen(false); o.pick() }}
                className="w-full px-3 py-1.5 text-left text-xs text-ink-2 hover:bg-hover">{o.text}</button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
