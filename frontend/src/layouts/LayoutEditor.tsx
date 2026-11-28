import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ArrowLeft, ImageUp, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { previewLayout } from './api'
import { logoSrc, readLogo } from './logo'
import type { LayoutFont, LayoutInput, LayoutSide, LayoutStyle } from './types'

const STYLES: LayoutStyle[] = ['classic', 'modern', 'compact']
const FONTS: LayoutFont[] = ['sans', 'serif']
const SIDES: LayoutSide[] = ['left', 'right']

const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

// One layout being made or changed: its settings beside a sample invoice
// from the shop, drawn by the server as the PDF it will send, redrawn a
// moment after each change.
export function LayoutEditor({ token, initial, title, saving, error, onSave, onBack }: {
  token: string
  initial: LayoutInput
  title: string
  saving: boolean
  error: string
  onSave: (input: LayoutInput) => void
  onBack: () => void
}) {
  const { t } = useTranslation('layouts')
  const [input, setInput] = useState<LayoutInput>(initial)
  const set = <K extends keyof LayoutInput>(key: K, value: LayoutInput[K]) => setInput(i => ({ ...i, [key]: value }))
  const [logoProblem, setLogoProblem] = useState('')
  const [preview, setPreview] = useState<string | null>(null)
  const [previewError, setPreviewError] = useState('')
  const lastUrl = useRef<string | null>(null)

  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      previewLayout(token, input).then(blob => {
        if (!live) return
        if (lastUrl.current) URL.revokeObjectURL(lastUrl.current)
        lastUrl.current = URL.createObjectURL(blob)
        setPreview(lastUrl.current)
        setPreviewError('')
      }).catch(e => { if (live) setPreviewError(apiErrorText(e) ?? t('previewFailed')) })
    }, 500)
    return () => { live = false; clearTimeout(timer) }
  }, [token, input, t])
  useEffect(() => () => { if (lastUrl.current) URL.revokeObjectURL(lastUrl.current) }, [])

  async function pickLogo(file: File | undefined) {
    if (!file) return
    const { logo, problem } = await readLogo(file)
    setLogoProblem(problem ? t(`logoProblem.${problem}`) : '')
    if (logo) set('logo', logo)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    onSave(input)
  }

  const sideChoice = (key: 'logo_side' | 'address_side', text: string) => (
    <fieldset>
      <legend className={label}>{text}</legend>
      <div className="flex gap-2">
        {SIDES.map(s => (
          <label key={s} className="flex items-center gap-1.5 text-xs text-ink-2">
            <input type="radio" name={key} value={s} checked={input[key] === s} onChange={() => set(key, s)} />
            {t(`side.${s}`)}
          </label>
        ))}
      </div>
    </fieldset>
  )

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <button type="button" onClick={onBack} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('back')}
          </button>
          <h2 className="text-base font-semibold text-ink">{title}</h2>
        </div>
        <button type="submit" form="layout-form" disabled={saving}
          className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
          {saving ? t('saving') : t('save')}
        </button>
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,20rem)_1fr]">
        <form id="layout-form" onSubmit={submit} className="space-y-4">
          <div>
            <label htmlFor="layout-name" className={label}>{t('name')}</label>
            <input id="layout-name" required maxLength={80} value={input.name} onChange={e => set('name', e.target.value)} className={field} />
          </div>
          <fieldset>
            <legend className={label}>{t('style')}</legend>
            <div className="grid gap-1.5">
              {STYLES.map(s => (
                <label key={s} className="flex items-start gap-2 rounded-lg border border-line px-3 py-2 text-xs text-ink-2 has-[:checked]:border-accent has-[:checked]:bg-accent/5">
                  <input type="radio" name="style" value={s} checked={input.style === s} onChange={() => set('style', s)} className="mt-0.5" />
                  <span><span className="font-semibold text-ink">{t(`styles.${s}`)}</span><br />{t(`styles.${s}Text`)}</span>
                </label>
              ))}
            </div>
          </fieldset>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label htmlFor="layout-color" className={label}>{t('accent')}</label>
              <input id="layout-color" type="color" value={input.accent_color} onChange={e => set('accent_color', e.target.value)}
                className="h-8 w-full rounded-lg border border-line bg-raised" />
            </div>
            <div>
              <label htmlFor="layout-font" className={label}>{t('font')}</label>
              <select id="layout-font" value={input.font} onChange={e => set('font', e.target.value as LayoutFont)} className={field}>
                {FONTS.map(f => <option key={f} value={f}>{t(`fonts.${f}`)}</option>)}
              </select>
            </div>
          </div>
          <div>
            <span className={label}>{t('logo')}</span>
            <div className="flex items-center gap-3">
              {input.logo
                ? <img src={logoSrc(input.logo)} alt={t('logoAlt')} className="h-10 max-w-32 object-contain rounded border border-line bg-white p-1" />
                : <span className="text-xs text-ink-4">{t('noLogo')}</span>}
              <label className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover cursor-pointer">
                <ImageUp size={13} /> {input.logo ? t('replaceLogo') : t('addLogo')}
                <input type="file" accept="image/png,image/jpeg" className="sr-only" aria-label={t('logoFile')}
                  onChange={e => { pickLogo(e.target.files?.[0]); e.target.value = '' }} />
              </label>
              {input.logo && (
                <button type="button" onClick={() => set('logo', null)} aria-label={t('removeLogo')} className="text-ink-4 hover:text-danger">
                  <Trash2 size={13} />
                </button>
              )}
            </div>
            {logoProblem && <p role="alert" className="mt-1 text-2xs text-danger">{logoProblem}</p>}
          </div>
          {sideChoice('logo_side', t('logoSide'))}
          {sideChoice('address_side', t('addressSide'))}
          <p className="-mt-2 text-2xs text-ink-4">{t('addressSideHelp')}</p>
          <div>
            <label htmlFor="layout-footer" className={label}>{t('footer')}</label>
            <textarea id="layout-footer" rows={3} maxLength={500} value={input.footer} onChange={e => set('footer', e.target.value)}
              placeholder={t('footerPlaceholder')} className={field} />
            <p className="mt-1 text-2xs text-ink-4">{t('footerHelp')}</p>
          </div>
        </form>
        <section aria-label={t('preview')} className="min-h-[32rem] rounded-xl border border-line bg-sunken overflow-hidden">
          {previewError
            ? <p role="alert" className="p-4 text-xs text-danger">{previewError}</p>
            : preview
              ? <iframe title={t('preview')} src={preview} className="w-full h-[48rem] bg-white" />
              : <p className="p-4 text-xs text-ink-4">{t('previewLoading')}</p>}
        </section>
      </div>
    </div>
  )
}
