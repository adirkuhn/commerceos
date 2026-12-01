import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { ArrowLeft, ChevronDown, FileText, ImageUp, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { openPdf } from '../documents/pdf'
import { previewLayout, previewLayoutImage } from './api'
import { logoSrc, readLogo } from './logo'
import {
  DOCUMENT_FACTS, SENDER_DETAILS, withOptions,
  type DocumentFact, type LayoutFont, type LayoutInput, type LayoutKind, type LayoutSide, type LayoutStyle, type LogoSide, type LogoSize, type SenderDetail, type TextSize,
} from './types'

const STYLES: LayoutStyle[] = ['classic', 'modern', 'compact']
const FONTS: LayoutFont[] = ['sans', 'serif']

const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

// A layout of a type of document being made or changed: its name, its
// settings in sections that
// open and close, beside a picture of a sample document of that type from
// the shop -- drawn by the server from the same page as the PDF, redrawn a
// moment after each change.
export function LayoutEditor({ token, kind, initial, initialName, title, saving, error, onSave, onBack }: {
  token: string
  kind: LayoutKind
  initial: LayoutInput
  initialName: string
  title: string
  saving: boolean
  error: string
  onSave: (name: string, input: LayoutInput) => void
  onBack: () => void
}) {
  const { t } = useTranslation('layouts')
  const [name, setName] = useState(initialName)
  const [input, setInput] = useState(() => withOptions(initial))
  const set = <K extends keyof LayoutInput>(key: K, value: LayoutInput[K]) => setInput(i => ({ ...i, [key]: value }))
  const [logoProblem, setLogoProblem] = useState('')
  const [preview, setPreview] = useState<string | null>(null)
  const [previewError, setPreviewError] = useState('')
  const [drawing, setDrawing] = useState(false)
  const lastUrl = useRef<string | null>(null)

  useEffect(() => {
    let live = true
    const timer = setTimeout(() => {
      setDrawing(true)
      previewLayoutImage(token, kind, input).then(blob => {
        if (!live) return
        if (lastUrl.current) URL.revokeObjectURL(lastUrl.current)
        lastUrl.current = URL.createObjectURL(blob)
        setPreview(lastUrl.current)
        setPreviewError('')
      }).catch(e => { if (live) setPreviewError(apiErrorText(e) ?? t('previewFailed')) })
        .finally(() => { if (live) setDrawing(false) })
    }, 400)
    return () => { live = false; clearTimeout(timer) }
  }, [token, kind, input, t])
  useEffect(() => () => { if (lastUrl.current) URL.revokeObjectURL(lastUrl.current) }, [])

  async function pickLogo(file: File | undefined) {
    if (!file) return
    const { logo, problem } = await readLogo(file)
    setLogoProblem(problem ? t(`logoProblem.${problem}`) : '')
    if (logo) set('logo', logo)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    onSave(name.trim(), input)
  }

  const openAsPdf = () => {
    setPreviewError('')
    openPdf(() => previewLayout(token, kind, input)).catch(e => setPreviewError(apiErrorText(e) ?? t('previewFailed')))
  }

  // A set kept as what is left out: ticking a box prints it.
  const toggle = <T extends SenderDetail | DocumentFact>(key: 'hidden_details' | 'hidden_facts', all: T[], value: T, shown: boolean) => {
    const hidden = (input[key] as T[]).filter(v => v !== value)
    set(key, (shown ? hidden : all.filter(v => hidden.includes(v) || v === value)) as never)
  }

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
      <div className="grid gap-6 lg:grid-cols-[minmax(0,22rem)_1fr] items-start">
        <form id="layout-form" onSubmit={submit} className="space-y-2 min-w-0">
          <div className="pb-2">
            <label htmlFor="layout-name" className={label}>{t('name')}</label>
            <input id="layout-name" required maxLength={80} value={name} onChange={e => setName(e.target.value)} className={field} />
          </div>
          <Section title={t('sections.look')} open>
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
            <Choice name="text_size" legend={t('textSize')} value={input.text_size} options={['small', 'normal', 'large'] as TextSize[]}
              text={v => t(`sizes.${v}`)} onChange={v => set('text_size', v)} />
          </Section>

          <Section title={t('sections.logo')}>
            <div className="flex items-center gap-3">
              {input.logo
                ? <img src={logoSrc(input.logo)} alt={t('logoAlt')} className="h-10 max-w-32 object-contain rounded border border-line bg-white p-1" />
                : <span className="text-xs text-ink-4">{t('noLogo')}</span>}
              <label className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover cursor-pointer focus-within:ring-1 focus-within:ring-focus">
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
            {logoProblem && <p role="alert" className="text-2xs text-danger">{logoProblem}</p>}
            <Choice name="logo_side" legend={t('logoSide')} value={input.logo_side} options={['left', 'center', 'right'] as LogoSide[]}
              text={v => t(`side.${v}`)} onChange={v => set('logo_side', v)} />
            <Choice name="logo_size" legend={t('logoSize')} value={input.logo_size} options={['small', 'medium', 'large'] as LogoSize[]}
              text={v => t(`sizes.${v}`)} onChange={v => set('logo_size', v)} />
          </Section>

          <Section title={t('sections.details')}>
            <p className="text-2xs text-ink-4">{t('detailsHelp')}</p>
            <div className="grid grid-cols-2 gap-x-3 gap-y-1.5">
              {SENDER_DETAILS.map(d => (
                <label key={d} className="flex items-center gap-2 text-xs text-ink-2">
                  <input type="checkbox" checked={!input.hidden_details.includes(d)} onChange={e => toggle('hidden_details', SENDER_DETAILS, d, e.target.checked)} />
                  {t(`details.${d}`)}
                </label>
              ))}
            </div>
          </Section>

          <Section title={t('sections.address')}>
            <Choice name="address_side" legend={t('addressSide')} value={input.address_side} options={['left', 'right'] as LayoutSide[]}
              text={v => t(`side.${v}`)} onChange={v => set('address_side', v)} />
            <p className="text-2xs text-ink-4">{t('addressSideHelp')}</p>
          </Section>

          <Section title={t('sections.facts')}>
            <p className="text-2xs text-ink-4">{t('factsHelp')}</p>
            <div className="grid grid-cols-2 gap-x-3 gap-y-1.5">
              {DOCUMENT_FACTS.map(f => (
                <label key={f} className="flex items-center gap-2 text-xs text-ink-2">
                  <input type="checkbox" checked={!input.hidden_facts.includes(f)} onChange={e => toggle('hidden_facts', DOCUMENT_FACTS, f, e.target.checked)} />
                  {t(`facts.${f}`)}
                </label>
              ))}
            </div>
          </Section>

          <Section title={t('sections.footer')}>
            <div>
              <label htmlFor="layout-footer" className={label}>{t('footer')}</label>
              <textarea id="layout-footer" rows={3} maxLength={500} value={input.footer} onChange={e => set('footer', e.target.value)}
                placeholder={t('footerPlaceholder')} className={field} />
              <p className="mt-1 text-2xs text-ink-4">{t('footerHelp')}</p>
            </div>
            <div>
              <label className="flex items-start gap-2 text-xs text-ink-2">
                <input type="checkbox" checked={!input.hide_payment_text} onChange={e => set('hide_payment_text', !e.target.checked)}
                  aria-describedby="layout-payment-help" className="mt-0.5" />
                {t('paymentText')}
              </label>
              <p id="layout-payment-help" className="ml-5 text-2xs text-ink-4">{t('paymentTextHelp')}</p>
            </div>
            <div>
              <label className="flex items-start gap-2 text-xs text-ink-2">
                <input type="checkbox" checked={input.show_payment_qr} onChange={e => set('show_payment_qr', e.target.checked)}
                  aria-describedby="layout-qr-help" className="mt-0.5" />
                {t('paymentQr')}
              </label>
              <p id="layout-qr-help" className="ml-5 text-2xs text-ink-4">{t('paymentQrHelp')}</p>
            </div>
          </Section>
        </form>

        <section aria-label={t('preview')} className="lg:sticky lg:top-4 space-y-2 min-w-0">
          <div className="flex items-center justify-between gap-2">
            <span className="text-2xs text-ink-4" aria-live="polite">{drawing ? t('previewLoading') : t(`samples.${kind}`)}</span>
            <button type="button" onClick={openAsPdf} className="flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
              <FileText size={12} /> {t('openPdf')}
            </button>
          </div>
          <div className="rounded-xl border border-line bg-sunken p-2 sm:p-3">
            {previewError
              ? <p role="alert" className="p-4 text-xs text-danger">{previewError}</p>
              : preview
                ? <img src={preview} alt={t('preview')} className="block w-full aspect-[210/297] bg-white shadow-sm" />
                : <div className="w-full aspect-[210/297] bg-white" aria-hidden />}
          </div>
        </section>
      </div>
    </div>
  )
}

// A part of the settings, opened with its title.
function Section({ title, open, children }: { title: string; open?: boolean; children: ReactNode }) {
  return (
    <details open={open} className="group rounded-xl border border-line bg-surface">
      <summary className="flex items-center justify-between gap-2 cursor-pointer list-none px-4 py-3 text-xs font-semibold text-ink rounded-xl focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-focus [&::-webkit-details-marker]:hidden">
        <span>{title}</span>
        <ChevronDown size={14} className="text-ink-4 transition-transform group-open:rotate-180" aria-hidden />
      </summary>
      <div className="space-y-3 px-4 pb-4">{children}</div>
    </details>
  )
}

// A short choice as joined buttons (left, centre, right; small to large).
function Choice<T extends string>({ name, legend, value, options, text, onChange }: {
  name: string
  legend: string
  value: T
  options: T[]
  text: (v: T) => string
  onChange: (v: T) => void
}) {
  return (
    <fieldset>
      <legend className={label}>{legend}</legend>
      <div className="inline-flex rounded-lg border border-line bg-raised p-0.5">
        {options.map(o => (
          <label key={o} className="px-2.5 py-1 text-xs rounded-md cursor-pointer text-ink-3 has-[:checked]:bg-accent/10 has-[:checked]:text-accent has-[:checked]:font-medium has-[:focus-visible]:ring-1 has-[:focus-visible]:ring-focus">
            <input type="radio" name={name} value={o} checked={value === o} onChange={() => onChange(o)} className="sr-only" />
            {text(o)}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
